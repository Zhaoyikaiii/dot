package cli

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/Zhaoyikaiii/dot/internal/apps"
	"github.com/Zhaoyikaiii/dot/internal/config"
	"github.com/Zhaoyikaiii/dot/internal/rules"
	"github.com/Zhaoyikaiii/dot/internal/secret"
	"github.com/Zhaoyikaiii/dot/internal/workspace"
)

func newDoctorCmd() *cobra.Command {
	return newCommand("doctor", "Check tools, manifests and tracked files for secrets", func(e *appEnv) error {
		w := e.table()
		w.row("OS\t%s\nRepo\t%s", e.OS, e.RepoDir)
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

	rm, err := config.LoadRules(e.RepoDir)
	if err == nil {
		_, err = rules.SyncGlobal(e.RepoDir, rm, e.resolver, rules.SyncOptions{DryRun: true})
	}
	check("rules", err)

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

func (e *appEnv) scanSecrets() (err error) {
	root, err := os.OpenRoot(e.RepoDir)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, root.Close()) }()
	paths, err := e.scanPaths(root.FS())
	if err != nil {
		return err
	}
	if len(paths) == 0 {
		e.log.Warn("No files to scan under configs/ or rules/")
		return nil
	}
	var problems []error
	for _, path := range paths {
		data, err := root.ReadFile(filepath.FromSlash(path))
		if err != nil {
			problems = append(problems, err)
			continue
		}
		for _, f := range secret.ScanContent(path, data) {
			problems = append(problems, fmt.Errorf("%s:%d: secret detected (%s) %s", f.Path, f.Line, f.Rule, f.Snippet))
		}
	}
	if len(problems) == 0 {
		return e.println(fmt.Sprintf("Secret scan passed (%d files).", len(paths)))
	}
	return errors.Join(problems...)
}

func (e *appEnv) scanPaths(repo fs.FS) ([]string, error) {
	if _, err := fs.Stat(repo, ".git"); err == nil {
		cmd := exec.CommandContext(e.ctx, "git", "ls-files", "-z", "--", "configs/", "rules/")
		cmd.Dir, cmd.Stderr = e.RepoDir, e.errOut
		out, err := cmd.Output()
		if err != nil {
			return nil, fmt.Errorf("git ls-files: %w", err)
		}
		return strings.FieldsFunc(string(out), func(r rune) bool { return r == 0 }), nil
	} else if !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}

	// A source archive has no Git index. Check the files shipped with it.
	var paths []string
	for _, dir := range []string{"configs", "rules"} {
		err := fs.WalkDir(repo, dir, func(path string, d fs.DirEntry, err error) error {
			if err == nil && d.Type().IsRegular() {
				paths = append(paths, path)
			}
			return err
		})
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return nil, err
		}
	}
	return paths, nil
}
