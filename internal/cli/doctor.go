package cli

import (
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/Zhaoyikaiii/dot/internal/apps"
	"github.com/Zhaoyikaiii/dot/internal/config"
	"github.com/Zhaoyikaiii/dot/internal/netproxy"
	"github.com/Zhaoyikaiii/dot/internal/rules"
	"github.com/Zhaoyikaiii/dot/internal/secret"
	"github.com/Zhaoyikaiii/dot/internal/workspace"
)

func newDoctorCmd() *cobra.Command {
	return newCommand("doctor", "Check tools, manifests and tracked files for secrets", func(e *appEnv) error {
		w := e.table()
		w.row("OS\t%s\nRepo\t%s", e.OS, e.RepoDir)
		if proxy := netproxy.FromEnv(); proxy != "" {
			w.row("Proxy\t%s (env)", proxyAddress(proxy))
		} else if cand, ok := netproxy.DiscoverLocal(e.ctx, netproxy.ProbeOptions{Timeout: 100 * time.Millisecond}); ok {
			w.row("Proxy\t%s (local)", cand.URL)
		} else {
			w.row("Proxy\tdirect")
		}
		managers := map[string][]string{
			"windows": {"winget", "scoop"},
			"darwin":  {"brew"},
			"linux":   {"apt-get", "pacman"},
		}
		for _, name := range append([]string{"git", "gh"}, managers[e.OS]...) {
			path, err := e.LookPath(name)
			if err != nil {
				path = "missing"
			}
			w.row("%s\t%s", name, path)
		}
		return errors.Join(w.flush(), e.checkManifests(), e.scanSecrets())
	})
}

// Diagnostics can be shared. Omit credentials and any sensitive URL path.
func proxyAddress(raw string) string {
	if !strings.Contains(raw, "://") {
		raw = "//" + raw
	}
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" {
		return "***"
	}
	if u.Scheme == "" {
		return u.Host
	}
	return u.Scheme + "://" + u.Host
}

func (e *appEnv) checkManifests() error {
	w := e.table()
	var problems []error
	check := func(name string, err error) {
		if err != nil {
			problems = append(problems, fmt.Errorf("%s.yaml: %w", name, err))
			w.row("%s.yaml\tfailed", name)
			return
		}
		w.row("%s.yaml\tok", name)
	}

	wm, err := e.workspaceManifest()
	root := e.WorkspaceDir
	if err == nil {
		root, _, err = workspace.Ensure(e.ctx, wm, e.resolver, e.commandRunner, true)
	}
	w.row("Workspace\t%s", root)
	check("workspace", err)

	dots, err := config.LoadDotfiles(e.RepoDir)
	if err == nil {
		for _, module := range dots.Modules {
			for _, file := range module.Files {
				validMode := slices.Contains([]string{"", "file", "dir", "json-merge"}, file.Mode)
				if !validMode || module.Name == "" || file.ID == "" || !filepath.IsLocal(file.Source) || len(file.Targets) == 0 {
					err = fmt.Errorf("invalid dotfile entry %q in module %q", file.ID, module.Name)
				}
			}
		}
	}
	check("dotfiles", err)

	switch {
	case !e.hasRulesConfigured():
		w.row("rules.yaml\tnot configured")
	case !e.hasRulesCheckout():
		w.row("rules.yaml\tmissing in %s", e.RulesDir)
	default:
		rm, err := e.loadRules()
		if err == nil {
			_, err = rules.SyncGlobal(e.RulesDir, rm, e.resolver, rules.SyncOptions{DryRun: true})
		}
		check("rules", err)
	}

	am, err := config.LoadApps(e.RepoDir)
	if err == nil {
		for _, app := range am.Apps {
			for goos, method := range app.Install {
				if _, _, problem := apps.BuildCommand(goos, method); problem != nil {
					err = errors.Join(err, fmt.Errorf("%s (%s): %w", app.Name, goos, problem))
				}
			}
		}
	}
	check("apps", err)
	return errors.Join(append(problems, w.flush())...)
}

func (e *appEnv) scanSecrets() error {
	count, err := e.scanFiles(e.RepoDir, false, "configs")
	if e.hasRulesCheckout() {
		n, rulesErr := e.scanFiles(e.RulesDir, false, "AGENTS.base.md", "rules", "skills")
		count += n
		err = errors.Join(err, rulesErr)
	}
	if err != nil {
		return err
	}
	if count == 0 {
		e.log.Warn("No configuration, rule or skill files to scan")
		return nil
	}
	return e.println(fmt.Sprintf("Secret scan passed (%d files).", count))
}

func (e *appEnv) scanFiles(dir string, untracked bool, paths ...string) (count int, err error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return 0, err
	}
	defer func() { err = errors.Join(err, root.Close()) }()
	files, err := e.scanPaths(dir, root.FS(), untracked, paths)
	if err != nil {
		return 0, err
	}
	var problems []error
	for _, path := range files {
		name := filepath.FromSlash(path)
		info, err := root.Lstat(name)
		// Git still lists tracked deletions until git add -A stages them.
		if errors.Is(err, fs.ErrNotExist) || err == nil && !info.Mode().IsRegular() {
			continue
		}
		if err != nil {
			problems = append(problems, err)
			continue
		}
		data, err := root.ReadFile(name)
		if err != nil {
			problems = append(problems, err)
			continue
		}
		count++
		for _, f := range secret.ScanContent(path, data) {
			problems = append(problems, fmt.Errorf("%s:%d: secret detected (%s) %s", f.Path, f.Line, f.Rule, f.Snippet))
		}
	}
	return count, errors.Join(problems...)
}

func (e *appEnv) scanPaths(dir string, repo fs.FS, untracked bool, paths []string) ([]string, error) {
	if _, err := fs.Stat(repo, ".git"); err == nil {
		args := []string{"ls-files", "-z", "--cached"}
		if untracked {
			args = append(args, "--others", "--exclude-standard")
		}
		args = append(args, "--")
		cmd := exec.CommandContext(e.ctx, "git", append(args, paths...)...)
		cmd.Dir, cmd.Stderr = dir, e.errOut
		out, err := cmd.Output()
		if err != nil {
			return nil, fmt.Errorf("git ls-files: %w", err)
		}
		return strings.FieldsFunc(string(out), func(r rune) bool { return r == 0 }), nil
	} else if !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}

	// A source archive has no Git index. Check the files shipped with it.
	var files []string
	for _, start := range paths {
		err := fs.WalkDir(repo, start, func(path string, d fs.DirEntry, err error) error {
			if err == nil && d.Type().IsRegular() {
				files = append(files, path)
			}
			return err
		})
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return nil, err
		}
	}
	return files, nil
}
