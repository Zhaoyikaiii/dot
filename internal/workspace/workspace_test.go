package workspace

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Zhaoyikaiii/dot/internal/config"
)

type testResolver struct {
	goos, home string
}

func (r testResolver) OS() string { return r.goos }

func (r testResolver) Expand(raw string) (string, error) {
	if raw == "$UNKNOWN" {
		return "", errors.New("unknown variable")
	}
	return strings.ReplaceAll(raw, "$HOME", r.home), nil
}

type fakeRunner struct {
	gh    bool
	calls [][]string
	err   error
}

func (r *fakeRunner) LookPath(file string) (string, error) {
	if file == "gh" && r.gh {
		return file, nil
	}
	return "", exec.ErrNotFound
}

func (r *fakeRunner) RunInDir(_ context.Context, dir, name string, args ...string) error {
	r.calls = append(r.calls, append([]string{dir, name}, args...))
	return r.err
}

func TestResolveRoot(t *testing.T) {
	for _, tt := range []struct {
		name, goos string
		roots      map[string]string
		want       string
		wantErr    bool
	}{
		{"exact before unix", "linux", map[string]string{"linux": "$HOME/src", "unix": "other"}, "home/src", false},
		{"darwin uses unix", "darwin", map[string]string{"unix": "$HOME/work", "default": "other"}, "home/work", false},
		{"linux uses default", "linux", map[string]string{"default": "src"}, "src", false},
		{"windows ignores unix", "windows", map[string]string{"unix": "other", "default": "work"}, "work", false},
		{"unconfigured", "windows", map[string]string{"unix": "work"}, "", true},
		{"unknown token", "darwin", map[string]string{"default": "$UNKNOWN"}, "", true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got, err := ResolveRoot(config.WorkspaceManifest{Roots: tt.roots}, testResolver{tt.goos, "home"})
			if got != tt.want || (err != nil) != tt.wantErr {
				t.Fatalf("ResolveRoot = %q, %v, want %q, error %v", got, err, tt.want, tt.wantErr)
			}
		})
	}
}

func TestEnsure(t *testing.T) {
	for _, tt := range []struct {
		name, repo, branch, path string
		gh, existing, dryRun     bool
		action                   string
		command                  []string
	}{
		{name: "GitHub shorthand", repo: "org/pkg", gh: true, action: "cloned", command: []string{"gh", "repo", "clone", "org/pkg", "$dir"}},
		{name: "gh forwards branch", repo: "org/pkg", gh: true, branch: "next", path: "tools/pkg", action: "cloned", command: []string{"gh", "repo", "clone", "org/pkg", "$dir", "--", "--branch", "next"}},
		{name: "shorthand without gh", repo: "org/pkg", action: "cloned", command: []string{"git", "clone", "https://github.com/org/pkg.git", "$dir"}},
		{name: "URL with branch", repo: "https://example.org/dev/pkg.git", gh: true, branch: "dev", action: "cloned", command: []string{"git", "clone", "--branch", "dev", "https://example.org/dev/pkg.git", "$dir"}},
		{name: "SSH URL", repo: "git@github.com:org/pkg.git", gh: true, action: "cloned", command: []string{"git", "clone", "git@github.com:org/pkg.git", "$dir"}},
		{name: "existing checkout", repo: "org/pkg", existing: true, action: "exists"},
		{name: "existing in dry run", repo: "org/pkg", existing: true, dryRun: true, action: "exists"},
		{name: "dry run leaves root absent", repo: "org/pkg", dryRun: true, action: "would-clone"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			home := t.TempDir()
			root := filepath.Join(home, "my workspace")
			path := tt.path
			if path == "" {
				path = "pkg"
			}
			dir := filepath.Join(root, path)
			if tt.existing {
				if err := os.MkdirAll(dir, 0o755); err != nil {
					t.Fatal(err)
				}
				// worktree 的 .git 是文件，也必须识别为已有仓库。
				if err := os.WriteFile(filepath.Join(dir, ".git"), []byte("gitdir: elsewhere"), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			manifest := config.WorkspaceManifest{
				Roots: map[string]string{"unix": filepath.Join("$HOME", "my workspace")},
				Repos: []config.RepoSpec{{Name: "pkg", Repo: tt.repo, Path: tt.path, Branch: tt.branch}},
			}
			runner := &fakeRunner{gh: tt.gh}
			got, results, err := Ensure(t.Context(), manifest, testResolver{"linux", home}, runner, tt.dryRun)
			want := RepoResult{Name: "pkg", Repo: tt.repo, Dir: dir, Action: tt.action}
			if err != nil || got != root || len(results) != 1 || results[0] != want {
				t.Fatalf("Ensure = %q, %+v, %v, want %q, %+v", got, results, err, root, want)
			}
			_, err = os.Stat(root)
			if tt.dryRun && !tt.existing {
				if !os.IsNotExist(err) {
					t.Fatalf("dry run created root: %v", err)
				}
			} else if err != nil {
				t.Fatal(err)
			}
			if tt.command == nil {
				if len(runner.calls) != 0 {
					t.Fatalf("unexpected calls: %v", runner.calls)
				}
				return
			}
			expected := []string{root}
			for _, arg := range tt.command {
				expected = append(expected, strings.ReplaceAll(arg, "$dir", dir))
			}
			if len(runner.calls) != 1 || !slices.Equal(runner.calls[0], expected) {
				t.Fatalf("calls = %q, want %q", runner.calls, expected)
			}
		})
	}
}

func TestEnsureCloneFailure(t *testing.T) {
	for _, tt := range []struct {
		name     string
		optional bool
	}{
		{"required stops", false},
		{"optional continues", true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			root := t.TempDir()
			if err := os.MkdirAll(filepath.Join(root, "next", ".git"), 0o755); err != nil {
				t.Fatal(err)
			}
			manifest := config.WorkspaceManifest{
				Roots: map[string]string{"default": root},
				Repos: []config.RepoSpec{
					{Name: "pkg", Repo: "org/pkg", Optional: tt.optional},
					{Name: "next", Repo: "org/next"},
				},
			}
			runner := &fakeRunner{err: errors.New("clone failed")}
			_, results, err := Ensure(t.Context(), manifest, testResolver{"windows", ""}, runner, false)
			if !tt.optional {
				if !errors.Is(err, runner.err) || len(results) != 0 {
					t.Fatalf("results = %+v, error = %v", results, err)
				}
			} else if err != nil || len(results) != 2 || results[0].Action != "skipped" || results[0].Detail != runner.err.Error() || results[1].Action != "exists" {
				t.Fatalf("results = %+v, error = %v", results, err)
			}
		})
	}
}
