package cli

import (
	"errors"
	"fmt"

	"github.com/spf13/cobra"
)

func newSyncCmd() *cobra.Command {
	var message string
	var noPush bool
	var private valuesFlags
	cmd := newModuleCommand("sync", "Save local edits, rebase, apply updates and push", func(e *appEnv, modules []string) error {
		if err := e.capture(modules); err != nil {
			return err
		}
		var origin bool
		if !e.DryRun {
			changed, err := e.git.HasChanges(e.ctx)
			if err != nil {
				return err
			}
			if changed {
				if err := e.commit(message, false); err != nil {
					return err
				}
			}
			origin, err = e.pullOrigin()
			if err != nil {
				return err
			}
		}
		if err := e.apply(modules, false, false); err != nil {
			return err
		}
		if err := e.pullValues(private, false); err != nil {
			return err
		}
		if origin && !noPush {
			return e.pushOrigin()
		}
		return nil
	})
	private.bind(cmd)
	cmd.Flags().StringVarP(&message, "message", "m", defaultMessage, "Commit message")
	cmd.Flags().BoolVar(&noPush, "no-push", false, "Keep commits local")
	return cmd
}

// CommitAndPush skips a clean index. Push the already rebased branch without
// staging anything the apply step may have written inside the checkout.
func (e *appEnv) pushOrigin() error {
	branch, err := e.git.CurrentBranch(e.ctx)
	if err != nil {
		return err
	}
	if branch == "" {
		return errors.New("cannot push from detached HEAD")
	}
	if err := e.RunInDir(e.ctx, e.RepoDir, "git", "push", "origin", branch); err != nil {
		return fmt.Errorf("git push origin %s: %w", branch, err)
	}
	return nil
}
