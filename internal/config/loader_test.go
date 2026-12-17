package config

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

func TestResolver(t *testing.T) {
	root := t.TempDir()
	home, repo, ws := filepath.Join(root, "home"), filepath.Join(root, "repo"), filepath.Join(root, "work")
	for _, tc := range []struct {
		goos, app, local, xdg string
	}{
		{"windows", "roaming", "local", ""},
		{"darwin", "home/Library/Application Support", "home/Library/Caches", ""},
		{"linux", "xdg", "home/.local/share", "xdg"},
		{"linux", "home/.config", "home/.local/share", ""},
	} {
		t.Run(tc.goos+"/"+tc.app, func(t *testing.T) {
			// 故意给不同平台传入相同的 AppData，确保 Unix 不会误用。
			env := map[string]string{"HOME": home, "APPDATA": filepath.Join(root, "roaming"), "LOCALAPPDATA": filepath.Join(root, "local")}
			if tc.goos == "windows" {
				env["USERPROFILE"], env["HOME"] = home, ""
			}
			xdg := filepath.Join(home, ".config")
			if tc.xdg != "" {
				xdg = filepath.Join(root, tc.xdg)
				env["XDG_CONFIG_HOME"] = xdg
			}
			r := NewResolver(tc.goos, repo, ws, func(k string) string { return env[k] })
			if r.OS() != tc.goos {
				t.Fatalf("OS = %q", r.OS())
			}
			for token, want := range map[string]string{
				"HOME": home, "REPO": repo, "WORKSPACE": ws, "DOCUMENTS": filepath.Join(home, "Documents"),
				"APPDATA": filepath.Join(root, tc.app), "LOCALAPPDATA": filepath.Join(root, tc.local), "XDG_CONFIG_HOME": xdg,
			} {
				got, err := r.Expand("${" + token + "}/tmp/../settings.json")
				if err != nil || got != filepath.Join(want, "settings.json") {
					t.Errorf("%s = %q, %v, want under %q", token, got, err, want)
				}
			}
			want := filepath.Join(home, "workspace")
			if info, err := os.Stat("D:\\"); tc.goos == "windows" && err == nil && info.IsDir() {
				want = filepath.Join("D:\\", "workspace")
			}
			r = NewResolver(tc.goos, repo, "", func(k string) string { return env[k] })
			if got, err := r.Expand("${WORKSPACE}"); err != nil || got != want {
				t.Fatalf("default workspace = %q, %v, want %q", got, err, want)
			}
		})
	}
	if got := NewResolver("", repo, ws, nil).OS(); got != runtime.GOOS {
		t.Errorf("default OS = %q", got)
	}
}

func writeFixture(t *testing.T, path, value string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(value), 0600); err != nil {
		t.Fatal(err)
	}
}

func TestResolverGlob(t *testing.T) {
	root := t.TempDir()
	t.Setenv("LOCALAPPDATA", root)
	r := NewResolver("windows", root, root, nil)
	const pattern = "${LOCALAPPDATA}/Packages/Microsoft.WindowsTerminal_*/LocalState/settings.json"
	if _, err := r.Expand(pattern); !errors.Is(err, ErrTargetNotFound) {
		t.Fatalf("unmatched glob: %v", err)
	}
	// 逆序创建，验证按路径排序选取。
	var first string
	for _, suffix := range []string{"z", "a"} {
		first = filepath.Join(root, "Packages", "Microsoft.WindowsTerminal_"+suffix, "LocalState", "settings.json")
		writeFixture(t, first, "{}")
	}
	if got, err := r.Expand(pattern); err != nil || got != first {
		t.Errorf("glob = %q, %v, want %q", got, err, first)
	}
	if _, err := r.Expand("${LOCALAPPDATA}/*["); !errors.Is(err, filepath.ErrBadPattern) {
		t.Errorf("bad pattern: %v", err)
	}
}

func TestOSSelection(t *testing.T) {
	targets := map[string]string{"linux": "l", "unix": "u", "default": "d"}
	for _, tc := range []struct {
		os, want string
		allowed  []string
		match    bool
	}{
		{"linux", "l", []string{"unix"}, true},
		{"darwin", "u", []string{"windows", "unix"}, true},
		{"windows", "d", []string{"unix"}, false},
		{"windows", "d", []string{"windows"}, true},
		{"darwin", "u", []string{"linux"}, false},
		{"linux", "l", nil, true},
	} {
		t.Run(tc.os, func(t *testing.T) {
			if got, ok := TargetForOS(targets, tc.os); !ok || got != tc.want {
				t.Errorf("target = %q, %v", got, ok)
			}
			if MatchesOS(tc.allowed, tc.os) != tc.match {
				t.Errorf("allowed = %v, want %v", tc.allowed, tc.match)
			}
		})
	}
	if _, ok := TargetForOS(map[string]string{"unix": "u"}, "windows"); ok {
		t.Error("windows matched unix")
	}
}

