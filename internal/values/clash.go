package values

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/Zhaoyikaiii/dot/internal/config"
)

const (
	clashApp    = "io.github.clash-verge-rev.clash-verge-rev"
	placeholder = "# Subscription will refresh in Clash Verge Rev\nproxies: []\nproxy-groups: []\nrules: []\n"
)

type clashProfiles struct {
	Current string         `yaml:"current,omitempty"`
	Items   []clashItem    `yaml:"items,omitempty"`
	Extra   map[string]any `yaml:",inline"`
}

type clashItem struct {
	UID     string         `yaml:"uid,omitempty"`
	Type    string         `yaml:"type,omitempty"`
	Name    string         `yaml:"name,omitempty"`
	File    string         `yaml:"file,omitempty"`
	Desc    string         `yaml:"desc,omitempty"`
	URL     string         `yaml:"url,omitempty"`
	Updated int64          `yaml:"updated,omitempty"`
	Option  *clashOption   `yaml:"option,omitempty"`
	Extra   map[string]any `yaml:",inline"`
}

type clashOption struct {
	UserAgent       string         `yaml:"user_agent,omitempty"`
	UpdateInterval  uint64         `yaml:"update_interval,omitempty"`
	AllowAutoUpdate *bool          `yaml:"allow_auto_update,omitempty"`
	Extra           map[string]any `yaml:",inline"`
}

// MaskURL keeps only the server and a known, non-sensitive API prefix.
func MaskURL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return "***"
	}
	prefix := u.Scheme + "://" + u.Host
	if strings.HasPrefix(u.Path, "/api/") {
		prefix += "/api"
	}
	return prefix + "/***"
}

var nonSlug = regexp.MustCompile(`[^a-zA-Z0-9_-]+`)

func subscriptionUID(sub config.ClashSubscription, used map[string]bool) string {
	key := sub.ID
	if key == "" {
		key = sub.Name
	}
	slug := nonSlug.ReplaceAllString(key, "")
	uid := "R_dots_" + slug
	if slug != "" && !used[strings.ToLower(uid)] {
		return uid
	}
	// Prefer the original key so rotating the URL keeps the same cache,
	// even when the key contains no ASCII characters.
	sum := sha256.Sum256([]byte(key))
	candidate := fmt.Sprintf("%s_%x", uid, sum[:5])
	if used[strings.ToLower(candidate)] {
		sum = sha256.Sum256([]byte(key + "\x00" + sub.URL))
		candidate = fmt.Sprintf("%s_%x", uid, sum[:5])
	}
	return candidate
}

// Prefer URL matches, including profiles originally created by the app.
// Matching by UID also lets a stable ID survive a subscription URL change.
func (p *clashProfiles) upsert(sub config.ClashSubscription, uid string, now int64) *clashItem {
	index := -1
	for i, item := range p.Items {
		if item.URL == sub.URL {
			index = i
			break
		}
		if item.UID == uid {
			index = i
		}
	}
	if index < 0 {
		index = len(p.Items)
		p.Items = append(p.Items, clashItem{})
	}
	item := &p.Items[index]
	if item.UID == "" {
		item.UID = uid
	}
	if item.File == "" {
		item.File = item.UID + ".yaml"
	}
	item.Type, item.Name, item.URL, item.Updated = "remote", sub.Name, sub.URL, now
	item.Desc = sub.Desc
	if item.Desc == "" {
		item.Desc = "Managed by dots.values"
	}
	if item.Option == nil {
		item.Option = &clashOption{}
	}
	opt := item.Option
	opt.UserAgent, opt.UpdateInterval = sub.UserAgent, sub.UpdateInterval
	if opt.UserAgent == "" {
		opt.UserAgent = "clash-verge/v2.6.0"
	}
	if opt.UpdateInterval == 0 {
		opt.UpdateInterval = 1440
	}
	opt.AllowAutoUpdate = new(true)
	return item
}

