package cli

import (
	"github.com/spf13/cobra"

	"github.com/Zhaoyikaiii/dot/internal/apps"
	"github.com/Zhaoyikaiii/dot/internal/config"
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
				if err := e.rememberCheckout(e.ValuesRepo, e.ValuesDir, config.SaveUserConfigAt); err != nil {
					return err
				}
			}
		}
		if !skipDotfiles {
			if err := e.applyDotfiles(nil); err != nil {
				return err
			}
		}
		if !skipRules && (e.RulesRepo != "" || e.hasRulesCheckout()) {
			if err := e.prepareRules(noGit); err != nil {
				return err
			}
			if e.RulesRepo != "" && !e.DryRun {
				if err := e.rememberCheckout(e.RulesRepo, e.RulesDir, config.SaveRulesUserConfigAt); err != nil {
					return err
				}
			}
			if err := e.syncRules(nil, e.DryRun); err != nil {
				return err
			}
		}
		if withValues {
			return e.applyValues(private.noFetch)
		}
		return nil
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