func TestLoadManifests(t *testing.T) {
	root := t.TempDir()
	for _, tc := range []struct {
		name, yaml string
		load       func() (string, error)
	}{
		{"dotfiles", "modules: [{name: zed, files: [{id: settings, preserve_keys: [terminal.env]}]}]", func() (string, error) {
			m, err := LoadDotfiles(root)
			if err != nil {
				return "", err
			}
			return m.Modules[0].Files[0].PreserveKeys[0], nil
		}},
		{"rules", "profiles: {base: {rules: [terminal.env]}}", func() (string, error) {
			m, err := LoadRules(root)
			if err != nil {
				return "", err
			}
			return m.Profiles["base"].Rules[0], nil
		}},
		{"apps", "apps: [{name: zed, install: {linux: {package: terminal.env}}}]", func() (string, error) {
			m, err := LoadApps(root)
			if err != nil {
				return "", err
			}
			return m.Apps[0].Install["linux"].Package, nil
		}},
		{"workspace", "roots: {linux: terminal.env}", func() (string, error) {
			m, err := LoadWorkspace(root)
			return m.Roots["linux"], err
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(root, "manifests", tc.name+".yaml")
			if _, err := tc.load(); !errors.Is(err, fs.ErrNotExist) {
				t.Fatalf("missing: %v", err)
			}
			writeFixture(t, path, "version: [")
			if _, err := tc.load(); err == nil {
				t.Fatal("accepted invalid YAML")
			}
			writeFixture(t, path, "version: 1\n"+tc.yaml+"\n")
			if got, err := tc.load(); err != nil || got != "terminal.env" {
				t.Errorf("loaded %q, %v", got, err)
			}
		})
	}
}

func TestLoadStandaloneRules(t *testing.T) {
	dir := t.TempDir()
	writeFixture(t, filepath.Join(dir, "manifests", "rules.yaml"), "version: 1")
	path := filepath.Join(dir, "rules.yaml")
	writeFixture(t, path, "version: 2")
	if got, err := LoadRules(dir); err != nil || got.Version != 2 {
		t.Fatalf("standalone manifest: %+v, %v", got, err)
	}
	writeFixture(t, path, "version: [")
	if _, err := LoadRules(dir); err == nil || !strings.Contains(err.Error(), path) {
		t.Fatalf("invalid standalone manifest fell back to legacy: %v", err)
	}
}

func TestLoadRuntime(t *testing.T) {
	root := t.TempDir()
	home, repo := filepath.Join(root, "home"), filepath.Join(root, "checkout")
	sub := filepath.Join(repo, "a", "b")
	if err := os.MkdirAll(sub, 0755); err != nil {
		t.Fatal(err)
	}
	writeFixture(t, filepath.Join(repo, "manifests", "dotfiles.yaml"), "version: 1")
	writeFixture(t, filepath.Join(repo, "dot.yaml"), "workspace: from-repo\nos: linux\nverbose: true\n")
	for _, k := range []string{"DOT_REPO", "DOT_WORKSPACE", "DOT_OS", "DOT_DRY_RUN", "DOT_VERBOSE", "DOT_VALUES_DIR", "DOT_VALUES_REPO", "DOT_RULES_DIR", "DOT_RULES_REPO"} {
		t.Setenv(k, "")
	}
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Chdir(root)
	t.Setenv("DOT_OS", "linux")
	got, err := LoadRuntime("", "", false, false)
	if err != nil || got.RepoDir != filepath.Join(home, "workspace", "dot") || got.WorkspaceDir != filepath.Join(home, "workspace") {
		t.Fatalf("defaults: %+v, %v", got, err)
	}
	t.Setenv("DOT_OS", "")
	writeFixture(t, filepath.Join(home, ".config", "dots", "dot.yaml"), "workspace: from-home\nos: darwin\ndry_run: true\n")
	t.Chdir(sub)
	for _, tc := range []struct {
		name, flagRepo, flagWS string
		env                    map[string]string
		flags                  bool
		want                   RuntimeConfig
	}{
		{"walk to repo", "", "", nil, false, RuntimeConfig{RepoDir: repo, WorkspaceDir: "from-repo", OS: "linux", Verbose: true}},
		{"home config", "", "", map[string]string{"DOT_REPO": root}, false, RuntimeConfig{RepoDir: root, WorkspaceDir: "from-home", OS: "darwin", DryRun: true}},
		{"env over file", "", "", map[string]string{"DOT_REPO": root, "DOT_OS": "windows", "DOT_DRY_RUN": "false", "DOT_VERBOSE": "true", "DOT_WORKSPACE": "env"}, false, RuntimeConfig{RepoDir: root, WorkspaceDir: "env", OS: "windows", Verbose: true}},
		{"flags over env", repo, "flag", map[string]string{"DOT_REPO": root, "DOT_WORKSPACE": "env", "DOT_VERBOSE": "false"}, true, RuntimeConfig{RepoDir: repo, WorkspaceDir: "flag", OS: "linux", DryRun: true, Verbose: true}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for k, v := range tc.env {
				t.Setenv(k, v)
			}
			got, err := LoadRuntime(tc.flagRepo, tc.flagWS, tc.flags, tc.flags)
			if err != nil || got != tc.want {
				t.Fatalf("got %+v, %v, want %+v", got, err, tc.want)
			}
		})
	}
	t.Run("invalid dry run", func(t *testing.T) {
		t.Setenv("DOT_DRY_RUN", "tru")
		if _, err := LoadRuntime("", "", false, false); err == nil {
			t.Fatal("accepted invalid dry run")
		}
	})
	writeFixture(t, filepath.Join(repo, "dot.yaml"), "os: [")
	if _, err := LoadRuntime("", "", false, false); err == nil {
		t.Error("accepted invalid dot.yaml")
	}
}

