package cli

import (
	"errors"
	"slices"

	"github.com/spf13/cobra"

	"github.com/Zhaoyikaiii/dot/internal/apps"
	"github.com/Zhaoyikaiii/dot/internal/config"
)

func newAppsCmd() *cobra.Command {
	cmd := &cobra.Command{Use: "apps", Short: "Inspect and install applications"}
	var groups []string
	list := newCommand("list", "List applications and their installation status", func(e *appEnv) error {
		m, err := config.LoadApps(e.RepoDir)
		if err != nil {
			return err
		}
		w := e.table()
		w.row("NAME\tGROUP\tSTATUS\tMANAGER\tPACKAGE")
		for _, s := range apps.New(e.OS, e.resolver, e.commandRunner).Inspect(m) {
			if len(groups) > 0 && !slices.Contains(groups, s.Group) {
				continue
			}
			status := "missing"
			switch {
			case s.Installed:
				status = "installed"
			case !s.Supported:
				status = "unsupported"
			case s.Detail != "":
				status = "unknown"
				e.log.Warn("Cannot inspect application", "name", s.Name, "detail", s.Detail)
			}
			w.row("%s\t%s\t%s\t%s\t%s", s.Name, s.Group, status, s.Manager, s.Package)
		}
		return w.flush()
	})
	list.Flags().StringSliceVar(&groups, "group", nil, "List only these groups")

	var opts apps.InstallOptions
	install := newCommand("install", "Install missing applications", func(e *appEnv) error {
		return e.installApps(opts)
	})
	install.Flags().StringSliceVar(&opts.Only, "only", nil, "Install only these applications")
	install.Flags().StringSliceVar(&opts.Groups, "group", nil, "Install only these groups")
	install.Flags().BoolVar(&opts.Force, "force", false, "Reinstall detected applications")
	cmd.AddCommand(list, install)
	return cmd
}

func (e *appEnv) installApps(opts apps.InstallOptions) error {
	m, err := config.LoadApps(e.RepoDir)
	if err != nil {
		return err
	}
	opts.DryRun = e.DryRun
	results, err := apps.New(e.OS, e.resolver, e.commandRunner).Install(e.ctx, m, opts)
	w := e.table()
	w.row("\nAPP\tACTION")
	for _, s := range results {
		w.row("%s\t%s", s.Name, s.Detail)
	}
	return errors.Join(err, w.flush())
}
