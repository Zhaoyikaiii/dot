package apps

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Zhaoyikaiii/dot/internal/config"
)

type testResolver struct {
	goos, home string
}

func (r testResolver) OS() string { return r.goos }

func (r testResolver) Expand(raw string) (string, error) {
	if raw == "$UNKNOWN" {
		return "", errors.New("unknown token")
	}
	return strings.ReplaceAll(raw, "$HOME", r.home), nil
}

type fakeRunner struct {
	available []string
	calls     [][]string
	err       error
}

func (r *fakeRunner) LookPath(file string) (string, error) {
	if slices.Contains(r.available, file) {
		return file, nil
	}
	return "", exec.ErrNotFound
}

func (r *fakeRunner) Run(_ context.Context, name string, args ...string) error {
	r.calls = append(r.calls, append([]string{name}, args...))
	return r.err
}

func TestBuildCommand(t *testing.T) {
	for _, tt := range []struct {
		goos, manager, name string
		args                []string
	}{
		{"windows", "winget", "winget", []string{"install", "--id", "pkg", "-e", "--accept-source-agreements", "--accept-package-agreements"}},
		{"windows", "scoop", "scoop", []string{"install", "pkg"}},
		{"darwin", "brew", "brew", []string{"install", "pkg"}},
		{"darwin", "brew-cask", "brew", []string{"install", "--cask", "pkg"}},
		{"linux", "brew", "brew", []string{"install", "pkg"}},
		{"linux", "apt", "sudo", []string{"apt-get", "install", "-y", "pkg"}},
		{"linux", "pacman", "sudo", []string{"pacman", "-S", "--noconfirm", "--needed", "pkg"}},
		{"windows", "npm", "npm", []string{"install", "--global", "pkg"}},
		{"darwin", "npm", "npm", []string{"install", "--global", "pkg"}},
		{"linux", "npm", "npm", []string{"install", "--global", "pkg"}},
		{"windows", "pnpm", "pnpm", []string{"add", "--global", "pkg"}},
		{"darwin", "pnpm", "pnpm", []string{"add", "--global", "pkg"}},
		{"linux", "pnpm", "pnpm", []string{"add", "--global", "pkg"}},
		{"windows", "go", "go", []string{"install", "pkg"}},
		{"darwin", "go", "go", []string{"install", "pkg"}},
		{"linux", "go", "go", []string{"install", "pkg"}},
		{"windows", "uv", "uv", []string{"tool", "install", "pkg"}},
		{"darwin", "uv", "uv", []string{"tool", "install", "pkg"}},
		{"linux", "uv", "uv", []string{"tool", "install", "pkg"}},
		{"windows", "rustup", "rustup", []string{"component", "add", "pkg"}},
		{"darwin", "rustup", "rustup", []string{"component", "add", "pkg"}},
		{"linux", "rustup", "rustup", []string{"component", "add", "pkg"}},
		{"windows", "cargo", "cargo", []string{"install", "--locked", "pkg"}},
		{"darwin", "cargo", "cargo", []string{"install", "--locked", "pkg"}},
		{"linux", "cargo", "cargo", []string{"install", "--locked", "pkg"}},
	} {
		t.Run(tt.goos+"/"+tt.manager, func(t *testing.T) {
			// 额外参数须原样追加，含空格的值不能被拆开。
			method := config.InstallMethod{Manager: tt.manager, Package: "pkg", Args: []string{"--extra", "two words"}}
			name, args, err := BuildCommand(tt.goos, method)
			want := append(tt.args, method.Args...)
			if err != nil || name != tt.name || !slices.Equal(args, want) {
				t.Fatalf("got %q %q, %v, want %q %q", name, args, err, tt.name, want)
			}
		})
	}
	for _, method := range []config.InstallMethod{{Manager: "unknown", Package: "pkg"}, {Manager: "go"}, {Manager: "cmd"}} {
		t.Run("invalid/"+method.Manager, func(t *testing.T) {
			if _, _, err := BuildCommand("linux", method); err == nil {
				t.Fatalf("accepted %+v", method)
			}
		})
	}
}

