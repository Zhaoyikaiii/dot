// Package netproxy finds HTTP proxies for the current bootstrap process.
package netproxy

import (
	"bufio"
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"os/exec"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"
)

type Candidate struct {
	URL, Source string
}

var (
	LocalPorts = []int{7897, 7890, 10808, 10809, 7891, 20171}
	LANPorts   = []int{7897, 7890, 1082, 6152, 10808, 10809, 8080, 9090}
)

type ProbeOptions struct {
	Timeout    time.Duration
	LocalPorts []int
	LANPorts   []int
	Dial       func(ctx context.Context, network, addr string) (net.Conn, error)
	// Verify replaces the CONNECT check after a successful TCP dial.
	Verify func(ctx context.Context, proxyURL string) bool
	// ReadTable returns the native "route" or "arp" table for this OS.
	ReadTable func(ctx context.Context, table string) (string, error)
}

var proxyKeys = []string{"HTTPS_PROXY", "https_proxy", "HTTP_PROXY", "http_proxy"}

func FromEnv() string {
	for _, key := range proxyKeys {
		if raw := os.Getenv(key); raw != "" {
			return raw
		}
	}
	return ""
}

func IsLocalProxy(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil {
		return false
	}
	switch strings.ToLower(u.Hostname()) {
	case "127.0.0.1", "localhost", "::1":
		return true
	}
	return false
}

func ApplyEnv(proxyURL string) error {
	for _, key := range proxyKeys {
		if err := os.Setenv(key, proxyURL); err != nil {
			return err
		}
	}
	return nil
}

func ClearEnv() error {
	return clearEnv(false)
}

// ClearNonLocalEnv also handles mixed environments, e.g. a local HTTPS_PROXY
// alongside a stale ALL_PROXY inherited from the phone.
func ClearNonLocalEnv() error {
	return clearEnv(true)
}

func clearEnv(keepLocal bool) error {
	var err error
	for _, key := range slices.Concat(proxyKeys, []string{"ALL_PROXY", "all_proxy"}) {
		if keepLocal && IsLocalProxy(os.Getenv(key)) {
			continue
		}
		err = errors.Join(err, os.Unsetenv(key))
	}
	return err
}

func CanReachDirect(ctx context.Context, targetURL string, timeout time.Duration) bool {
	if targetURL == "" {
		targetURL = "https://github.com"
	}
	if timeout <= 0 {
		timeout = 3 * time.Second
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodHead, targetURL, nil)
	if err != nil {
		return false
	}
	client := &http.Client{
		Transport: &http.Transport{Proxy: nil, DisableKeepAlives: true},
		Timeout:   timeout,
	}
	resp, err := client.Do(req)
	if err != nil {
		return false
	}
	defer func() { _ = resp.Body.Close() }()
	return resp.StatusCode >= 200 && resp.StatusCode < 400
}

func DiscoverLocal(ctx context.Context, opts ProbeOptions) (Candidate, bool) {
	ports := opts.LocalPorts
	if ports == nil {
		ports = LocalPorts
	}
	return opts.probe(ctx, "local", []string{"127.0.0.1"}, ports)
}

func DiscoverLAN(ctx context.Context, opts ProbeOptions) (Candidate, bool) {
	if c, ok := DiscoverLocal(ctx, opts); ok || ctx.Err() != nil {
		return c, ok
	}
	ports := opts.LANPorts
	if ports == nil {
		ports = LANPorts
	}
	read := opts.ReadTable
	if read == nil {
		read = readTable
	}
	// A missing route table doesn't preclude finding a peer on Wi-Fi.
	routes, _ := read(ctx, "route")
	gateways := ParseGateway(runtime.GOOS, routes)
	if c, ok := opts.probe(ctx, "gateway", gateways, ports); ok || ctx.Err() != nil {
		return c, ok
	}
	arp, _ := read(ctx, "arp")
	neighbors := slices.DeleteFunc(ParseARPNeighbors(arp), func(ip string) bool {
		return slices.Contains(gateways, ip)
	})
	return opts.probe(ctx, "lan", neighbors, ports)
}

