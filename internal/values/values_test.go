package values

import (
	"errors"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/Zhaoyikaiii/dot/internal/config"
	"github.com/Zhaoyikaiii/dot/internal/jsonmerge"
)

func fixture(t *testing.T, goos string) (string, string, *config.Resolver) {
	t.Helper()
	root := t.TempDir()
	home, dir := filepath.Join(root, "home"), filepath.Join(root, "dots.values")
	env := map[string]string{
		"HOME": home, "USERPROFILE": home, "APPDATA": filepath.Join(home, "roaming"),
		"XDG_CONFIG_HOME": filepath.Join(home, "config"), "XDG_DATA_HOME": filepath.Join(home, "data"),
	}
	r := config.NewResolver(goos, filepath.Join(root, "dot"), root, func(k string) string { return env[k] })
	return home, dir, r
}

func write(t *testing.T, path, data string) {
	t.Helper()
	if err := config.WritePrivateFile(path, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
}

func read(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func absent(t *testing.T, path string) {
	t.Helper()
	if _, err := os.Stat(path); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("expected %s not to exist, got %v", path, err)
	}
}

func profiles(t *testing.T, home string) clashProfiles {
	t.Helper()
	data := read(t, filepath.Join(home, "profiles.yaml"))
	var got clashProfiles
	if !strings.HasPrefix(data, "# Profiles Config for Clash Verge\n") || yaml.Unmarshal([]byte(data), &got) != nil {
		t.Fatal("invalid profiles.yaml")
	}
	return got
}

func TestClashProvision(t *testing.T) {
	for _, tc := range []struct{ goos, base string }{
		{"windows", "roaming"}, {"darwin", "Library/Application Support"}, {"linux", "data"},
	} {
		t.Run(tc.goos, func(t *testing.T) {
			home, _, resolver := fixture(t, tc.goos)
			app := filepath.Join(home, tc.base, clashApp)
			var hits atomic.Int32
			const body = "proxies: []\nrules: [MATCH,DIRECT]\n"
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
				hits.Add(1)
				agent := "clash-verge/v2.6.0"
				if req.URL.Path == "/main" {
					agent = "custom"
				}
				if req.Method != http.MethodGet || req.UserAgent() != agent {
					t.Errorf("request: %s %s", req.Method, req.UserAgent())
				}
				_, _ = w.Write([]byte(body))
			}))
			defer server.Close()
			cfg := config.ClashValues{Subscriptions: []config.ClashSubscription{
				{ID: "first", Name: "First", URL: server.URL + "/first"},
				{ID: "main", Name: "Main", URL: server.URL + "/main", Active: true, UserAgent: "custom", UpdateInterval: 15, Desc: "primary"},
				{Name: "Backup", URL: server.URL + "/backup", Active: true},
			}}
			opts := ApplyOptions{DryRun: true, HTTPClient: server.Client(), Now: func() time.Time { return time.Unix(456, 0) }}
			if a, err := ApplyClash(t.Context(), cfg, resolver, opts); err != nil || len(a) != 3 || hits.Load() != 0 {
				t.Fatalf("dry run: %v %v requests %d", a, err, hits.Load())
			}
			absent(t, home)
			opts.DryRun = false
			for range 2 {
				a, err := ApplyClash(t.Context(), cfg, resolver, opts)
				if err != nil || len(a) != 3 {
					t.Fatalf("apply: %v %v", a, err)
				}
				p := profiles(t, app)
				if p.Current != "R_dots_main" || len(p.Items) != 3 {
					t.Fatalf("profiles: %+v", p)
				}
				first, main := p.Items[0], p.Items[1]
				if first.Desc != "Managed by dots.values" || first.Option.UpdateInterval != 1440 ||
					first.Option.UserAgent != "clash-verge/v2.6.0" || first.Option.AllowAutoUpdate == nil || !*first.Option.AllowAutoUpdate {
					t.Fatalf("defaults: %+v", first)
				}
				if main.Type != "remote" || main.Name != "Main" || main.URL != cfg.Subscriptions[1].URL || main.Updated != 456 ||
					main.File != "R_dots_main.yaml" || main.Desc != "primary" || main.Option.UpdateInterval != 15 || main.Option.UserAgent != "custom" {
					t.Fatalf("main: %+v", main)
				}
				if got := read(t, filepath.Join(app, "profiles", main.File)); got != body {
					t.Fatalf("body: %q", got)
				}
			}
			if hits.Load() != 6 {
				t.Fatalf("requests: %d", hits.Load())
			}
		})
	}
}

