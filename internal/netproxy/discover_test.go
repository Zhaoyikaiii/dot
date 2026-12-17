package netproxy

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestProxyEnvironment(t *testing.T) {
	keys := []string{"HTTPS_PROXY", "https_proxy", "HTTP_PROXY", "http_proxy", "ALL_PROXY", "all_proxy"}
	for _, key := range keys {
		t.Setenv(key, "")
	}
	t.Setenv("ALL_PROXY", "socks5://localhost:1080")
	if got := FromEnv(); got != "" {
		t.Fatalf("unexpected HTTP proxy %q", got)
	}
	for _, key := range []string{"http_proxy", "HTTP_PROXY", "https_proxy", "HTTPS_PROXY"} {
		t.Setenv(key, key)
		if got := FromEnv(); got != key {
			t.Errorf("expected %s to take precedence, got %q", key, got)
		}
	}
	const proxy = "http://172.20.10.1:1082"
	if err := ApplyEnv(proxy); err != nil {
		t.Fatal(err)
	}
	for _, key := range keys[:4] {
		if os.Getenv(key) != proxy {
			t.Errorf("did not set %s", key)
		}
	}
	const local = "http://127.0.0.1:7897"
	t.Setenv("HTTPS_PROXY", local)
	t.Setenv("ALL_PROXY", proxy)
	if err := ClearNonLocalEnv(); err != nil {
		t.Fatal(err)
	}
	if FromEnv() != local || os.Getenv("ALL_PROXY") != "" || os.Getenv("HTTP_PROXY") != "" {
		t.Fatal("handover must keep only loopback proxies")
	}
	if err := ClearEnv(); err != nil {
		t.Fatal(err)
	}
	for _, key := range keys {
		if _, ok := os.LookupEnv(key); ok {
			t.Errorf("did not unset %s", key)
		}
	}
}

func TestIsLocalProxy(t *testing.T) {
	for _, tc := range []struct {
		raw  string
		want bool
	}{
		{"http://127.0.0.1:7897", true},
		{"http://user@LOCALHOST:7890", true},
		{"socks5://[::1]:1080", true},
		{"http://127.0.0.2:7897", false},
		{"http://localhost.example.com:8080", false},
		{"http://127.0.0.1@172.20.10.1:1082", false},
		{"http://[::2]:7897", false},
		{"http://[::1", false},
		{"", false},
	} {
		if IsLocalProxy(tc.raw) != tc.want {
			t.Errorf("IsLocalProxy(%q) should be %v", tc.raw, tc.want)
		}
	}
}

const (
	windowsRoutes = `IPv4 Route Table
Active Routes:
Network Destination        Netmask          Gateway       Interface  Metric
          0.0.0.0          0.0.0.0      172.20.10.1     172.20.10.4     35
          0.0.0.0          0.0.0.0      172.20.10.1     172.20.10.5     45
          0.0.0.0          0.0.0.0      192.168.1.1     192.168.1.6     50
          0.0.0.0          0.0.0.0          On-link      10.11.12.3    256
      172.20.10.0  255.255.255.240          On-link     172.20.10.4    291
Persistent Routes:
          0.0.0.0          0.0.0.0      192.168.2.1      Default`
	darwinRoutes = `   route to: default
destination: default
       mask: default
    gateway: 172.20.10.1
  interface: en0
      flags: <UP,GATEWAY,DONE,STATIC,PRCLONING,GLOBAL>`
	linuxRoutes = `Iface Destination Gateway  Flags RefCnt Use Metric Mask     MTU Window IRTT
wlan0 00000000    010A14AC 0003  0      0   600    00000000 0   0      0
eth0  00000000    0101A8C0 0003  0      0   100    00000000 0   0      0
eth0  00000000    0102A8C0 0002  0      0   100    00000000 0   0      0
eth0  00000000    ZZZZZZZZ 0003  0      0   100    00000000 0   0      0
eth0  0001A8C0    00000000 0001  0      0   100    00FFFFFF 0   0      0`
)

func TestParseGateway(t *testing.T) {
	for _, tc := range []struct {
		goos, output string
		want         []string
	}{
		{"windows", strings.ReplaceAll(windowsRoutes, "\n", "\r\n"), []string{"172.20.10.1", "192.168.1.1"}},
		{"darwin", darwinRoutes, []string{"172.20.10.1"}},
		{"linux", linuxRoutes, []string{"172.20.10.1", "192.168.1.1"}},
		{"linux", "bad input\neth0 00000000", nil},
		{"other", windowsRoutes, nil},
	} {
		if got := ParseGateway(tc.goos, tc.output); !slices.Equal(got, tc.want) {
			t.Errorf("%s: got %v, want %v", tc.goos, got, tc.want)
		}
	}
}