// Probe in bounded batches. Collect results in preference order so a faster
// response from a lower-priority port never wins a race with Clash.
func (o ProbeOptions) probe(ctx context.Context, source string, hosts []string, ports []int) (Candidate, bool) {
	if o.Timeout <= 0 {
		o.Timeout = 300 * time.Millisecond
	}
	if o.Dial == nil {
		o.Dial = (&net.Dialer{}).DialContext
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	var addresses []string
	for _, host := range hosts {
		for _, port := range ports {
			addresses = append(addresses, net.JoinHostPort(host, strconv.Itoa(port)))
		}
	}
	for batch := range slices.Chunk(addresses, 16) {
		if ctx.Err() != nil {
			break
		}
		results := make([]chan bool, len(batch))
		for i, addr := range batch {
			result := make(chan bool, 1)
			results[i] = result
			go func() { result <- o.check(ctx, addr) }()
		}
		for i, result := range results {
			select {
			case <-ctx.Done():
				return Candidate{}, false
			case ok := <-result:
				if ok {
					return Candidate{"http://" + batch[i], source}, true
				}
			}
		}
	}
	return Candidate{}, false
}

func (o ProbeOptions) check(ctx context.Context, addr string) bool {
	ctx, cancel := context.WithTimeout(ctx, o.Timeout)
	defer cancel()
	conn, err := o.Dial(ctx, "tcp", addr)
	if err != nil {
		return false
	}
	defer func() { _ = conn.Close() }()
	if o.Verify != nil {
		return o.Verify(ctx, "http://"+addr) && ctx.Err() == nil
	}
	deadline, _ := ctx.Deadline()
	if err := conn.SetDeadline(deadline); err != nil {
		return false
	}
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stop()
	// An open port or an ordinary HTTP response could be a router's admin
	// page. Require a successful tunnel and never send credentials or data.
	const connect = "CONNECT github.com:443 HTTP/1.1\r\nHost: github.com:443\r\n\r\n"
	if _, err := io.WriteString(conn, connect); err != nil {
		return false
	}
	resp, err := http.ReadResponse(bufio.NewReader(io.LimitReader(conn, 8192)), &http.Request{Method: http.MethodConnect})
	if err != nil {
		return false
	}
	defer func() { _ = resp.Body.Close() }()
	return resp.StatusCode >= 200 && resp.StatusCode < 300 && resp.ContentLength <= 0 &&
		!strings.HasPrefix(resp.Header.Get("Content-Type"), "text/html")
}

func readTable(ctx context.Context, table string) (string, error) {
	if runtime.GOOS == "linux" {
		data, err := os.ReadFile("/proc/net/" + table)
		return string(data), err
	}
	ctx, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	args := []string{"-a"}
	if table == "route" {
		args = []string{"-n", "get", "default"}
		if runtime.GOOS == "windows" {
			args = []string{"print", "0.0.0.0"}
		}
	} else if runtime.GOOS == "darwin" {
		args = []string{"-an"} // Avoid DNS lookups while the network is unavailable.
	}
	data, err := exec.CommandContext(ctx, table, args...).Output()
	return string(data), err
}

// Keep automatic probes on private IPv4 networks and only contact addresses
// actually reported by the OS. Never expand an interface into a subnet.
func addHost(hosts []string, raw string) []string {
	ip, err := netip.ParseAddr(raw)
	if err != nil || !ip.Is4() || !ip.IsPrivate() || ip.As4()[3] == 255 || slices.Contains(hosts, raw) {
		return hosts
	}
	return append(hosts, raw)
}

func ParseGateway(goos, output string) []string {
	var hosts []string
	for line := range strings.Lines(output) {
		f := strings.Fields(line)
		switch goos {
		case "windows":
			// Active routes contain an interface as well as a metric.
			if len(f) >= 5 && f[0] == "0.0.0.0" && f[1] == "0.0.0.0" {
				hosts = addHost(hosts, f[2])
			}
		case "darwin":
			if len(f) == 2 && f[0] == "gateway:" {
				hosts = addHost(hosts, f[1])
			}
		case "linux":
			if len(f) < 4 || f[1] != "00000000" || len(f[2]) != 8 || len(f) >= 8 && f[7] != "00000000" {
				continue
			}
			flags, _ := strconv.ParseUint(f[3], 16, 32) // RTF_UP | RTF_GATEWAY
			if n, err := strconv.ParseUint(f[2], 16, 32); err == nil && flags&3 == 3 {
				// /proc/net/route stores IPv4 addresses in little-endian hex.
				ip := netip.AddrFrom4([4]byte{byte(n), byte(n >> 8), byte(n >> 16), byte(n >> 24)})
				hosts = addHost(hosts, ip.String())
			}
		}
	}
	return hosts
}

func ParseARPNeighbors(output string) []string {
	var hosts []string
	for line := range strings.Lines(output) {
		f := strings.Fields(line)
		if len(f) < 3 {
			continue
		}
		switch {
		case f[2] == "at": // macOS: name (address) at MAC on interface
			if len(f) > 3 && f[3] != "(incomplete)" {
				hosts = addHost(hosts, strings.Trim(f[1], "()"))
			}
		case strings.HasPrefix(f[1], "0x"): // Linux: ATF_COM marks a resolved entry.
			if flags, err := strconv.ParseUint(f[2], 0, 32); err == nil && flags&2 != 0 {
				hosts = addHost(hosts, f[0])
			}
		default: // Windows: address MAC type
			hosts = addHost(hosts, f[0])
		}
		if len(hosts) == 32 {
			break
		}
	}
	return hosts
}