func TestShellCommands(t *testing.T) {
	for _, tt := range []struct {
		name, goos      string
		available, want []string
		preview         string
	}{
		{"prefer pwsh", "windows", []string{"pwsh"}, []string{"pwsh", "-NoProfile", "-Command", "echo hello"}, "pwsh -NoProfile -Command 'echo hello'"},
		{"fallback powershell", "windows", nil, []string{"powershell", "-NoProfile", "-Command", "echo hello"}, "powershell -NoProfile -Command 'echo hello'"},
		{"macOS sh", "darwin", nil, []string{"sh", "-c", "echo hello"}, "sh -c 'echo hello'"},
		{"linux sh", "linux", nil, []string{"sh", "-c", "echo hello"}, "sh -c 'echo hello'"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			// 注入 PATH 查询，测试机是否安装 PowerShell 不影响命令选择。
			runner := &fakeRunner{available: tt.available}
			manager := New(tt.goos, testResolver{goos: tt.goos}, runner)
			manifest := config.AppsManifest{Apps: []config.AppSpec{{
				Name: "custom", Install: map[string]config.InstallMethod{tt.goos: {Manager: "cmd", Command: "echo hello"}},
			}}}
			got, err := manager.Install(t.Context(), manifest, InstallOptions{DryRun: true})
			if err != nil || len(got) != 1 || got[0].Detail != tt.preview || len(runner.calls) != 0 {
				t.Fatalf("preview = %+v, %v, calls = %q", got, err, runner.calls)
			}
			if _, err := manager.Install(t.Context(), manifest, InstallOptions{}); err != nil || len(runner.calls) != 1 || !slices.Equal(runner.calls[0], tt.want) {
				t.Fatalf("calls = %q, %v, want %q", runner.calls, err, tt.want)
			}
		})
	}
}

func TestInspect(t *testing.T) {
	home := t.TempDir()
	if err := os.WriteFile(filepath.Join(home, "editor"), []byte("installed"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		name, cmd string
		paths     []string
		installed bool
	}{
		{"command short circuits paths", "editor", []string{"$UNKNOWN"}, true},
		{"missing command uses second path", "missing", []string{"missing", filepath.Join("$HOME", "editor")}, true},
		{"path alone", "", []string{filepath.Join("$HOME", "editor")}, true},
		{"nothing found", "missing", []string{"missing"}, false},
		{"other OS paths ignored", "", nil, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			m := New("darwin", testResolver{"darwin", home}, &fakeRunner{available: []string{"editor"}})
			manifest := config.AppsManifest{Apps: []config.AppSpec{{
				Name: "editor", Group: "editors", CheckCmd: tt.cmd,
				CheckPaths: map[string][]string{"darwin": tt.paths, "linux": {home}},
				Install:    map[string]config.InstallMethod{"darwin": {Manager: "brew-cask", Package: "pkg"}},
			}}}
			want := Status{Name: "editor", Group: "editors", Installed: tt.installed, Supported: true, Manager: "brew-cask", Package: "pkg"}
			if got := m.Inspect(manifest); len(got) != 1 || got[0] != want {
				t.Fatalf("Inspect = %+v, want %+v", got, want)
			}
		})
	}
}

func TestInspectWithoutInstallMethod(t *testing.T) {
	// 可执行文件已存在与当前平台是否配置安装方式是两个独立状态。
	runner := &fakeRunner{available: []string{"tool"}}
	m := New("linux", testResolver{goos: "linux"}, runner)
	manifest := config.AppsManifest{Apps: []config.AppSpec{{Name: "tool", CheckCmd: "tool"}}}
	got := m.Inspect(manifest)
	if len(got) != 1 || !got[0].Installed || got[0].Supported || got[0].Detail != "not configured for linux" {
		t.Fatalf("Inspect = %+v", got)
	}
}

