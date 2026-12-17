package cli

import (
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/Zhaoyikaiii/dot/internal/config"
	"github.com/Zhaoyikaiii/dot/internal/gitops"
	"github.com/Zhaoyikaiii/dot/internal/rules"
	"github.com/Zhaoyikaiii/dot/internal/values"
)

func newRulesCmd() *cobra.Command {
	cmd := &cobra.Command{Use: "rules", Short: "Manage global and project agent instructions"}
	var initDir string
	initCmd := newCommand("init", "Create a standalone dots.rules repository", func(e *appEnv) error {
		return e.initRules(initDir)
	})
	initCmd.Flags().StringVar(&initDir, "dir", "", "Directory to initialize (defaults to the configured checkout)")
	list := newCommand("list", "List rule profiles and global targets", listRules)
	status := newCommand("status", "Inspect the rules checkout and preview global changes", func(e *appEnv) error {
		return e.rulesStatus(true)
	})

	var targets []string
	var noGit bool
	pull := newCommand("pull", "Clone or update dots.rules and sync global targets", func(e *appEnv) error {
		return e.pullRules(targets, noGit)
	})
	pull.Flags().BoolVar(&noGit, "no-git", false, "Use the existing checkout without cloning or pulling")
	sync := newCommand("sync", "Sync local instructions, rules and skills without pulling", func(e *appEnv) error {
		return e.syncRules(targets, e.DryRun)
	})
	for _, c := range []*cobra.Command{pull, sync} {
		c.Flags().StringSliceVar(&targets, "target", nil, "Limit sync to these global targets")
	}

	var profiles []string
	var dir string
	apply := newCommand("apply", "Apply rule profiles to a project", func(e *appEnv) error {
		if len(profiles) == 0 {
			return errors.New("specify at least one --profile")
		}
		m, err := e.loadRules()
		if err != nil {
			return err
		}
		actions, err := rules.ApplyProject(e.RulesDir, dir, m, profiles, e.DryRun)
		return errors.Join(err, e.printRules(actions, e.DryRun))
	})
	apply.Flags().StringSliceVar(&profiles, "profile", nil, "Profiles to apply in order, e.g. go,frontend,testing")
	apply.Flags().StringVar(&dir, "dir", ".", "Project directory")

	var message string
	var noCommit, noPush bool
	save := newCommand("save", "Scan, commit and push dots.rules changes", func(e *appEnv) error {
		return e.saveRules(message, noCommit, noPush)
	})
	save.Flags().StringVarP(&message, "message", "m", "chore(rules): save agent rules and skills", "Commit message")
	save.Flags().BoolVar(&noCommit, "no-commit", false, "Scan without committing changes")
	save.Flags().BoolVar(&noPush, "no-push", false, "Commit without pushing")
	cmd.AddCommand(initCmd, list, status, pull, sync, apply, save)
	return cmd
}

var errNoRules = errors.New("dots.rules is not configured, use dots rules init or set --rules-repo or --rules-dir")

func (e *appEnv) hasRulesConfigured() bool {
	if e.RulesRepo == "" && e.RulesDir == e.RepoDir {
		// Pulling dot may have removed the legacy manifest since startup.
		return e.hasRulesCheckout()
	}
	return e.RulesRepo != "" || e.RulesDir != ""
}

func (e *appEnv) hasRulesCheckout() bool {
	if e.RulesDir == "" {
		return false
	}
	info, err := os.Stat(filepath.Join(e.RulesDir, "rules.yaml"))
	if errors.Is(err, fs.ErrNotExist) {
		info, err = os.Stat(filepath.Join(e.RulesDir, "manifests", "rules.yaml"))
	}
	return err == nil && info.Mode().IsRegular()
}

func (e *appEnv) loadRules() (config.RulesManifest, error) {
	if e.RulesDir == "" {
		return config.RulesManifest{}, errNoRules
	}
	m, err := config.LoadRules(e.RulesDir)
	if errors.Is(err, fs.ErrNotExist) {
		return m, fmt.Errorf("missing rules.yaml in %s, run dots rules pull or dots rules init: %w", e.RulesDir, err)
	}
	return m, err
}

func (e *appEnv) checkStandaloneRules() error {
	if e.RulesDir == "" {
		return errNoRules
	}
	inside, err := values.Within(e.RepoDir, e.RulesDir)
	if inside {
		return errors.New("dots.rules must be outside the dot checkout")
	}
	return err
}

func (e *appEnv) initRules(dir string) error {
	if dir != "" {
		e.RulesDir = dir
	} else if e.RulesDir == "" || e.RulesDir == e.RepoDir {
		e.RulesDir = filepath.Join(e.WorkspaceDir, "dots.rules")
	}
	if err := e.checkStandaloneRules(); err != nil {
		return err
	}
	if e.DryRun {
		return e.println("Would initialize dots.rules at", e.RulesDir)
	}
	created, err := rules.Init(e.RulesDir)
	if err != nil {
		return err
	}
	if err := e.initCheckout("dots.rules", e.RulesDir, created); err != nil {
		return err
	}
	return e.println("Edit rules.yaml and AGENTS.base.md in", e.RulesDir)
}