func TestRulesRuntime(t *testing.T) {
	home, repo, ws := t.TempDir(), t.TempDir(), t.TempDir()
	for k, v := range map[string]string{
		"HOME": home, "USERPROFILE": home, "DOT_OS": "linux", "DOT_DRY_RUN": "", "DOT_VERBOSE": "",
		"DOT_VALUES_REPO": "", "DOT_VALUES_DIR": "", "DOT_RULES_REPO": "", "DOT_RULES_DIR": "",
	} {
		t.Setenv(k, v)
	}
	check := func(remote, dir string) RuntimeConfig {
		t.Helper()
		cfg, err := LoadRuntime(repo, ws, false, false)
		if err != nil || cfg.RulesRepo != remote || cfg.RulesDir != dir {
			t.Fatalf("rules config = %+v, %v, want %q %q", cfg, err, remote, dir)
		}
		return cfg
	}
	dir := filepath.Join(ws, "dots.rules")
	writeFixture(t, filepath.Join(dir, "README.md"), "no manifest")
	check("", "")
	writeFixture(t, filepath.Join(repo, "manifests", "rules.yaml"), "version: 1")
	check("", repo)
	t.Setenv("DOT_RULES_REPO", "owner/dots.rules")
	check("owner/dots.rules", dir)
	t.Setenv("DOT_RULES_REPO", "")
	writeFixture(t, filepath.Join(dir, "rules.yaml"), "version: 1")
	check("", dir)

	path := filepath.Join(home, ".config", "dots", "dot.yaml")
	writeFixture(t, path, "verbose: true\n")
	if err := SaveRulesUserConfigAt(path, "owner/rules", ""); err != nil {
		t.Fatal(err)
	}
	if err := SaveUserConfigAt(path, "owner/values", "private"); err != nil {
		t.Fatal(err)
	}
	if err := SaveRulesUserConfigAt(path, "", "custom"); err != nil {
		t.Fatal(err)
	}
	cfg := check("owner/rules", "custom")
	if !cfg.Verbose || cfg.ValuesRepo != "owner/values" || cfg.ValuesDir != "private" {
		t.Fatalf("lost other user settings: %+v", cfg)
	}
	writeFixture(t, filepath.Join(repo, "dot.yaml"), "os: linux\n")
	check("owner/rules", "custom")
	t.Setenv("DOT_RULES_DIR", "override")
	t.Setenv("DOT_RULES_REPO", "env/rules")
	check("env/rules", "override")
}

