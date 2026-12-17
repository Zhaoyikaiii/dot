// Package workspace creates the configured workspace and clones missing repositories.
package workspace

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/Zhaoyikaiii/dot/internal/config"
)

type Runner interface {
	LookPath(file string) (string, error)
	RunInDir(ctx context.Context, dir, name string, args ...string) error
}

type ExecRunner struct{}

func (ExecRunner) LookPath(file string) (string, error) {
	return exec.LookPath(file)
}

func (ExecRunner) RunInDir(ctx context.Context, dir, name string, args ...string) error {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Dir = dir
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	return cmd.Run()
}

type RepoResult struct {
	Name, Repo, Dir, Action, Detail string
}

func ResolveRoot(manifest config.WorkspaceManifest, resolver config.PathResolver) (string, error) {
	goos := resolver.OS()
	raw := manifest.Roots[goos]
	if raw == "" && (goos == "darwin" || goos == "linux") {
		raw = manifest.Roots["unix"]
	}
	if raw == "" {
		raw = manifest.Roots["default"]
	}
	if raw == "" {
		return "", fmt.Errorf("workspace root not configured for %s", goos)
	}
	root, err := resolver.Expand(raw)
	if err != nil {
		return "", fmt.Errorf("expand workspace root: %w", err)
	}
	if root == "" {
		return "", fmt.Errorf("empty workspace root for %s", goos)
	}
	return root, nil
}

func Ensure(ctx context.Context, manifest config.WorkspaceManifest, resolver config.PathResolver, runner Runner, dryRun bool) (string, []RepoResult, error) {
	root, err := ResolveRoot(manifest, resolver)
	if err != nil {
		return "", nil, err
	}
	if runner == nil {
		runner = ExecRunner{}
	}
	if !dryRun {
		if err := os.MkdirAll(root, 0o755); err != nil {
			return root, nil, err
		}
	}
	var results []RepoResult
	for _, spec := range manifest.Repos {
		if err := ctx.Err(); err != nil {
			return root, results, err
		}
		result, err := ensureRepo(ctx, root, spec, runner, dryRun)
		if err != nil {
			return root, results, err
		}
		results = append(results, result)
	}
	return root, results, nil
}

func ensureRepo(ctx context.Context, root string, spec config.RepoSpec, runner Runner, dryRun bool) (RepoResult, error) {
	path := spec.Path
	if path == "" {
		path = spec.Name
	}
	if !filepath.IsLocal(path) {
		return RepoResult{}, fmt.Errorf("invalid workspace path %q for %s", path, spec.Name)
	}
	dir := filepath.Join(root, path)
	result := RepoResult{Name: spec.Name, Repo: spec.Repo, Dir: dir}
	if _, err := os.Stat(filepath.Join(dir, ".git")); err == nil {
		result.Action = "exists"
		return result, nil
	} else if !os.IsNotExist(err) {
		return result, err
	}
	if dryRun {
		result.Action = "would-clone"
		return result, nil
	}
	// The command runs inside root, which may itself be a relative path.
	dest, err := filepath.Abs(dir)
	if err != nil {
		return result, err
	}
	name, args := cloneCommand(spec, dest, runner)
	if err := runner.RunInDir(ctx, root, name, args...); err != nil {
		if ctx.Err() != nil {
			return result, ctx.Err()
		}
		if !spec.Optional {
			return result, fmt.Errorf("clone %s into %s: %w", spec.Repo, dir, err)
		}
		result.Action, result.Detail = "skipped", err.Error()
		return result, nil
	}
	result.Action = "cloned"
	return result, nil
}

var githubShorthand = regexp.MustCompile("^[A-Za-z0-9_-]+/[A-Za-z0-9_.-]+$")

func cloneCommand(spec config.RepoSpec, dest string, runner Runner) (string, []string) {
	repo := spec.Repo
	if githubShorthand.MatchString(repo) {
		if _, err := runner.LookPath("gh"); err == nil {
			args := []string{"repo", "clone", repo, dest}
			if spec.Branch != "" {
				args = append(args, "--", "--branch", spec.Branch)
			}
			return "gh", args
		}
		repo = "https://github.com/" + strings.TrimSuffix(repo, ".git") + ".git"
	}
	args := []string{"clone"}
	if spec.Branch != "" {
		args = append(args, "--branch", spec.Branch)
	}
	return "git", append(args, repo, dest)
}
