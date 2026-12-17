package cli

import (
	"fmt"
	"strings"
	"text/tabwriter"

	"github.com/spf13/cobra"

	"github.com/Zhaoyikaiii/dot/internal/gitops"
	"github.com/Zhaoyikaiii/dot/internal/syncer"
)

func newStatusCmd() *cobra.Command {
	return newModuleCommand("status", "Inspect Git, dotfiles, global rules and workspace repositories", func(e *appEnv, modules []string) error {
		if err := e.printRepo(); err != nil {
			return err
		}
		engine, err := e.dotfiles()
		if err != nil {
			return err
		}
		items, err := engine.Status(syncer.Options{Modules: modules, DryRun: true})
		if err != nil {
			return err
		}
		w := e.table()
		w.row("\nMODULE\tFILE\tSTATUS\tDETAIL")
		for _, item := range items {
			state := strings.ReplaceAll(string(item.State), "-", "_")
			w.row("%s\t%s\t%s\t%s", item.Module, item.ID, state, item.Detail)
		}
		if err := w.flush(); err != nil {
			return err
		}
		if e.hasRulesConfigured() {
			if err := e.rulesStatus(false); err != nil {
				return err
			}
		}
		if err := e.workspaceStatus(); err != nil {
			return err
		}
		if e.hasValuesConfigured() {
			return e.valuesStatus(false)
		}
		return nil
	})
}

func (e *appEnv) printRepo() error {
	w := e.table()
	w.row("Repo\t%s\nOS\t%s", e.RepoDir, e.OS)
	e.gitStatus(w, e.git)
	return w.flush()
}

func (e *appEnv) gitStatus(w *outputTable, repo *gitops.Repo) {
	branch, err := repo.CurrentBranch(e.ctx)
	if err != nil {
		e.log.Warn("Git status unavailable", "error", err)
		w.row("Git\tunavailable")
		return
	}
	if branch == "" {
		branch = "detached HEAD"
	}
	w.row("Branch\t%s", branch)
	status, err := repo.StatusShort(e.ctx)
	if err != nil {
		e.log.Warn("Git working tree unavailable", "error", err)
		status = "unavailable"
	} else if status == "" {
		status = "clean"
	}
	w.row("Working tree\t%s", strings.ReplaceAll(status, "\n", "\n\t"))
}

// A tabwriter can write to the underlying stream before Flush. Keep the first
// error so commands can check the whole table in one place.
type outputTable struct {
	writer *tabwriter.Writer
	err    error
}

func (e *appEnv) table() *outputTable {
	return &outputTable{writer: tabwriter.NewWriter(e.out, 0, 4, 2, ' ', 0)}
}

func (w *outputTable) row(format string, args ...any) {
	if w.err == nil {
		_, w.err = fmt.Fprintf(w.writer, format+"\n", args...)
	}
}

func (w *outputTable) flush() error {
	if w.err != nil {
		return w.err
	}
	return w.writer.Flush()
}
