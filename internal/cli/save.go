package cli

import (
	"errors"

	"github.com/spf13/cobra"

	"github.com/Zhaoyikaiii/dot/internal/syncer"
)

const defaultMessage = "chore(dot): save local configs"

func newSaveCmd() *cobra.Command {
	var message string
	var noCommit, noPush bool
	cmd := newModuleCommand("save", "Capture local dotfiles in the repository", func(e *appEnv, modules []string) error {
		if err := e.capture(modules); err != nil {
			return err
		}
		stat, err := e.git.DiffStat(e.ctx)
		if err != nil {
			if !noCommit && !e.DryRun {
				return err
			}
			e.log.Warn("Git diff stat unavailable")
		} else if stat != "" {
			if err := e.println(stat); err != nil {
				return err
			}
		}
		if noCommit || e.DryRun {
			return nil
		}
		return e.commit(message, !noPush)
	})
	flags := cmd.Flags()
	flags.StringVarP(&message, "message", "m", defaultMessage, "Commit message")
	flags.BoolVar(&noCommit, "no-commit", false, "Leave changes uncommitted")
	flags.BoolVar(&noPush, "no-push", false, "Commit without pushing")
	return cmd
}

func (e *appEnv) capture(modules []string) error {
	engine, err := e.dotfiles()
	if err != nil {
		return err
	}
	results, err := engine.Save(syncer.Options{Modules: modules, DryRun: e.DryRun})
	return errors.Join(err, e.printDotfiles(results))
}

func (e *appEnv) commit(message string, push bool) error {
	created, err := e.git.CommitAndPush(e.ctx, message, push)
	if created {
		return errors.Join(err, e.println("Committed:", message))
	} else if err == nil {
		return e.println("Nothing to commit.")
	}
	return err
}