func ApplyClash(ctx context.Context, cfg config.ClashValues, resolver config.PathResolver, opts ApplyOptions) ([]Action, error) {
	if len(cfg.Subscriptions) == 0 {
		return nil, nil
	}
	base, ok := config.TargetForOS(map[string]string{
		"windows": "${APPDATA}",
		"darwin":  "${HOME}/Library/Application Support",
		"linux":   "${XDG_DATA_HOME}",
	}, resolver.OS())
	if !ok {
		return nil, fmt.Errorf("unsupported Clash platform %q", resolver.OS())
	}
	home, err := resolver.Expand(base + "/" + clashApp)
	if err != nil {
		return nil, err
	}
	index := filepath.Join(home, "profiles.yaml")
	if err := checkTarget(resolver, index); err != nil {
		return nil, err
	}
	var profiles clashProfiles
	data, err := os.ReadFile(index)
	if err == nil {
		if err := yaml.Unmarshal(data, &profiles); err != nil {
			return nil, fmt.Errorf("%s: invalid Clash profiles YAML", index)
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}

	if opts.HTTPClient == nil {
		opts.HTTPClient = &http.Client{Timeout: 30 * time.Second}
	}
	used := make(map[string]bool)
	now := opts.now().Unix()
	var actions []Action
	active := false
	for i, sub := range cfg.Subscriptions {
		if strings.TrimSpace(sub.Name) == "" || strings.TrimSpace(sub.URL) == "" {
			return actions, fmt.Errorf("clash subscription %d requires name and url", i+1)
		}
		uid := subscriptionUID(sub, used)
		item := profiles.upsert(sub, uid, now)
		used[strings.ToLower(uid)] = true
		used[strings.ToLower(item.UID)] = true
		if !filepath.IsLocal(item.File) || filepath.Base(item.File) != item.File || item.File == "." {
			return actions, errors.New("invalid Clash profile filename")
		}
		if !active && (sub.Active || profiles.Current == "") {
			profiles.Current = item.UID
			active = sub.Active
		}
		path := filepath.Join(home, "profiles", item.File)
		if err := checkTarget(resolver, path); err != nil {
			return actions, err
		}
		action := Action{Kind: "clash", Name: sub.Name, Target: path, Status: "would configure"}
		if !opts.DryRun {
			action.Status = "configured"
			action.Detail, err = provisionProfile(ctx, item, path, opts)
			if err != nil {
				return actions, err
			}
		}
		actions = append(actions, action)
	}
	if opts.DryRun {
		return actions, nil
	}
	out, err := yaml.Marshal(profiles)
	if err != nil {
		return actions, err
	}
	out = append([]byte("# Profiles Config for Clash Verge\n"), out...)
	if !bytes.Equal(data, out) {
		err = config.WritePrivateFile(index, out, 0o600)
	}
	return actions, err
}

func provisionProfile(ctx context.Context, item *clashItem, path string, opts ApplyOptions) (string, error) {
	detail := "fetch skipped"
	if !opts.NoFetch {
		data, err := fetchProfile(ctx, item, opts.HTTPClient)
		if err == nil {
			return "downloaded", config.WritePrivateFile(path, data, 0o600)
		}
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		detail = "fetch failed: " + err.Error()
	}
	if info, err := os.Stat(path); err == nil {
		if !info.Mode().IsRegular() {
			return "", fmt.Errorf("invalid profile file: %s", path)
		}
		return detail + ", kept cache, refresh inside Clash Verge Rev", nil
	} else if !errors.Is(err, fs.ErrNotExist) {
		return "", err
	}
	return detail + ", created placeholder, refresh inside Clash Verge Rev", config.WritePrivateFile(path, []byte(placeholder), 0o600)
}

// Never return transport errors verbatim. They often contain the full URL.
func fetchProfile(ctx context.Context, item *clashItem, client *http.Client) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, item.URL, nil)
	if err != nil {
		return nil, errors.New("invalid subscription URL")
	}
	req.Header.Set("User-Agent", item.Option.UserAgent)
	resp, err := client.Do(req)
	if err != nil {
		return nil, errors.New("request failed")
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(resp.Body)
	if err != nil || len(bytes.TrimSpace(body)) == 0 {
		return nil, errors.New("empty or unreadable response")
	}
	return body, nil
}