func TestParseARPNeighbors(t *testing.T) {
	for _, tc := range []struct {
		name, output string
	}{
		{"windows", `Interface: 192.168.1.30 --- 0x9
  Internet Address      Physical Address      Type
  192.168.1.1           00-11-22-33-44-55     dynamic
  192.168.1.1           00-11-22-33-44-55     dynamic
  192.168.1.20          00-11-22-33-44-66     dynamic
  192.168.1.255         ff-ff-ff-ff-ff-ff     static
  224.0.0.22            01-00-5e-00-00-16     static
  169.254.1.1           00-11-22-33-44-55     dynamic
  0.0.0.0               00-11-22-33-44-55     dynamic`},
		{"darwin", `router (192.168.1.1) at 0:11:22:33:44:55 on en0 ifscope [ethernet]
? (192.168.1.12) at (incomplete) on en0 ifscope [ethernet]
? (192.168.1.20) at 0:11:22:33:44:66 on en0 ifscope [ethernet]
? (224.0.0.251) at 1:0:5e:0:0:fb on en0 ifscope permanent [ethernet]`},
		{"linux", `IP address       HW type     Flags       HW address            Mask     Device
192.168.1.1      0x1         0x2         00:11:22:33:44:55     *        eth0
192.168.1.12     0x1         0x0         00:00:00:00:00:00     *        eth0
192.168.1.20     0x1         0x6         00:11:22:33:44:66     *        eth0`},
	} {
		if got := ParseARPNeighbors(tc.output); !slices.Equal(got, []string{"192.168.1.1", "192.168.1.20"}) {
			t.Errorf("%s: got %v", tc.name, got)
		}
	}
	var large strings.Builder
	for i := 1; i <= 40; i++ {
		fmt.Fprintf(&large, "10.0.0.%d 00-11-22-33-44-55 dynamic\n", i)
	}
	if got := ParseARPNeighbors(large.String()); len(got) != 32 || got[31] != "10.0.0.32" {
		t.Errorf("neighbor limit: %v", got)
	}
}

func TestDiscoverLocalHTTP(t *testing.T) {
	for _, tc := range []struct {
		name, contentType string
		status            int
		want              bool
	}{
		{"proxy", "", 200, true},
		{"login page", "text/html", 200, false},
		{"router", "", 405, false},
		{"requires authentication", "", 407, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodConnect || r.Host != "github.com:443" {
					t.Errorf("unexpected probe %s %s", r.Method, r.Host)
				}
				w.Header().Set("Content-Type", tc.contentType)
				w.WriteHeader(tc.status)
			}))
			defer server.Close()
			port := server.Listener.Addr().(*net.TCPAddr).Port
			got, ok := DiscoverLocal(t.Context(), ProbeOptions{LocalPorts: []int{port}})
			if ok != tc.want || ok && got != (Candidate{server.URL, "local"}) {
				t.Fatalf("got %+v, %v", got, ok)
			}
		})
	}
}

func fakeDial(ctx context.Context, network, addr string) (net.Conn, error) {
	if _, ok := ctx.Deadline(); !ok || network != "tcp" || addr == "127.0.0.1:1" {
		return nil, errors.New("dial failed")
	}
	client, server := net.Pipe()
	_ = server.Close()
	return client, nil
}

