// Package apps inspects and installs the applications in the workstation manifest.
package apps

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"slices"
	"strings"

	"github.com/Zhaoyikaiii/dot/internal/config"
)

type Runner interface {
	LookPath(file string) (string, error)
	Run(ctx context.Context, name string, args ...string) error
}

type ExecRunner struct{}

func (ExecRunner) LookPath(file string) (string, error) {
	return exec.LookPath(file)
}

func (ExecRunner) Run(ctx context.Context, name string, args ...string) error {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	return cmd.Run()
}

type Status struct {
	Name, Group, Manager, Package string
	Installed, Supported          bool
	Detail                        string
}

type InstallOptions struct {
	Only, Groups  []string
	Force, DryRun bool
}

type Manager struct {
	goos     string
	resolver config.PathResolver
	runner   Runner
	stat     func(string) (os.FileInfo, error)
}

func New(goos string, resolver config.PathResolver, runner Runner) *Manager {
	if runner == nil {
		runner = ExecRunner{}
	}
	return &Manager{goos: goos, resolver: resolver, runner: runner, stat: os.Stat}
}

func BuildCommand(goos string, method config.InstallMethod) (string, []string, error) {
	return buildCommand(goos, method, exec.LookPath)
}

func buildCommand(goos string, method config.InstallMethod, lookPath func(string) (string, error)) (string, []string, error) {
	name, pkg := method.Manager, method.Package
	var args []string
	switch method.Manager {
	case "winget":
		args = []string{"install", "--id", pkg, "-e", "--accept-source-agreements", "--accept-package-agreements"}
	case "scoop", "brew", "go":
		args = []string{"install", pkg}
	case "brew-cask":
		name, args = "brew", []string{"install", "--cask", pkg}
	case "apt":
		name, args = "sudo", []string{"apt-get", "install", "-y", pkg}
	case "pacman":
		name, args = "sudo", []string{"pacman", "-S", "--noconfirm", "--needed", pkg}
	case "npm":
		args = []string{"install", "--global", pkg}
	case "pnpm":
		args = []string{"add", "--global", pkg}
	case "uv":
		args = []string{"tool", "install", pkg}
	case "rustup":
		args = []string{"component", "add", pkg}
	case "cargo":
		args = []string{"install", "--locked", pkg}
	case "cmd":
		if strings.TrimSpace(method.Command) == "" {
			return "", nil, fmt.Errorf("missing install command for %s", goos)
		}
		if goos == "windows" {
			name = "powershell"
			if _, err := lookPath("pwsh"); err == nil {
				name = "pwsh"
			}
			args = []string{"-NoProfile", "-Command", method.Command}
		} else {
			name, args = "sh", []string{"-c", method.Command}
		}
	default:
		return "", nil, fmt.Errorf("unknown package manager %q", method.Manager)
	}
	if method.Manager != "cmd" && strings.TrimSpace(pkg) == "" {
		return "", nil, fmt.Errorf("missing package for %s", method.Manager)
	}
	return name, append(args, method.Args...), nil
}

func (m *Manager) status(app config.AppSpec) Status {
	method, ok := app.Install[m.goos]
	s := Status{Name: app.Name, Group: app.Group, Manager: method.Manager, Package: method.Package, Supported: ok}
	if !ok {
		s.Detail = "not configured for " + m.goos
	}
	return s
}

func (m *Manager) installed(app config.AppSpec) (bool, error) {
	if app.CheckCmd != "" {
		if _, err := m.runner.LookPath(app.CheckCmd); err == nil {
			return true, nil
		}
	}
	for _, raw := range app.CheckPaths[m.goos] {
		path, err := m.resolver.Expand(raw)
		if err != nil {
			return false, fmt.Errorf("expand %q: %w", raw, err)
		}
		if _, err := m.stat(path); err == nil {
			return true, nil
		} else if !os.IsNotExist(err) {
			return false, err
		}
	}
	return false, nil
}

func (m *Manager) Inspect(manifest config.AppsManifest) []Status {
	statuses := make([]Status, 0, len(manifest.Apps))
	for _, app := range manifest.Apps {
		s := m.status(app)
		installed, err := m.installed(app)
		s.Installed = installed
		if err != nil {
			s.Detail = err.Error()
		}
		statuses = append(statuses, s)
	}
	return statuses
}

func (m *Manager) Install(ctx context.Context, manifest config.AppsManifest, opts InstallOptions) ([]Status, error) {
	var statuses []Status
	for _, app := range manifest.Apps {
		if len(opts.Only) > 0 && !slices.Contains(opts.Only, app.Name) {
			continue
		}
		if len(opts.Groups) > 0 && !slices.Contains(opts.Groups, app.Group) {
			continue
		}
		if err := ctx.Err(); err != nil {
			return statuses, err
		}
		s, err := m.install(ctx, app, opts)
		if err != nil {
			return statuses, fmt.Errorf("install %s: %w", app.Name, err)
		}
		statuses = append(statuses, s)
	}
	return statuses, nil
}

func (m *Manager) install(ctx context.Context, app config.AppSpec, opts InstallOptions) (Status, error) {
	s := m.status(app)
	if !s.Supported {
		return s, nil
	}
	installed, err := m.installed(app)
	if err != nil {
		return s, err
	}
	s.Installed = installed
	if installed && !opts.Force {
		s.Detail = "already installed"
		return s, nil
	}
	name, args, err := buildCommand(m.goos, app.Install[m.goos], m.runner.LookPath)
	if err != nil {
		return s, err
	}
	if opts.DryRun {
		s.Detail = commandString(m.goos, name, args)
		return s, nil
	}
	if err := m.runner.Run(ctx, name, args...); err != nil {
		return s, fmt.Errorf("%s: %w", name, err)
	}
	s.Installed, s.Detail = true, "installed"
	return s, nil
}

// Preserve argument boundaries in previews, including the script passed to a shell.
func commandString(goos, name string, args []string) string {
	quote := "'\\''"
	if goos == "windows" {
		quote = "''"
	}
	parts := []string{name}
	for _, arg := range args {
		if arg == "" || strings.ContainsAny(arg, " \r\n\t'\"$;&|<>()*?[]{}!#\\~`") {
			arg = "'" + strings.ReplaceAll(arg, "'", quote) + "'"
		}
		parts = append(parts, arg)
	}
	return strings.Join(parts, " ")
}