func TestClashMerge(t *testing.T) {
	home, _, r := fixture(t, "linux")
	app := filepath.Join(home, "data", clashApp)
	write(t, filepath.Join(app, "profiles.yaml"), `current: local
future: true
items:
  - {uid: local, type: local, file: local.yaml, home: example}
  - uid: original
    type: remote
    file: custom.yaml
    url: https://example.invalid/api/key
    selected: [{name: Main, now: Node}]
    option: {merge: merge1, script: script1, allow_auto_update: false}
`)
	cache := filepath.Join(app, "profiles", "custom.yaml")
	write(t, cache, "cached")
	cfg := config.ClashValues{Subscriptions: []config.ClashSubscription{
		{ID: "main", Name: "New name", URL: "https://example.invalid/api/key"},
		{ID: "other", Name: "Other", URL: "https://example.invalid/other"},
	}}
	for _, active := range []bool{false, true} {
		cfg.Subscriptions[0].Active = active
		cfg.Subscriptions[1].URL += "/rotated"
		if _, err := ApplyClash(t.Context(), cfg, r, ApplyOptions{NoFetch: true}); err != nil {
			t.Fatal(err)
		}
		p := profiles(t, app)
		if len(p.Items) != 3 || p.Extra["future"] != true || p.Items[0].Extra["home"] != "example" ||
			p.Items[2].URL != cfg.Subscriptions[1].URL || active && p.Current != "original" || !active && p.Current != "local" {
			t.Fatalf("merge: %+v", p)
		}
		got := p.Items[1]
		if got.Name != "New name" || got.UID != "original" || got.File != "custom.yaml" || got.Extra["selected"] == nil ||
			got.Option.Extra["merge"] != "merge1" || got.Option.Extra["script"] != "script1" || !*got.Option.AllowAutoUpdate ||
			read(t, cache) != "cached" {
			t.Fatalf("lost existing profile fields: %+v", got)
		}
		absent(t, filepath.Join(app, "profiles", "R_dots_main.yaml"))
	}
}

func TestClashFallback(t *testing.T) {
	var hits atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		hits.Add(1)
		if req.URL.Path == "/error" {
			http.Error(w, "response-data", http.StatusUnauthorized)
			return
		}
		_, _ = w.Write([]byte("  \n"))
	}))
	defer server.Close()
	for _, tc := range []struct {
		name, url, detail string
		noFetch           bool
	}{
		{"disabled", server.URL, "fetch skipped", true},
		{"error", server.URL + "/error", "HTTP 401", false},
		{"empty", server.URL, "fetch failed", false},
		{"transport", "invalid://example.invalid/key", "fetch failed", false},
		{"malformed", "http://%invalid", "fetch failed", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			home, _, r := fixture(t, "linux")
			app := filepath.Join(home, "data", clashApp)
			path := filepath.Join(app, "profiles", "R_dots_Main.yaml")
			cfg := config.ClashValues{Subscriptions: []config.ClashSubscription{{Name: "Main", URL: tc.url + "?key=hidden-value"}}}
			for _, want := range []string{placeholder, "previously downloaded"} {
				if want != placeholder {
					write(t, path, want)
				}
				prev := hits.Load()
				a, err := ApplyClash(t.Context(), cfg, r, ApplyOptions{NoFetch: tc.noFetch})
				if err != nil || len(a) != 1 || !strings.Contains(a[0].Detail, tc.detail) || strings.Contains(a[0].Detail, "hidden-value") ||
					strings.Contains(a[0].Detail, "response-data") || tc.noFetch && hits.Load() != prev {
					t.Fatalf("offline: %v %v", a, err)
				}
				if read(t, path) != want || profiles(t, app).Current != "R_dots_Main" {
					t.Fatal("expected a placeholder or preserved cache, and the first profile active")
				}
			}
		})
	}
}

