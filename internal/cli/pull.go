package cli

import (
	"errors"

	"github.com/spf13/cobra"

	"github.com/Zhaoyikaiii/dot/internal/syncer"
)

func newPullCmd() *cobra.Command {
	var noGit, skipRules, onlyRules bool
	var private valuesFlags
	cmd := newModuleCommand("pull", "Update the repository and apply dotfiles, rules and skills", func(e *appEnv, modules []string) error {
		if !noGit && !e.DryRun {
			if _, err := e.pullOrigin(); err != nil {
				return err
			}
		}
		if err := e.apply(modules, onlyRules, skipRules); err != nil || onlyRules {
			return err
		}
		return e.pullValues(private, noGit)
	})
	private.bind(cmd)
	cmd.Flags().BoolVar(&noGit, "no-git", false, "Skip git pull --rebase")
	cmd.Flags().BoolVar(&skipRules, "skip-rules", false, "Skip global rules and skills")
	cmd.Flags().BoolVar(&onlyRules, "only-rules", false, "Apply only global rules and skills")
	cmd.MarkFlagsMutuallyExclusive("skip-rules", "only-rules")
	return cmd
}

// Return whether origin exists so sync can push only after a successful apply.
func (e *appEnv) pullOrigin() (bool, error) {
	ok, err := e.git.HasRemote(e.ctx, "origin")
	if err != nil || !ok {
		return false, err
	}
	output, err := e.git.PullRebase(e.ctx)
	if output != "" {
		err = errors.Join(err, e.println(output))
	}
	return true, err
}

func (e *appEnv) apply(modules []string, skipDotfiles, skipRules bool) error {
	if !skipDotfiles {
		engine, err := e.dotfiles()
		if err != nil {
			return err
		}
		results, err := engine.Pull(syncer.Options{Modules: modules, DryRun: e.DryRun})
		if err := errors.Join(err, e.printDotfiles(results)); err != nil {
			return err
		}
	}
	if !skipRules {
		return e.syncRules(nil, e.DryRun)
	}
	return nil
}

func (e *appEnv) printDotfiles(results []syncer.ActionResult) error {
	w := e.table()
	for _, r := range results {
		action := "skipped"
		if r.Changed {
			action = "changed"
			if e.DryRun {
				action = "would change"
			}
		}
		path := r.TargetPath
		if r.Skipped {
			path += " (" + r.Detail + ")"
		}
		if r.BackupPath != "" {
			path += " (backup: " + r.BackupPath + ")"
		}
		w.row("%s\t%s/%s\t%s\t%s", r.Direction, r.Module, r.ID, action, path)
	}
	return w.flush()
}
