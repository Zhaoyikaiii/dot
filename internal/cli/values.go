package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/Zhaoyikaiii/dot/internal/config"
	"github.com/Zhaoyikaiii/dot/internal/gitops"
	"github.com/Zhaoyikaiii/dot/internal/jsonmerge"
	"github.com/Zhaoyikaiii/dot/internal/values"
)

const noFetchHelp = "Configure Clash subscriptions without downloading profiles"

type valuesFlags struct {
	skip, noFetch bool
}

func (v *valuesFlags) bind(cmd *cobra.Command) {
	cmd.Flags().BoolVar(&v.skip, "skip-values", false, "Skip the private dots.values checkout")
	cmd.Flags().BoolVar(&v.noFetch, "no-fetch", false, noFetchHelp)
}

func newValuesCmd() *cobra.Command {
	cmd := &cobra.Command{Use: "values", Short: "Manage private settings in a separate dots.values checkout"}
	var dir, message string
	var noGit, noFetch, noCommit, noPush bool
	initCmd := newCommand("init", "Create a private values starter repository", func(e *appEnv) error {
		return e.initValues(dir)
	})
	initCmd.Flags().StringVar(&dir, "dir", "", "Directory to initialize (defaults to the configured checkout)")
	status := newCommand("status", "Inspect the private checkout and masked subscriptions", func(e *appEnv) error {
		return e.valuesStatus(true)
	})
	apply := newCommand("apply", "Apply local private settings without pulling", func(e *appEnv) error {
		return e.applyValues(noFetch)
	})
	apply.Flags().BoolVar(&noFetch, "no-fetch", false, noFetchHelp)
	pull := newCommand("pull", "Clone or update dots.values and apply it", func(e *appEnv) error {
		if !e.hasValuesConfigured() {
			return errNoValues
		}
		return e.pullValues(valuesFlags{noFetch: noFetch}, noGit)
	})
	pull.Flags().BoolVar(&noGit, "no-git", false, "Use the existing checkout without cloning or pulling")
	pull.Flags().BoolVar(&noFetch, "no-fetch", false, noFetchHelp)
	save := newCommand("save", "Commit and push private checkout changes", func(e *appEnv) error {
		return e.saveValues(message, noCommit, noPush)
	})
	save.Flags().StringVarP(&message, "message", "m", "chore(values): save private settings", "Commit message")
	save.Flags().BoolVar(&noCommit, "no-commit", false, "Leave private changes uncommitted")
	save.Flags().BoolVar(&noPush, "no-push", false, "Commit without pushing")
	cmd.AddCommand(initCmd, status, apply, pull, save)
	return cmd
}

var errNoValues = errors.New("dots.values is not configured, use dots values init or set --values-repo or --values-dir")

func (e *appEnv) hasValuesConfigured() bool { return e.ValuesRepo != "" || e.ValuesDir != "" }

func (e *appEnv) hasValuesCheckout() bool {
	if e.ValuesDir == "" {
		return false
	}
	info, err := os.Stat(filepath.Join(e.ValuesDir, "values.yaml"))
	return err == nil && info.Mode().IsRegular()
}

func (e *appEnv) checkValuesDir() error {
	if e.ValuesDir == "" {
		return errNoValues
	}
	return values.CheckOutsideRepo(e.RepoDir, e.ValuesDir)
}

type privateTarget struct {
	path       string
	zedOverlay []byte
}