func TestClashIdentifiers(t *testing.T) {
	home, _, r := fixture(t, "linux")
	cfg := config.ClashValues{Subscriptions: []config.ClashSubscription{
		{Name: "A!", URL: "https://example.invalid/a"},
		{Name: "A?", URL: "https://example.invalid/b"},
		{Name: "中文", URL: "https://example.invalid/c"},
		{Name: "a", URL: "https://example.invalid/d"},
	}}
	valid := regexp.MustCompile(`^R_dots_[a-zA-Z0-9_-]+$`)
	for iteration := range 2 {
		if iteration == 1 {
			for i := range cfg.Subscriptions {
				cfg.Subscriptions[i].URL += "/rotated"
			}
		}
		if _, err := ApplyClash(t.Context(), cfg, r, ApplyOptions{NoFetch: true}); err != nil {
			t.Fatal(err)
		}
		p := profiles(t, filepath.Join(home, "data", clashApp))
		if len(p.Items) != 4 {
			t.Fatalf("items: %v", p.Items)
		}
		ids := map[string]bool{}
		for i, item := range p.Items {
			id := strings.ToLower(item.UID)
			if !valid.MatchString(item.UID) || ids[id] || item.URL != cfg.Subscriptions[i].URL {
				t.Fatalf("duplicate, stale or invalid uid %q", item.UID)
			}
			ids[id] = true
		}
	}
}

func TestMaskURL(t *testing.T) {
	for raw, want := range map[string]string{
		"https://user:pass@sub.example.com/api/hidden?key=value#fragment": "https://sub.example.com/api/***",
		"http://localhost:8080/hidden?key=value":                          "http://localhost:8080/***",
		"https://example.com?key=value":                                   "https://example.com/***",
		"malformed/hidden":                                                "***", "https://%x/hidden": "***",
	} {
		if got := MaskURL(raw); got != want {
			t.Errorf("masked = %q, want %q", got, want)
		}
	}
}

