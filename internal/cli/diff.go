package cli

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/Zhaoyikaiii/dot/internal/config"
	"github.com/Zhaoyikaiii/dot/internal/syncer"
)

func newModuleCommand(use, short string, run func(*appEnv, []string) error) *cobra.Command {
	var modules []string
	cmd := newCommand(use, short, func(e *appEnv) error { return run(e, modules) })
	cmd.Flags().StringSliceVar(&modules, "module", nil, "Limit dotfiles to these modules")
	return cmd
}

func (e *appEnv) dotfiles() (*syncer.Engine, error) {
	manifest, err := config.LoadDotfiles(e.RepoDir)
	if err != nil {
		return nil, err
	}
	return syncer.New(e.RepoDir, e.resolver, manifest), nil
}

func newDiffCmd() *cobra.Command {
	return newModuleCommand("diff", "Show local dotfile differences against the repository", func(e *appEnv, modules []string) error {
		engine, err := e.dotfiles()
		if err != nil {
			return err
		}
		diff, err := engine.Diff(syncer.Options{Modules: modules, DryRun: true})
		if err != nil {
			return err
		}
		if diff == "" {
			diff = "No dotfile differences.\n"
		}
		_, err = fmt.Fprint(e.out, diff)
		return err
	})
}
