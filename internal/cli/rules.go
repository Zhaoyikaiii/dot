package cli

import (
	"errors"
	"maps"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/Zhaoyikaiii/dot/internal/config"
	"github.com/Zhaoyikaiii/dot/internal/rules"
)

func newRulesCmd() *cobra.Command {
	cmd := &cobra.Command{Use: "rules", Short: "Manage global and project agent instructions"}
	list := newCommand("list", "List rule profiles and global targets", listRules)

	var targets []string
	sync := newCommand("sync", "Sync global instructions, rules and skills", func(e *appEnv) error {
		return e.syncRules(targets, e.DryRun)
	})
	sync.Flags().StringSliceVar(&targets, "target", nil, "Limit sync to these global targets")

	var profiles []string
	var dir string
	apply := newCommand("apply", "Apply rule profiles to a project", func(e *appEnv) error {
		if len(profiles) == 0 {
			return errors.New("specify at least one --profile")
		}
		m, err := config.LoadRules(e.RepoDir)
		if err != nil {
			return err
		}
		actions, err := rules.ApplyProject(e.RepoDir, dir, m, profiles, e.DryRun)
		return errors.Join(err, e.printRules(actions, e.DryRun))
	})
	apply.Flags().StringSliceVar(&profiles, "profile", nil, "Profiles to apply in order, e.g. go,frontend,testing")
	apply.Flags().StringVar(&dir, "dir", ".", "Project directory")
	cmd.AddCommand(list, sync, apply)
	return cmd
}

func listRules(e *appEnv) error {
	m, err := config.LoadRules(e.RepoDir)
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

func (e *appEnv) syncRules(targets []string, dryRun bool) error {
	m, err := config.LoadRules(e.RepoDir)
	if err != nil {
		return err
	}
	actions, err := rules.SyncGlobal(e.RepoDir, m, e.resolver, rules.SyncOptions{Targets: targets, DryRun: dryRun})
	return errors.Join(err, e.printRules(actions, dryRun))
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