func TestInstall(t *testing.T) {
	manifest := config.AppsManifest{Apps: []config.AppSpec{
		{Name: "git", Group: "core", CheckCmd: "git", Install: map[string]config.InstallMethod{"linux": {Manager: "apt", Package: "git"}}},
		{Name: "node", Group: "dev", Install: map[string]config.InstallMethod{"linux": {Manager: "apt", Package: "nodejs"}}},
		{Name: "win", Group: "core", Install: map[string]config.InstallMethod{"windows": {Manager: "scoop", Package: "win"}}},
	}}
	for _, tt := range []struct {
		name                     string
		opts                     InstallOptions
		names, details, packages []string
	}{
		{"skip installed and unsupported", InstallOptions{}, []string{"git", "node", "win"}, []string{"already installed", "installed", "not configured for linux"}, []string{"nodejs"}},
		{"only names", InstallOptions{Only: []string{"node", "win"}}, []string{"node", "win"}, []string{"installed", "not configured for linux"}, []string{"nodejs"}},
		{"group with force", InstallOptions{Groups: []string{"core"}, Force: true}, []string{"git", "win"}, []string{"installed", "not configured for linux"}, []string{"git"}},
		{"intersect filters", InstallOptions{Only: []string{"node", "git"}, Groups: []string{"dev"}}, []string{"node"}, []string{"installed"}, []string{"nodejs"}},
		{"preview", InstallOptions{DryRun: true}, []string{"git", "node", "win"}, []string{"already installed", "sudo apt-get install -y nodejs", "not configured for linux"}, nil},
	} {
		t.Run(tt.name, func(t *testing.T) {
			runner := &fakeRunner{available: []string{"git"}}
			m := New("linux", testResolver{goos: "linux"}, runner)
			got, err := m.Install(t.Context(), manifest, tt.opts)
			if err != nil || len(got) != len(tt.names) || len(runner.calls) != len(tt.packages) {
				t.Fatalf("Install = %+v, %v, calls = %v", got, err, runner.calls)
			}
			for i, s := range got {
				installed := s.Name == "git" || (s.Name == "node" && !tt.opts.DryRun)
				if s.Name != tt.names[i] || s.Detail != tt.details[i] || s.Installed != installed || s.Supported != (s.Name != "win") {
					t.Fatalf("unexpected status at %d: %+v", i, s)
				}
			}
			for i, pkg := range tt.packages {
				if !slices.Equal(runner.calls[i], []string{"sudo", "apt-get", "install", "-y", pkg}) {
					t.Fatalf("unexpected invocation %q", runner.calls[i])
				}
			}
		})
	}
}

func TestInstallerErrors(t *testing.T) {
	for _, tt := range []struct {
		name, path string
		wantRun    bool
	}{
		{"expand error", "$UNKNOWN", false},
		{"stat error", "blocked", false},
		{"command error", "", true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			runner := &fakeRunner{err: errors.New("command failed")}
			m := New("linux", testResolver{goos: "linux"}, runner)
			m.stat = func(string) (os.FileInfo, error) { return nil, os.ErrPermission }
			app := config.AppSpec{Name: "tool", Install: map[string]config.InstallMethod{"linux": {Manager: "go", Package: "pkg"}}}
			if tt.path != "" {
				app.CheckPaths = map[string][]string{"linux": {tt.path}}
			}
			manifest := config.AppsManifest{Apps: []config.AppSpec{app}}
			if !tt.wantRun && m.Inspect(manifest)[0].Detail == "" {
				t.Fatal("inspection error not reported")
			}
			_, err := m.Install(t.Context(), manifest, InstallOptions{})
			if err == nil || (len(runner.calls) != 0) != tt.wantRun || (tt.wantRun && !errors.Is(err, runner.err)) {
				t.Fatalf("error = %v, calls = %v", err, runner.calls)
			}
		})
	}
}
