package cli

import (
	"github.com/spf13/cobra"

	"github.com/Zhaoyikaiii/dot/internal/apps"
)

func newBootstrapCmd() *cobra.Command {
	var skipApps, skipWorkspace, skipDotfiles, skipRules, noGit bool
	var private valuesFlags
	var groups []string
	cmd := newCommand("bootstrap", "Set up a new machine from this checkout", func(e *appEnv) error {
		if !skipWorkspace {
			if err := e.ensureWorkspace(false, noGit); err != nil {
				return err
			}
		}
		if !skipApps {
			if err := e.installApps(apps.InstallOptions{Groups: groups}); err != nil {
				return err
			}
		}
		withValues := !private.skip && (e.ValuesRepo != "" || e.hasValuesCheckout())
		if withValues {
			if err := e.prepareValues(noGit); err != nil {
				return err
			}
			if e.ValuesRepo != "" && !e.DryRun {
				if err := e.rememberValues(); err != nil {
					return err
				}
			}
		}
		if err := e.apply(nil, skipDotfiles, skipRules); err != nil || !withValues {
			return err
		}
		return e.applyValues(private.noFetch)
	})
	private.bind(cmd)
	flags := cmd.Flags()
	flags.BoolVar(&skipApps, "skip-apps", false, "Skip application installation")
	flags.StringSliceVar(&groups, "group", nil, "Install only these app groups during bootstrap")
	flags.BoolVar(&skipWorkspace, "skip-workspace", false, "Skip workspace setup")
	flags.BoolVar(&skipDotfiles, "skip-dotfiles", false, "Skip dotfiles")
	flags.BoolVar(&skipRules, "skip-rules", false, "Skip global rules and skills")
	flags.BoolVar(&noGit, "no-git", false, "Skip Git clones and pulls")
	return cmd
}