func (e *appEnv) privateTargets() ([]privateTarget, error) {
	cfg, err := config.LoadValues(e.ValuesDir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var targets []privateTarget
	for _, file := range cfg.Files {
		if raw, ok := config.TargetForOS(file.Targets, e.OS); ok {
			target, err := e.resolver.Expand(raw)
			if err != nil {
				return nil, err
			}
			targets = append(targets, privateTarget{path: target})
		}
	}
	if len(cfg.ZedLocal) > 0 {
		zed, err := values.ZedPath(e.resolver)
		if err != nil {
			return nil, err
		}
		data, err := json.Marshal(cfg.ZedLocal)
		if err != nil {
			return nil, errors.New("zed_local must contain JSON-compatible values")
		}
		targets = append(targets, privateTarget{path: zed, zedOverlay: data})
	}
	return targets, nil
}

func (t privateTarget) check(path string, rule config.FileRule) error {
	if overlaps, err := values.Within(path, t.path); err != nil || !overlaps {
		return err
	}
	if t.zedOverlay == nil || rule.Mode != "json-merge" {
		return errors.New("private and shared file targets overlap")
	}
	rest, err := jsonmerge.Strip(t.zedOverlay, rule.PreserveKeys)
	if err != nil {
		return err
	}
	if !jsonmerge.Equal(rest, []byte("{}")) {
		return errors.New("add private Zed keys to preserve_keys before capturing settings")
	}
	return nil
}

// A raw file can overlap a public target, and custom Zed keys might not
// be in preserve_keys. Check before the public syncer prints or captures them.
func (e *appEnv) checkPrivateCapture(modules []string) error {
	if !e.hasValuesConfigured() {
		return nil
	}
	if err := e.checkValuesDir(); err != nil {
		return err
	}
	targets, err := e.privateTargets()
	if err != nil || len(targets) == 0 {
		return err
	}
	manifest, err := config.LoadDotfiles(e.RepoDir)
	if err != nil {
		return err
	}
	for _, mod := range manifest.Modules {
		if !config.MatchesOS(mod.OS, e.OS) || len(modules) > 0 && !slices.Contains(modules, mod.Name) {
			continue
		}
		for _, rule := range mod.Files {
			raw, ok := config.TargetForOS(rule.Targets, e.OS)
			if !ok {
				continue
			}
			path, err := e.resolver.Expand(raw)
			if rule.Optional && errors.Is(err, config.ErrTargetNotFound) {
				continue
			}
			if err != nil {
				return err
			}
			for _, target := range targets {
				if err := target.check(path, rule); err != nil {
					return fmt.Errorf("%s/%s: %w", mod.Name, rule.ID, err)
				}
			}
		}
	}
	return nil
}

func (e *appEnv) initValues(dir string) error {
	if dir != "" {
		e.ValuesDir = dir
	} else if e.ValuesDir == "" {
		e.ValuesDir = filepath.Join(e.WorkspaceDir, "dots.values")
	}
	if err := e.checkValuesDir(); err != nil {
		return err
	}
	if e.DryRun {
		return e.println("Would initialize dots.values at", e.ValuesDir)
	}
	created, err := values.Init(e.ValuesDir)
	if err != nil {
		return err
	}
	if err := e.initCheckout("dots.values", e.ValuesDir, created); err != nil {
		return err
	}
	return e.println("Edit values.yaml in", e.ValuesDir, "and push it to a private GitHub repository.")
}

func (e *appEnv) initCheckout(name, dir string, created []string) error {
	if _, err := os.Stat(filepath.Join(dir, ".git")); errors.Is(err, fs.ErrNotExist) {
		if err := e.RunInDir(e.ctx, dir, "git", "init"); err != nil {
			return fmt.Errorf("git init %s: %w", name, err)
		}
	} else if err != nil {
		return err
	}
	for _, file := range created {
		if err := e.println("Created", filepath.Join(dir, file)); err != nil {
			return err
		}
	}
	return nil
}

func (e *appEnv) rememberCheckout(repo, dir string, save func(string, string, string) error) error {
	path, err := config.UserConfigPath(e.OS, os.Getenv)
	if err != nil {
		return err
	}
	if err := values.CheckOutsideRepo(e.RepoDir, path); err != nil {
		return err
	}
	dir, err = filepath.Abs(dir)
	if err != nil {
		return err
	}
	return save(path, repo, dir)
}

func (e *appEnv) pullValues(flags valuesFlags, noGit bool) error {
	if flags.skip || !e.hasValuesConfigured() {
		return nil
	}
	if err := e.prepareValues(noGit); err != nil {
		return err
	}
	return e.applyValues(flags.noFetch)
}

func (e *appEnv) prepareValues(noGit bool) error {
	if err := e.checkValuesDir(); err != nil {
		return err
	}
	if noGit {
		return nil
	}
	return e.prepareCheckout("dots.values", e.ValuesDir, e.ValuesRepo, e.hasValuesCheckout)
}

func (e *appEnv) prepareCheckout(name, dir, remote string, hasManifest func() bool) error {
	if _, err := os.Stat(filepath.Join(dir, ".git")); errors.Is(err, fs.ErrNotExist) {
		if remote == "" || hasManifest() {
			return nil // A local, unversioned checkout is also usable.
		}
		if e.DryRun {
			return e.println("Would clone", name, "into", dir)
		}
		// Git diagnostics may echo private URLs.
		cmd := exec.CommandContext(e.ctx, "git", "clone", "--", remote, dir)
		if err := cmd.Run(); err != nil {
			return fmt.Errorf("git clone %s into %s: %w", name, dir, err)
		}
		return nil
	} else if err != nil {
		return err
	}
	if e.DryRun {
		return e.println("Would pull", name, "in", dir)
	}
	repo := gitops.New(dir)
	origin, err := repo.HasRemote(e.ctx, "origin")
	if err != nil || !origin {
		return err
	}
	if _, err := repo.PullRebase(e.ctx); err != nil {
		return fmt.Errorf("git pull --rebase failed in %s, check the checkout and its upstream", name)
	}
	return nil
}

func (e *appEnv) applyValues(noFetch bool) error {
	if err := e.checkValuesDir(); err != nil {
		return err
	}
	if e.DryRun && !e.hasValuesCheckout() && e.ValuesRepo != "" {
		return e.println("Would apply dots.values after checkout")
	}
	actions, err := values.Apply(e.ctx, e.ValuesDir, e.resolver, values.ApplyOptions{DryRun: e.DryRun, NoFetch: noFetch})
	w := e.table()
	w.row("\nValues\t%s", e.ValuesDir)
	for _, a := range actions {
		w.row("%s\t%s\t%s\t%s\t%s", a.Kind, a.Name, a.Status, a.Target, a.Detail)
	}
	return errors.Join(err, w.flush())
}

func (e *appEnv) saveValues(message string, noCommit, noPush bool) error {
	if err := e.checkValuesDir(); err != nil {
		return err
	}
	// Never let Git walk up to a parent checkout and stage unrelated files.
	if _, err := os.Stat(filepath.Join(e.ValuesDir, ".git")); err != nil {
		return fmt.Errorf("expected a dots.values Git checkout: %w", err)
	}
	if noCommit || e.DryRun {
		return e.println("Leaving dots.values uncommitted in", e.ValuesDir)
	}
	return e.commitCheckout("dots.values", e.ValuesDir, message, noPush)
}

func (e *appEnv) commitCheckout(name, dir, message string, noPush bool) error {
	repo := gitops.New(dir)
	created, err := repo.CommitAndPush(e.ctx, message, false)
	if err != nil {
		return err
	}
	if created {
		if err := e.println("Committed", name+":", message); err != nil {
			return err
		}
	} else if err := e.println("Nothing to commit in", name+"."); err != nil {
		return err
	}
	if noPush {
		return nil
	}
	origin, err := repo.HasRemote(e.ctx, "origin")
	if err != nil || !origin {
		return err
	}
	branch, err := repo.CurrentBranch(e.ctx)
	if err != nil {
		return err
	}
	if branch == "" {
		return fmt.Errorf("cannot push %s from detached HEAD", name)
	}
	cmd := exec.CommandContext(e.ctx, "git", "push", "--set-upstream", "origin", branch)
	cmd.Dir = dir
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("git push %s: %w", name, err)
	}
	return e.println("Pushed", name, "to origin.")
}