func listRules(e *appEnv) error {
	m, err := e.loadRules()
	if err != nil {
		return err
	}
	w := e.table()
	w.row("PROFILE\tRULE FILES")
	for _, name := range slices.Sorted(maps.Keys(m.Profiles)) {
		w.row("%s\t%s", name, strings.Join(m.Profiles[name].Rules, ", "))
	}
	w.row("\nGLOBAL TARGET\tPROFILE\tOS")
	for _, target := range m.GlobalTargets {
		profile := target.Profile
		if profile == "" {
			profile = "global"
		}
		platforms := strings.Join(target.OS, ", ")
		if platforms == "" {
			platforms = "all"
		}
		w.row("%s\t%s\t%s", target.Name, profile, platforms)
	}
	return w.flush()
}

func (e *appEnv) rulesStatus(detailed bool) error {
	if !e.hasRulesConfigured() {
		return e.println("Rules: not configured. Run dots rules init to get started.")
	}
	w := e.table()
	w.row("\nRules\t%s\nRules repo\t%s", e.RulesDir, displayRepo(e.RulesRepo))
	if detailed {
		if _, err := os.Stat(filepath.Join(e.RulesDir, ".git")); err == nil {
			e.gitStatus(w, gitops.New(e.RulesDir))
		} else {
			w.row("Git\tno local checkout")
		}
	}
	if !e.hasRulesCheckout() {
		w.row("Rules\trules.yaml missing")
		return w.flush()
	}
	if err := w.flush(); err != nil {
		return err
	}
	return e.syncRules(nil, true)
}

func (e *appEnv) prepareRules(noGit bool) error {
	if !e.hasRulesConfigured() {
		return errNoRules
	}
	// The main checkout already owns Git operations for legacy manifests.
	if noGit || e.RulesDir == e.RepoDir {
		return nil
	}
	if err := e.checkStandaloneRules(); err != nil {
		return err
	}
	return e.prepareCheckout("dots.rules", e.RulesDir, e.RulesRepo, e.hasRulesCheckout)
}

func (e *appEnv) pullRules(targets []string, noGit bool) error {
	if err := e.prepareRules(noGit); err != nil {
		return err
	}
	return e.syncRules(targets, e.DryRun)
}

func (e *appEnv) syncRules(targets []string, dryRun bool) error {
	if dryRun && e.RulesRepo != "" && !e.hasRulesCheckout() {
		return e.println("Would sync dots.rules after checkout")
	}
	m, err := e.loadRules()
	if err != nil {
		return err
	}
	actions, err := rules.SyncGlobal(e.RulesDir, m, e.resolver, rules.SyncOptions{Targets: targets, DryRun: dryRun})
	return errors.Join(err, e.printRules(actions, dryRun))
}

func (e *appEnv) saveRules(message string, noCommit, noPush bool) error {
	if err := e.checkStandaloneRules(); err != nil {
		return err
	}
	if _, err := os.Stat(filepath.Join(e.RulesDir, ".git")); err != nil {
		return fmt.Errorf("expected a dots.rules Git checkout: %w", err)
	}
	if !e.hasRulesCheckout() {
		return fmt.Errorf("missing rules.yaml in %s", e.RulesDir)
	}
	if _, err := e.scanFiles(e.RulesDir, true); err != nil {
		return err
	}
	if noCommit || e.DryRun {
		return e.println("Leaving dots.rules uncommitted in", e.RulesDir)
	}
	return e.commitCheckout("dots.rules", e.RulesDir, message, noPush)
}

// SyncGlobal emits one action per file, in target order.
func (e *appEnv) printRules(actions []rules.Action, dryRun bool) error {
	w := e.table()
	w.row("\nRULE TARGET\tSTATUS\tCHANGED\tSKIPPED")
	for len(actions) > 0 {
		name, status := actions[0].Target, "synced"
		changed, skipped := 0, 0
		for len(actions) > 0 && actions[0].Target == name {
			a := actions[0]
			actions = actions[1:]
			e.log.Debug("rule action", "target", name, "kind", a.Kind, "path", a.Path, "changed", a.Changed)
			if a.Changed {
				changed++
				status = "changed"
				if dryRun {
					status = "would change"
				}
			} else if a.Skipped {
				skipped++
				if a.Kind == "target" {
					status = "skipped (" + a.Detail + ")"
				}
			}
		}
		w.row("%s\t%s\t%d\t%d", name, status, changed, skipped)
	}
	return w.flush()
}
