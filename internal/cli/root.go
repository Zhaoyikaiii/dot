// Package cli defines the dots command tree.
package cli

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"

	"github.com/spf13/cobra"

	"github.com/Zhaoyikaiii/dot/internal/config"
	"github.com/Zhaoyikaiii/dot/internal/gitops"
)

// Version can be set at build time with -ldflags -X.
var Version = "dev"

func Execute() error { return NewRootCmd().Execute() }

func NewRootCmd() *cobra.Command {
	root := &cobra.Command{
		Use:          "dots",
		Short:        "Manage cross-platform dotfiles, agent rules, skills, apps, and workspace",
		Version:      Version,
		SilenceUsage: true,
	}
	flags := root.PersistentFlags()
	flags.String("repo", "", "Dot repository path (DOT_REPO)")
	flags.String("workspace", "", "Workspace root (DOT_WORKSPACE)")
	flags.String("rules-repo", "", "Standalone dots.rules Git URL or owner/repo (DOT_RULES_REPO)")
	flags.String("rules-dir", "", "Local dots.rules checkout (DOT_RULES_DIR)")
	flags.String("values-repo", "", "Private dots.values Git URL or owner/repo (DOT_VALUES_REPO)")
	flags.String("values-dir", "", "Local dots.values checkout (DOT_VALUES_DIR)")
	flags.String("os", "", "Target OS for inspection or dry runs: windows, darwin, linux (DOT_OS)")
	flags.Bool("dry-run", false, "Preview changes without writing files, installing or pushing")
	flags.BoolP("verbose", "v", false, "Enable debug logging")
	root.AddCommand(
		newStatusCmd(), newDiffCmd(), newPullCmd(), newSaveCmd(), newSyncCmd(),
		newRulesCmd(), newAppsCmd(), newWorkspaceCmd(), newBootstrapCmd(), newDoctorCmd(), newValuesCmd(),
	)
	return root
}

type appEnv struct {
	config.RuntimeConfig
	commandRunner
	ctx               context.Context
	resolver          *config.Resolver
	git               *gitops.Repo
	log               *slog.Logger
	workspaceOverride bool
}

// Resolve settings only for runnable commands, so help and version work anywhere.
func newCommand(use, short string, run func(*appEnv) error) *cobra.Command {
	return &cobra.Command{
		Use: use, Short: short, Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			env, err := runtimeContext(cmd)
			if err != nil {
				return err
			}
			if cmd.Parent() == cmd.Root() && (use == "save" || use == "sync" || use == "diff") {
				modules, _ := cmd.Flags().GetStringSlice("module")
				if err := env.checkPrivateCapture(modules); err != nil {
					return err
				}
			}
			return run(env)
		},
	}
}

func runtimeContext(cmd *cobra.Command) (*appEnv, error) {
	flags := cmd.Flags()
	repo, _ := flags.GetString("repo")
	ws, _ := flags.GetString("workspace")
	goos, _ := flags.GetString("os")
	dryRun, _ := flags.GetBool("dry-run")
	verbose, _ := flags.GetBool("verbose")
	cfg, err := config.LoadRuntime(repo, ws, dryRun, verbose)
	if err != nil {
		return nil, err
	}
	if goos != "" {
		cfg.OS = goos
	}
	if flags.Changed("rules-repo") {
		cfg.RulesRepo, _ = flags.GetString("rules-repo")
	}
	if flags.Changed("rules-dir") {
		cfg.RulesDir, _ = flags.GetString("rules-dir")
	}
	cfg.RulesRepo = config.NormalizeSSHRepo(cfg.RulesRepo)
	// A remote supplied on the CLI supersedes the legacy in-tree fallback.
	if cfg.RulesRepo != "" && (cfg.RulesDir == "" || cfg.RulesDir == cfg.RepoDir && !flags.Changed("rules-dir")) {
		cfg.RulesDir = filepath.Join(cfg.WorkspaceDir, "dots.rules")
	}
	if flags.Changed("values-repo") {
		cfg.ValuesRepo, _ = flags.GetString("values-repo")
	}
	if flags.Changed("values-dir") {
		cfg.ValuesDir, _ = flags.GetString("values-dir")
	}
	cfg.ValuesRepo = config.NormalizeSSHRepo(cfg.ValuesRepo)
	if cfg.ValuesDir == "" && cfg.ValuesRepo != "" {
		cfg.ValuesDir = filepath.Join(cfg.WorkspaceDir, "dots.values")
	}
	switch cfg.OS {
	case "windows", "darwin", "linux":
	default:
		return nil, fmt.Errorf("unsupported OS %q (expected windows, darwin or linux)", cfg.OS)
	}
	level := slog.LevelWarn
	if cfg.Verbose {
		level = slog.LevelDebug
	}
	log := slog.New(slog.NewTextHandler(cmd.ErrOrStderr(), &slog.HandlerOptions{Level: level}))
	log.Debug(cmd.CommandPath(), "repo", cfg.RepoDir, "workspace", cfg.WorkspaceDir, "os", cfg.OS, "dry-run", cfg.DryRun)
	return &appEnv{
		RuntimeConfig:     cfg,
		commandRunner:     commandRunner{cmd.InOrStdin(), cmd.OutOrStdout(), cmd.ErrOrStderr()},
		ctx:               cmd.Context(),
		log:               log,
		git:               gitops.New(cfg.RepoDir),
		resolver:          config.NewResolver(cfg.OS, cfg.RepoDir, cfg.WorkspaceDir, nil),
		workspaceOverride: ws != "" || os.Getenv("DOT_WORKSPACE") != "",
	}, nil
}

func (e *appEnv) println(args ...any) error {
	_, err := fmt.Fprintln(e.out, args...)
	return err
}

// Both installers and workspace clones must inherit Cobra's redirected streams.
type commandRunner struct {
	in          io.Reader
	out, errOut io.Writer
}

func (commandRunner) LookPath(name string) (string, error) { return exec.LookPath(name) }

func (r commandRunner) Run(ctx context.Context, name string, args ...string) error {
	return r.RunInDir(ctx, "", name, args...)
}

func (r commandRunner) RunInDir(ctx context.Context, dir, name string, args ...string) error {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Dir = dir
	cmd.Stdin, cmd.Stdout, cmd.Stderr = r.in, r.out, r.errOut
	return cmd.Run()
}