func displayRepo(raw string) string {
	if raw == "" {
		return "(local only)"
	}
	if !strings.Contains(raw, "://") {
		return raw
	}
	u, err := url.Parse(raw)
	if err != nil {
		return "***"
	}
	if u.Scheme != "ssh" {
		u.User = nil
	} else if u.User != nil {
		u.User = url.User(u.User.Username())
	}
	u.RawQuery, u.Fragment = "", ""
	return u.String()
}

func (e *appEnv) valuesStatus(detailed bool) error {
	if !e.hasValuesConfigured() {
		return e.println("Values: not configured. Run dots values init to get started.")
	}
	w := e.table()
	w.row("\nValues\t%s\nValues repo\t%s", e.ValuesDir, displayRepo(e.ValuesRepo))
	if detailed {
		if _, err := os.Stat(filepath.Join(e.ValuesDir, ".git")); err == nil {
			e.gitStatus(w, gitops.New(e.ValuesDir))
		} else {
			w.row("Git\tno local checkout")
		}
	}
	cfg, err := config.LoadValues(e.ValuesDir)
	if errors.Is(err, fs.ErrNotExist) {
		w.row("Values\tvalues.yaml missing")
		return w.flush()
	}
	if err != nil {
		return errors.Join(err, w.flush())
	}
	w.row("Clash subscriptions\t%d", len(cfg.Clash.Subscriptions))
	if detailed {
		if len(cfg.Clash.Subscriptions) > 0 {
			w.row("NAME\tACTIVE\tURL")
			for _, sub := range cfg.Clash.Subscriptions {
				w.row("%s\t%t\t%s", sub.Name, sub.Active, values.MaskURL(sub.URL))
			}
		}
		w.row("zed_local keys\t%s", strings.Join(slices.Sorted(maps.Keys(cfg.ZedLocal)), ", "))
		w.row("Private files\t%d", len(cfg.Files))
	}
	return w.flush()
}