func TestValuesRuntime(t *testing.T) {
	home, repo, ws := t.TempDir(), t.TempDir(), t.TempDir()
	for k, v := range map[string]string{
		"HOME": home, "USERPROFILE": home, "DOT_OS": "linux", "DOT_DRY_RUN": "",
		"DOT_VERBOSE": "", "DOT_VALUES_REPO": "", "DOT_VALUES_DIR": "",
	} {
		t.Setenv(k, v)
	}
	check := func(remote, dir string) {
		t.Helper()
		cfg, err := LoadRuntime(repo, ws, false, false)
		if err != nil || cfg.ValuesRepo != remote || cfg.ValuesDir != dir {
			t.Fatalf("values config = %+v, %v, want %q %q", cfg, err, remote, dir)
		}
	}
	check("", "")
	dir := filepath.Join(ws, "dots.values")
	t.Setenv("DOT_VALUES_REPO", "owner/private")
	check("owner/private", dir)
	t.Setenv("DOT_VALUES_REPO", "")
	writeFixture(t, filepath.Join(dir, "values.yaml"), "version: 1\n")
	check("", dir)
	path, err := UserConfigPath("linux", os.Getenv)
	if err != nil || path != filepath.Join(home, ".config", "dots", "dot.yaml") {
		t.Fatalf("user path %q, %v", path, err)
	}
	writeFixture(t, path, "verbose: true\nnested: {keep: 42}\n")
	for _, update := range [][2]string{{"owner/repo", ""}, {"", "elsewhere"}} {
		if err := SaveUserConfigAt(path, update[0], update[1]); err != nil {
			t.Fatal(err)
		}
	}
	check("owner/repo", "elsewhere")
	data, err := os.ReadFile(path)
	var saved map[string]any
	if err != nil || yaml.Unmarshal(data, &saved) != nil || saved["verbose"] != true || saved["nested"].(map[string]any)["keep"] != 42 {
		t.Fatalf("lost settings: %s, %v", data, err)
	}
	if info, err := os.Stat(path); err != nil || runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
		t.Fatalf("user config permissions: %v, %v", info, err)
	}
	writeFixture(t, filepath.Join(repo, "dot.yaml"), "os: linux\n")
	check("owner/repo", "elsewhere")
	t.Setenv("DOT_VALUES_DIR", "override")
	t.Setenv("DOT_VALUES_REPO", "env/repo")
	check("env/repo", "override")
	writeFixture(t, path, "broken: [")
	if err := SaveUserConfigAt(path, "override", ""); err == nil {
		t.Fatal("overwrote malformed user config")
	}
}

func TestValuesPaths(t *testing.T) {
	for raw, want := range map[string]string{
		"  ": "", " user/private ": "git@github.com:user/private.git", "user/name.git": "git@github.com:user/name.git",
		"git@host:a/b.git": "git@host:a/b.git", "ssh://host/a/b": "ssh://host/a/b",
		"https://host/a/b": "https://host/a/b", " /local ": "/local", "./local": "./local",
		"../local": "../local", "D:/private": "D:/private", "a/b/c": "a/b/c",
	} {
		if got := NormalizeSSHRepo(raw); got != want {
			t.Errorf("NormalizeSSHRepo(%q) = %q, want %q", raw, got, want)
		}
	}
	for goos, want := range map[string]string{"windows": "roaming", "darwin": "home/Library/Application Support", "linux": "home/.local/share"} {
		env := map[string]string{"HOME": "home", "APPDATA": "roaming"}
		for _, data := range []string{"", "override"} {
			env["XDG_DATA_HOME"] = data
			if data != "" {
				want = data
			}
			r := NewResolver(goos, "repo", "ws", func(k string) string { return env[k] })
			if got, err := r.Expand("${XDG_DATA_HOME}"); err != nil || got != filepath.Clean(want) {
				t.Errorf("%s data = %q, %v", goos, got, err)
			}
		}
	}
}

func TestLoadValues(t *testing.T) {
	dir := t.TempDir()
	if _, err := LoadValues(dir); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("missing values: %v", err)
	}
	path := filepath.Join(dir, "values.yaml")
	writeFixture(t, path, "version: private-input")
	if _, err := LoadValues(dir); err == nil || strings.Contains(err.Error(), "private-input") {
		t.Fatalf("invalid private YAML: %v", err)
	}
	writeFixture(t, path, `version: 1
clash:
  subscriptions:
    - {id: main, name: Main, url: https://example.invalid, desc: demo, active: true, update_interval: 17, user_agent: test}
zed_local: {proxy: local}
files: [{id: test, source: files/test, mode: "0600", targets: {unix: test}}]
`)
	cfg, err := LoadValues(dir)
	if err != nil || cfg.Version != 1 || len(cfg.Clash.Subscriptions) != 1 || cfg.ZedLocal["proxy"] != "local" ||
		len(cfg.Files) != 1 || cfg.Files[0].Mode != "0600" || cfg.Files[0].Targets["unix"] != "test" {
		t.Fatalf("values = %+v, %v", cfg, err)
	}
	if sub := cfg.Clash.Subscriptions[0]; sub.ID != "main" || !sub.Active || sub.UpdateInterval != 17 || sub.UserAgent != "test" {
		t.Fatalf("subscription = %+v", sub)
	}
}
