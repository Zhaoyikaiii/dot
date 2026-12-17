package cli

import (
	"errors"

	"github.com/spf13/cobra"

	"github.com/Zhaoyikaiii/dot/internal/config"
	"github.com/Zhaoyikaiii/dot/internal/workspace"
)

func newWorkspaceCmd() *cobra.Command {
	cmd := &cobra.Command{Use: "workspace", Short: "Manage workspace repositories"}
	cmd.AddCommand(
		newCommand("init", "Create the workspace and clone missing repositories", func(e *appEnv) error {
			return e.ensureWorkspace(false, false)
		}),
		newCommand("status", "Check which repositories exist", func(e *appEnv) error {
			return e.workspaceStatus()
		}),
	)
	return cmd
}

func (e *appEnv) workspaceStatus() error { return e.ensureWorkspace(true, false) }

func (e *appEnv) workspaceManifest() (config.WorkspaceManifest, error) {
	m, err := config.LoadWorkspace(e.RepoDir)
	if e.workspaceOverride {
		m.Roots = map[string]string{"default": "${WORKSPACE}"}
	}
	return m, err
}

func (e *appEnv) ensureWorkspace(status, noGit bool) error {
	m, err := e.workspaceManifest()
	if err != nil {
		return err
	}
	if noGit {
		m.Repos = nil
	}
	root, results, err := workspace.Ensure(e.ctx, m, e.resolver, e.commandRunner, status || e.DryRun)
	w := e.table()
	if root != "" {
		w.row("\nWorkspace: %s", root)
	}
	w.row("REPO\tSTATUS\tPATH")
	for _, r := range results {
		action := r.Action
		if status && action == "would-clone" {
			action = "missing"
		}
		if r.Detail != "" {
			e.log.Warn("Workspace repository skipped", "repo", r.Name, "detail", r.Detail)
		}
		w.row("%s\t%s\t%s", r.Name, action, r.Dir)
	}
	return errors.Join(err, w.flush())
}
