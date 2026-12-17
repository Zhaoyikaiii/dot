// Package gitops runs the Git operations used by dots pull, save and sync.
package gitops

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"
)

type Repo struct {
	dir string
}

func New(dir string) *Repo {
	return &Repo{dir: dir}
}

func (r *Repo) git(ctx context.Context, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = r.dir
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		return "", fmt.Errorf("git %s in %s: %w: %s", args[0], r.dir, err, strings.TrimSpace(stderr.String()))
	}
	// In short status, the leading space distinguishes unstaged changes.
	return strings.TrimRight(string(out), "\r\n"), nil
}

func (r *Repo) StatusShort(ctx context.Context) (string, error) {
	return r.git(ctx, "status", "--short")
}

func (r *Repo) DiffStat(ctx context.Context) (string, error) {
	return r.git(ctx, "diff", "--stat")
}

func (r *Repo) HasChanges(ctx context.Context) (bool, error) {
	status, err := r.StatusShort(ctx)
	return status != "", err
}

func (r *Repo) HasRemote(ctx context.Context, name string) (bool, error) {
	remotes, err := r.git(ctx, "remote")
	if err != nil {
		return false, err
	}
	for _, remote := range strings.Fields(remotes) {
		if remote == name {
			return true, nil
		}
	}
	return false, nil
}

func (r *Repo) CurrentBranch(ctx context.Context) (string, error) {
	return r.git(ctx, "branch", "--show-current")
}

func (r *Repo) PullRebase(ctx context.Context) (string, error) {
	return r.git(ctx, "pull", "--rebase", "--autostash")
}

// CommitAndPush reports whether a commit was created, even if a later push fails.
func (r *Repo) CommitAndPush(ctx context.Context, message string, push bool) (bool, error) {
	if _, err := r.git(ctx, "add", "-A"); err != nil {
		return false, err
	}
	// With --quiet, status 1 means a difference, not a Git failure.
	_, err := r.git(ctx, "diff", "--cached", "--quiet")
	if err == nil {
		return false, nil
	}
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 1 {
		return false, err
	}
	if _, err := r.git(ctx, "commit", "-m", message); err != nil {
		return false, err
	}
	if !push {
		return true, nil
	}
	ok, err := r.HasRemote(ctx, "origin")
	if err != nil || !ok {
		return true, err
	}
	branch, err := r.CurrentBranch(ctx)
	if err != nil {
		return true, err
	}
	if branch == "" {
		return true, errors.New("cannot push from detached HEAD")
	}
	_, err = r.git(ctx, "push", "origin", branch)
	return true, err
}