func TestApplyLocal(t *testing.T) {
	for _, tc := range []struct{ goos, zed string }{
		{"windows", "roaming/Zed/settings.json"}, {"linux", "config/zed/settings.json"}, {"darwin", "config/zed/settings.json"},
	} {
		t.Run(tc.goos, func(t *testing.T) {
			home, dir, r := fixture(t, tc.goos)
			write(t, filepath.Join(dir, "values.yaml"), `version: 1
zed_local:
  proxy: local
  terminal: {env: {LOCAL: new}}
  ssh_connections: [{host: dev}]
files:
  - id: conf
    source: files/my.conf
    targets: {default: "${HOME}/app/my.conf"}
    mode: "0640"
  - id: skipped
    source: missing
    targets: {other: missing}
`)
			write(t, filepath.Join(dir, "files", "my.conf"), "new\x00data")
			if acts, err := Apply(t.Context(), dir, r, ApplyOptions{DryRun: true}); err != nil || len(acts) != 3 || acts[2].Status != "skipped" {
				t.Fatalf("dry run %v, %v", acts, err)
			}
			absent(t, home)
			settings, target := filepath.Join(home, tc.zed), filepath.Join(home, "app", "my.conf")
			write(t, settings, "{// JSONC\n\"theme\":\"old\",\"terminal\":{\"env\":{\"KEEP\":1}},\"ssh_connections\":[{}],}")
			write(t, target, "before")
			for _, dry := range []bool{true, false, false} {
				acts, err := Apply(t.Context(), dir, r, ApplyOptions{DryRun: dry})
				if err != nil {
					t.Fatal(err)
				}
				if dry {
					absent(t, filepath.Join(home, "app", ".dot-backups"))
					if read(t, target) != "before" || !strings.Contains(read(t, settings), "JSONC") {
						t.Fatal("dry run wrote targets")
					}
					continue
				}
				if !jsonmerge.Equal([]byte(read(t, settings)), []byte(`{"theme":"old","terminal":{"env":{"KEEP":1,"LOCAL":"new"}},"proxy":"local","ssh_connections":[{"host":"dev"}]}`)) {
					t.Fatal("incorrect Zed merge")
				}
				if read(t, target) != "new\x00data" {
					t.Fatal("raw file mismatch")
				}
				info, err := os.Stat(target)
				if err != nil || runtime.GOOS != "windows" && info.Mode().Perm() != 0o640 {
					t.Fatalf("mode: %v %v", info, err)
				}
				backups, err := filepath.Glob(filepath.Join(home, "app", ".dot-backups", "*", "my.conf"))
				if err != nil || len(backups) != 1 || read(t, backups[0]) != "before" {
					t.Fatalf("backups: %v %v", backups, err)
				}
				if acts[0].Status != acts[1].Status {
					t.Fatalf("actions: %v", acts)
				}
			}
			if a, err := Apply(t.Context(), dir, r, ApplyOptions{}); err != nil || a[0].Status != "unchanged" || a[1].Status != "unchanged" {
				t.Fatalf("not idempotent: %v %v", a, err)
			}
		})
	}
}

func TestInvalidFiles(t *testing.T) {
	home, dir, r := fixture(t, "linux")
	write(t, filepath.Join(dir, "source"), "new")
	write(t, filepath.Join(dir, "..", "elsewhere"), "outside")
	for _, tc := range []struct{ source, target, mode string }{
		{"../elsewhere", "${HOME}/file", ""}, {"source", "${REPO}/inside", ""},
		{"source", "${HOME}/file", "0788"}, {"source", "${HOME}/file", "1000"},
		{"source", "", ""}, {"source", "${UNKNOWN}/file", ""},
	} {
		rule := config.ValuesFileRule{Source: tc.source, Targets: map[string]string{"default": tc.target}, Mode: tc.mode}
		if _, err := applyFile(dir, rule, r, ApplyOptions{}); err == nil {
			t.Errorf("accepted invalid file: %v", tc)
		}
	}
	absent(t, home)
	if err := os.Symlink(filepath.Join(dir, "..", "elsewhere"), filepath.Join(dir, "link")); err == nil {
		if _, err := readSource(dir, "link"); err == nil {
			t.Fatal("read symlink outside private checkout")
		}
	}
}

func TestInit(t *testing.T) {
	_, dir, _ := fixture(t, "linux")
	files, err := Init(dir)
	if err != nil || len(files) != 3 {
		t.Fatalf("created: %v %v", files, err)
	}
	if cfg, err := config.LoadValues(dir); err != nil || cfg.Version != 1 {
		t.Fatalf("starter: %+v %v", cfg, err)
	}
	if info, err := os.Stat(filepath.Join(dir, "files")); err != nil || !info.IsDir() {
		t.Fatalf("files dir: %v %v", info, err)
	}
	for _, name := range files {
		write(t, filepath.Join(dir, name), "edited")
	}
	if more, err := Init(dir); err != nil || len(more) != 0 {
		t.Fatalf("reinit: %v %v", more, err)
	}
	for _, name := range files {
		if read(t, filepath.Join(dir, name)) != "edited" {
			t.Fatal("overwrote", name)
		}
	}
}