func TestDiscoverLAN(t *testing.T) {
	routes := map[string]string{"windows": windowsRoutes, "darwin": darwinRoutes, "linux": linuxRoutes}
	for _, tc := range []struct {
		name   string
		accept []string
		tables []string
		want   Candidate
	}{
		{"local first", []string{"127.0.0.1:7890", "127.0.0.1:7897"}, nil, Candidate{"http://127.0.0.1:7897", "local"}},
		{"gateway first", []string{"172.20.10.1:1082", "192.168.1.2:7897"}, []string{"route"}, Candidate{"http://172.20.10.1:1082", "gateway"}},
		{"neighbor", []string{"192.168.1.2:7897"}, []string{"route", "arp"}, Candidate{"http://192.168.1.2:7897", "lan"}},
		{"none", nil, []string{"route", "arp"}, Candidate{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var tables []string
			var gatewayChecks atomic.Int32
			opts := ProbeOptions{
				Dial: fakeDial,
				Verify: func(_ context.Context, raw string) bool {
					if raw == "http://172.20.10.1:1082" {
						gatewayChecks.Add(1)
					}
					return slices.Contains(tc.accept, strings.TrimPrefix(raw, "http://"))
				},
				ReadTable: func(_ context.Context, table string) (string, error) {
					tables = append(tables, table)
					if table == "route" {
						return routes[runtime.GOOS], nil
					}
					return "172.20.10.1 0x1 0x2 00:11:22:33:44:55 * eth0\n192.168.1.2 0x1 0x2 00:11:22:33:44:66 * eth0", nil
				},
			}
			got, ok := DiscoverLAN(t.Context(), opts)
			if got != tc.want || ok != (tc.want.URL != "") || !slices.Equal(tables, tc.tables) {
				t.Fatalf("got %+v, %v, tables %v", got, ok, tables)
			}
			if gatewayChecks.Load() > 1 {
				t.Error("retried gateway as a neighbor")
			}
		})
	}
}

func TestProbeTimeoutAndCancellation(t *testing.T) {
	opts := ProbeOptions{
		LocalPorts: []int{1, 2},
		Dial:       fakeDial,
		Verify:     func(context.Context, string) bool { return true },
	}
	if c, ok := DiscoverLocal(t.Context(), opts); !ok || c.URL != "http://127.0.0.1:2" {
		t.Fatalf("failed TCP dial should be skipped: %+v", c)
	}
	opts.Verify = nil
	opts.Timeout = 15 * time.Millisecond
	opts.Dial = func(context.Context, string, string) (net.Conn, error) {
		client, server := net.Pipe()
		t.Cleanup(func() { _ = server.Close() })
		return client, nil // No response.
	}
	if _, ok := DiscoverLocal(t.Context(), opts); ok {
		t.Fatal("accepted silent peer")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	opts.ReadTable = func(context.Context, string) (string, error) {
		t.Fatal("read tables after cancellation")
		return "", nil
	}
	if _, ok := DiscoverLAN(ctx, opts); ok {
		t.Fatal("accepted candidate after cancellation")
	}
}

func TestDiscoverLANWithoutRoutes(t *testing.T) {
	var active, count atomic.Int32
	opts := ProbeOptions{
		LocalPorts: []int{},
		LANPorts:   []int{7897},
		ReadTable: func(_ context.Context, table string) (string, error) {
			if table == "route" {
				return "", os.ErrNotExist
			}
			var entries strings.Builder
			for i := 1; i <= 50; i++ {
				fmt.Fprintf(&entries, "192.168.1.%d 00-11-22-33-44-55 dynamic\n", i)
			}
			return entries.String(), nil
		},
		Dial: func(ctx context.Context, network, addr string) (net.Conn, error) {
			if active.Add(1) > 16 {
				t.Error("too many concurrent dials")
			}
			defer active.Add(-1)
			count.Add(1)
			return fakeDial(ctx, network, addr)
		},
		Verify: func(_ context.Context, raw string) bool {
			return raw == "http://192.168.1.32:7897"
		},
	}
	got, ok := DiscoverLAN(t.Context(), opts)
	if !ok || got != (Candidate{"http://192.168.1.32:7897", "lan"}) || count.Load() != 32 {
		t.Fatalf("got %+v, %v after %d probes", got, ok, count.Load())
	}
}

func TestCanReachDirect(t *testing.T) {
	t.Setenv("HTTPS_PROXY", "http://127.0.0.1:1")
	t.Setenv("HTTP_PROXY", "http://127.0.0.1:1")
	for _, status := range []int{200, 204, 503} {
		t.Run(strconv.Itoa(status), func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(status)
			}))
			defer server.Close()
			if CanReachDirect(t.Context(), server.URL, 0) != (status < 400) {
				t.Errorf("unexpected reachability for %d", status)
			}
		})
	}
	slow := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-time.After(time.Second):
		}
	}))
	defer slow.Close()
	if CanReachDirect(t.Context(), slow.URL, 20*time.Millisecond) {
		t.Error("ignored timeout")
	}
	if CanReachDirect(t.Context(), "://bad", 0) {
		t.Error("accepted malformed URL")
	}
}
