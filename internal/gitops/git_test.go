package gitops

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func gitTestDir(t *testing.T) string {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
	// 隔离用户的签名、钩子和提交身份配置，所有远端均为本地临时仓库。
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	for _, role := range []string{"AUTHOR", "COMMITTER"} {
		t.Setenv("GIT_"+role+"_NAME", "Dots Test")
		t.Setenv("GIT_"+role+"_EMAIL", "dots@example.invalid")
	}
	return t.TempDir()
}

func git(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), "git", args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func writeFile(t *testing.T, dir, name, data string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(data), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestRepoChanges(t *testing.T) {
	for _, tt := range []struct {
		name, initial, data, status string
		wantDiff                    bool
	}{
		{"empty repository", "", "", "", false},
		{"new file", "", "first\n", "?? file.txt", false},
		{"clean index", "first\n", "first\n", "", false},
		{"unstaged edit", "first\n", "second\n", " M file.txt", true},
		{"deleted file", "first\n", "", " D file.txt", true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			dir := gitTestDir(t)
			git(t, dir, "init", "-b", "main")
			r := New(dir)
			ctx := t.Context()
			if branch, err := r.CurrentBranch(ctx); err != nil || branch != "main" {
				t.Fatalf("CurrentBranch = %q, %v", branch, err)
			}
			if ok, err := r.HasRemote(ctx, "origin"); err != nil || ok {
				t.Fatalf("HasRemote = %v, %v", ok, err)
			}
			if tt.initial != "" {
				writeFile(t, dir, "file.txt", tt.initial)
				git(t, dir, "add", "file.txt")
				git(t, dir, "commit", "-m", "initial")
			}
			if tt.data != "" {
				writeFile(t, dir, "file.txt", tt.data)
			} else if tt.initial != "" {
				if err := os.Remove(filepath.Join(dir, "file.txt")); err != nil {
					t.Fatal(err)
				}
			}
			if status, err := r.StatusShort(ctx); err != nil || status != tt.status {
				t.Fatalf("StatusShort = %q, %v, want %q", status, err, tt.status)
			}
			if diff, err := r.DiffStat(ctx); err != nil || strings.Contains(diff, "file.txt") != tt.wantDiff {
				t.Fatalf("DiffStat = %q, %v", diff, err)
			}
			changed := tt.status != ""
			if got, err := r.HasChanges(ctx); err != nil || got != changed {
				t.Fatalf("HasChanges = %v, %v", got, err)
			}
			// 即使请求推送，没有 origin 时也应成功保存本地提交。
			if got, err := r.CommitAndPush(ctx, tt.name, true); err != nil || got != changed {
				t.Fatalf("CommitAndPush = %v, %v", got, err)
			}
			if changed && git(t, dir, "log", "-1", "--format=%s") != tt.name {
				t.Fatal("unexpected commit message")
			}
			if got, err := r.HasChanges(ctx); err != nil || got {
				t.Fatalf("after commit HasChanges = %v, %v", got, err)
			}
		})
	}
}

func TestPushAndPullRebase(t *testing.T) {
	root := gitTestDir(t)
	remote := filepath.Join(root, "origin.git")
	source := filepath.Join(root, "source")
	clone := filepath.Join(root, "working copy")
	git(t, root, "init", "--bare", "-b", "main", remote)
	git(t, root, "init", "-b", "main", source)
	if runtime.GOOS == "windows" {
		// 直接启动本地 Git 收发进程，避免 Git for Windows 依赖 MSYS 的 sh。
		t.Setenv("GIT_CONFIG_COUNT", "1")
		t.Setenv("GIT_CONFIG_KEY_0", "protocol.ext.allow")
		t.Setenv("GIT_CONFIG_VALUE_0", "always")
		remote = "ext::git %s " + strings.NewReplacer("%", "%%", " ", "% ").Replace(filepath.ToSlash(remote))
	}
	git(t, source, "remote", "add", "origin", remote)
	ctx := t.Context()
	upstream := New(source)
	if ok, err := upstream.HasRemote(ctx, "origin"); err != nil || !ok {
		t.Fatalf("HasRemote = %v, %v", ok, err)
	}
	writeFile(t, source, "tracked", "base\n")
	if ok, err := upstream.CommitAndPush(ctx, "base", true); err != nil || !ok {
		t.Fatalf("initial push = %v, %v", ok, err)
	}
	git(t, root, "clone", remote, clone)
	local := New(clone)
	// 制造分叉和未暂存修改，同时检验 rebase 与 autostash。
	writeFile(t, clone, "local", "local\n")
	if ok, err := local.CommitAndPush(ctx, "local", false); err != nil || !ok {
		t.Fatalf("local commit = %v, %v", ok, err)
	}
	writeFile(t, clone, "tracked", "in progress\n")
	writeFile(t, source, "remote", "remote\n")
	if ok, err := upstream.CommitAndPush(ctx, "remote", true); err != nil || !ok {
		t.Fatalf("second push = %v, %v", ok, err)
	}
	if _, err := local.PullRebase(ctx); err != nil {
		t.Fatal(err)
	}
	if got := git(t, clone, "log", "-3", "--format=%s"); got != "local\nremote\nbase" {
		t.Fatalf("rebased history = %q", got)
	}
	if got, err := os.ReadFile(filepath.Join(clone, "tracked")); err != nil || string(got) != "in progress\n" {
		t.Fatalf("restored file = %q, %v", got, err)
	}
}

func TestNonRepositoryErrors(t *testing.T) {
	r := New(gitTestDir(t))
	ctx := t.Context()
	if _, err := r.HasChanges(ctx); err == nil {
		t.Fatal("expected status error")
	}
	if _, err := r.HasRemote(ctx, "origin"); err == nil {
		t.Fatal("expected remote error")
	}
	if ok, err := r.CommitAndPush(ctx, "no repository", false); err == nil || ok {
		t.Fatalf("CommitAndPush = %v, %v", ok, err)
	}
}
