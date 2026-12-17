package syncer

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Zhaoyikaiii/dot/internal/config"
	"github.com/Zhaoyikaiii/dot/internal/jsonmerge"
)

func put(t *testing.T, path, data string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
}

func read(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func absent(t *testing.T, path string) {
	t.Helper()
	if _, err := os.Stat(path); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("%s should not exist: %v", path, err)
	}
}

func engine(repo, home string, rules ...config.FileRule) *Engine {
	r := config.NewResolver("windows", repo, home, func(k string) string {
		if k == "USERPROFILE" {
			return home
		}
		return ""
	})
	return New(repo, r, config.DotfilesManifest{Modules: []config.DotModule{
		{Name: "demo", Files: rules},
	}})
}

func fileRule(id string) config.FileRule {
	return config.FileRule{ID: id, Source: "configs/" + id, Targets: map[string]string{"default": "${HOME}/" + id}}
}

func checkState(t *testing.T, e *Engine, want State) {
	t.Helper()
	status, err := e.Status(Options{})
	if err != nil || len(status) != 1 || status[0].State != want {
		t.Fatalf("status: %+v, %v, want %s", status, err, want)
	}
}

func TestSyncModes(t *testing.T) {
	for _, tc := range []struct {
		name, mode, rel, base, local, want, saved string
	}{
		{"default file", "", "", "first\nnew\nlast\n", "first\nold\nlast\n", "first\nnew\nlast\n", "edited\n"},
		{"nested directory", "dir", "sub/nested.txt", "new\n", "old\n", "new\n", "edited\n"},
		{"Zed settings", "json-merge", "",
			`{"theme":"new","terminal":{"font_size":14},"edit_predictions":{"enabled":true}}`,
			`{ // local
				"theme":"old","ssh_connections":[{"host":"machine"}],
				"edit_predictions":{"open_ai_compatible_api":{"api_key":"` + strings.Repeat("x", 12) + `"}},
				"terminal":{"env":{"USER":"machine"}}
			}`,
			`{"theme":"new","terminal":{"shell":"system","font_size":14,"env":{"USER":"machine"}},
			"ssh_connections":[{"host":"machine"}],
			"edit_predictions":{"enabled":true,"open_ai_compatible_api":{"api_key":"` + strings.Repeat("x", 12) + `"}}}`,
			`{"theme":"edited","terminal":{"shell":"system","font_size":14},"edit_predictions":{"enabled":true}}`,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			repo, home := t.TempDir(), t.TempDir()
			rule := fileRule("settings")
			rule.Mode, rule.NormalizeLF = tc.mode, true
			if tc.mode == "json-merge" {
				rule.PreserveKeys = []string{"ssh_connections", "edit_predictions.open_ai_compatible_api", "terminal.env"}
				rule.Overlays = map[string]string{"windows": "configs/settings.windows.json"}
				put(t, filepath.Join(repo, rule.Overlays["windows"]), `{"terminal":{"shell":"system",}}`)
			}
			src, dst := filepath.Join(repo, rule.Source, tc.rel), filepath.Join(home, rule.ID, tc.rel)
			put(t, src, tc.base)
			put(t, dst, tc.local)
			e := engine(repo, home, rule)
			checkState(t, e, StateModified)
			diff, err := e.Diff(Options{})
			if err != nil {
				t.Fatal(err)
			}
			for _, want := range []string{"--- " + dst, "+++ " + src, "@@", "new", "old"} {
				if !strings.Contains(diff, want) {
					t.Errorf("diff missing %q: %s", want, diff)
				}
			}
			if strings.Contains(diff, "machine") || strings.Contains(diff, strings.Repeat("x", 12)) {
				t.Fatalf("preserved values in diff: %s", diff)
			}

			results, err := e.Pull(Options{DryRun: true})
			if err != nil || len(results) != 1 || !results[0].Changed || results[0].BackupPath != "" || read(t, dst) != tc.local {
				t.Fatalf("dry pull: %+v, %v", results, err)
			}
			backupRoot := home
			if tc.mode == "dir" {
				backupRoot = filepath.Join(home, rule.ID)
			}
			absent(t, filepath.Join(backupRoot, backupDir))
			results, err = e.Pull(Options{})
			if err != nil || len(results) != 1 || !results[0].Changed || results[0].Direction != "pull" {
				t.Fatalf("pull: %+v, %v", results, err)
			}
			backup := filepath.Join(results[0].BackupPath, tc.rel)
			if read(t, backup) != tc.local {
				t.Fatal("backup differs from original")
			}
			got := read(t, dst)
			if tc.mode == "json-merge" {
				if !jsonmerge.Equal([]byte(got), []byte(tc.want)) {
					t.Fatalf("merged: %s", got)
				}
			} else if got != tc.want {
				t.Fatalf("local: %q", got)
			}
			checkState(t, e, StateSynced)
			if diff, err := e.Diff(Options{}); err != nil || diff != "" {
				t.Fatalf("synced diff: %q, %v", diff, err)
			}
			results, err = e.Pull(Options{})
			if err != nil || len(results) != 1 || !results[0].Skipped || results[0].Changed || results[0].BackupPath != "" {
				t.Fatalf("repeat pull: %+v, %v", results, err)
			}

			// 模拟本地编辑，保留字段中的假密钥必须在扫描前剥离。
			edited := "edited\r\n"
			if tc.mode == "json-merge" {
				edited = strings.Replace(got, "new", "edited", 1)
			}
			put(t, dst, edited)
			results, err = e.Save(Options{DryRun: true})
			if err != nil || len(results) != 1 || !results[0].Changed || read(t, src) != tc.base {
				t.Fatalf("dry save: %+v, %v", results, err)
			}
			results, err = e.Save(Options{})
			if err != nil || len(results) != 1 || !results[0].Changed || results[0].Direction != "save" || results[0].BackupPath != "" {
				t.Fatalf("save: %+v, %v", results, err)
			}
			got = read(t, src)
			if tc.mode == "json-merge" {
				if !jsonmerge.Equal([]byte(got), []byte(tc.saved)) {
					t.Fatalf("stripped: %s", got)
				}
			} else if got != tc.saved {
				t.Fatalf("repo: %q", got)
			}
			if tc.mode == "dir" {
				absent(t, filepath.Join(repo, rule.Source, backupDir))
			} else {
				absent(t, filepath.Join(filepath.Dir(src), backupDir))
			}
			results, err = e.Save(Options{})
			if err != nil || len(results) != 1 || !results[0].Skipped || results[0].Changed {
				t.Fatalf("repeat save: %+v, %v", results, err)
			}
		})
	}
}

func TestBackupRetention(t *testing.T) {
	for _, tc := range []struct {
		name       string
		keep, want int
	}{
		{"default", 0, 5}, {"custom", 2, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			repo, home := t.TempDir(), t.TempDir()
			a, b := fileRule("a"), fileRule("b")
			e := engine(repo, home, a, b)
			// 同目录两个文件共享一次快照，保留最近几次原文。
			for _, rule := range []config.FileRule{a, b} {
				put(t, filepath.Join(repo, rule.Source), "desired")
			}
			put(t, filepath.Join(home, backupDir, "unrelated", "keep"), "untouched")
			for i := 0; i < 8; i++ {
				put(t, filepath.Join(home, "a"), fmt.Sprint(i))
				put(t, filepath.Join(home, "b"), fmt.Sprint(i))
				got, err := e.Pull(Options{KeepBackups: tc.keep})
				if err != nil || len(got) != 2 || filepath.Dir(got[0].BackupPath) != filepath.Dir(got[1].BackupPath) {
					t.Fatalf("pull %d: %+v, %v", i, got, err)
				}
			}
			for _, file := range []string{"a", "b"} {
				paths, err := filepath.Glob(filepath.Join(home, backupDir, "*", file))
				if err != nil || len(paths) != tc.want {
					t.Fatalf("backups: %v, %v", paths, err)
				}
				for i, path := range paths {
					if got := read(t, path); got != fmt.Sprint(8-tc.want+i) {
						t.Errorf("%s: %s", path, got)
					}
				}
			}
			if read(t, filepath.Join(home, backupDir, "unrelated", "keep")) != "untouched" {
				t.Fatal("unrelated data changed")
			}
		})
	}
}

func TestSavePreflight(t *testing.T) {
	for _, dry := range []bool{true, false} {
		t.Run(fmt.Sprintf("dry=%t", dry), func(t *testing.T) {
			repo, home := t.TempDir(), t.TempDir()
			safe, tree, settings := fileRule("safe"), fileRule("tree"), fileRule("settings")
			tree.Mode, settings.Mode = "dir", "json-merge"
			put(t, filepath.Join(repo, safe.Source), "before")
			put(t, filepath.Join(home, safe.ID), "after")
			payload := strings.Repeat("q", 25)
			put(t, filepath.Join(home, "tree", "nested", "leak.txt"), "one\nghp_"+payload+"\n")
			put(t, filepath.Join(home, "settings"), `{"password":"`+payload+`"}`)
			e := engine(repo, home, safe, tree, settings)
			_, err := e.Save(Options{DryRun: dry})
			if err == nil || strings.Contains(err.Error(), payload) {
				t.Fatal("expected redacted failure")
			}
			for _, part := range []string{"leak.txt:2", "settings:2", "github-token", "sensitive-assignment", "[REDACTED]"} {
				if !strings.Contains(err.Error(), part) {
					t.Fatalf("missing %q: %v", part, err)
				}
			}
			// 即使第一项没有密钥，也不能在其他文件检查失败时提前写入。
			if read(t, filepath.Join(repo, safe.Source)) != "before" {
				t.Fatal("partial save")
			}
			absent(t, filepath.Join(repo, tree.Source))
			absent(t, filepath.Join(repo, settings.Source))
		})
	}
}

func TestSelectionAndMissing(t *testing.T) {
	repo, home := t.TempDir(), t.TempDir()
	for _, tc := range []struct {
		name, raw string
		optional  bool
	}{
		{"optional glob", "${HOME}/missing*/settings", true},
		{"optional file", "${HOME}/missing", true},
		{"no OS target", "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rule := fileRule("x")
			rule.Optional = tc.optional
			rule.Targets = map[string]string{}
			if tc.raw != "" {
				rule.Targets["windows"] = tc.raw
			}
			put(t, filepath.Join(repo, rule.Source), "content")
			e := engine(repo, home, rule)
			checkState(t, e, StateSkipped)
			for _, run := range []func(Options) ([]ActionResult, error){e.Pull, e.Save} {
				if r, err := run(Options{}); err != nil || len(r) != 1 || !r[0].Skipped || r[0].Changed {
					t.Fatalf("expected skip: %+v, %v", r, err)
				}
			}
			absent(t, filepath.Join(home, "missing"))
		})
	}
	rule := fileRule("normal")
	e := engine(repo, home, rule)
	e.manifest.Modules = append(e.manifest.Modules, config.DotModule{Name: "other", OS: []string{"unix"}, Files: []config.FileRule{fileRule("other")}})
	if got, err := e.Status(Options{Modules: []string{"other"}}); err != nil || len(got) != 0 {
		t.Fatalf("filter: %+v, %v", got, err)
	}
	if got, err := e.Status(Options{Modules: []string{"unknown"}}); err != nil || len(got) != 0 {
		t.Fatalf("filter: %+v, %v", got, err)
	}
	checkState(t, e, StateMissingRepo)
	if _, err := e.Pull(Options{}); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("pull missing: %v", err)
	}
	put(t, filepath.Join(home, rule.ID), "content")
	if _, err := e.Save(Options{}); err != nil {
		t.Fatal(err)
	}
	checkState(t, e, StateSynced)
	if err := os.Remove(filepath.Join(home, rule.ID)); err != nil {
		t.Fatal(err)
	}
	checkState(t, e, StateMissingLocal)
	if _, err := e.Save(Options{}); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("save missing: %v", err)
	}
	if _, err := e.Pull(Options{DryRun: true}); err != nil {
		t.Fatal(err)
	}
	absent(t, filepath.Join(home, rule.ID))
	if r, err := e.Pull(Options{}); err != nil || len(r) != 1 || !r[0].Changed || r[0].BackupPath != "" {
		t.Fatalf("create: %+v, %v", r, err)
	}
	checkState(t, e, StateSynced)
}

func TestDirectoryFiles(t *testing.T) {
	repo, home := t.TempDir(), t.TempDir()
	rule := fileRule("tree")
	rule.Mode = "dir"
	e := engine(repo, home, rule)
	repoTree, localTree := filepath.Join(repo, rule.Source), filepath.Join(home, "tree")
	put(t, filepath.Join(repoTree, "a"), "")
	put(t, filepath.Join(repoTree, "sub", "b"), "desired")
	checkState(t, e, StateMissingLocal)
	if _, err := e.Pull(Options{DryRun: true}); err != nil {
		t.Fatal(err)
	}
	absent(t, localTree)
	if _, err := e.Pull(Options{}); err != nil {
		t.Fatal(err)
	}
	if read(t, filepath.Join(localTree, "a")) != "" || read(t, filepath.Join(localTree, "sub", "b")) != "desired" {
		t.Fatal("directory pull")
	}
	put(t, filepath.Join(localTree, "new"), "new")
	put(t, filepath.Join(localTree, ".git", "config"), "ignored")
	put(t, filepath.Join(localTree, "sub", backupDir, "old"), "ignored")
	if _, err := e.Save(Options{}); err != nil {
		t.Fatal(err)
	}
	if read(t, filepath.Join(repoTree, "new")) != "new" {
		t.Fatal("new file missing")
	}
	absent(t, filepath.Join(repoTree, ".git"))
	absent(t, filepath.Join(repoTree, "sub", backupDir))
}

func TestInvalidRule(t *testing.T) {
	for _, tc := range []struct {
		name  string
		setup func(*config.FileRule)
	}{
		{"outside checkout", func(r *config.FileRule) { r.Source = "../oops" }},
		{"unknown mode", func(r *config.FileRule) { r.Mode = "unknown" }},
		{"bad optional pattern", func(r *config.FileRule) { r.Targets["windows"] = "${HOME}/*["; r.Optional = true }},
		{"missing overlay", func(r *config.FileRule) { r.Mode = "json-merge"; r.Overlays = map[string]string{"windows": "missing"} }},
		{"missing required glob", func(r *config.FileRule) { r.Targets["windows"] = "${HOME}/missing*" }},
		{"wrong file type", func(r *config.FileRule) { r.Mode = "dir" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			repo, home := t.TempDir(), t.TempDir()
			rule := fileRule("settings")
			put(t, filepath.Join(repo, rule.Source), "{}")
			tc.setup(&rule)
			if _, err := engine(repo, home, rule).Pull(Options{}); err == nil {
				t.Fatal("expected error")
			}
			absent(t, filepath.Join(home, "settings"))
		})
	}
}

func TestDiffHidesPreservedScalar(t *testing.T) {
	repo, home := t.TempDir(), t.TempDir()
	rule := fileRule("settings")
	rule.Mode = "json-merge"
	rule.PreserveKeys = []string{"machine"}
	// 新增字段导致前一行尾部多出逗号，差异中仍不应出现本机值。
	put(t, filepath.Join(repo, rule.Source), `{"theme":"dark"}`)
	put(t, filepath.Join(home, rule.ID), `{"machine":"local-only"}`)
	diff, err := engine(repo, home, rule).Diff(Options{})
	if err != nil || strings.Contains(diff, "local-only") || !strings.Contains(diff, "dark") {
		t.Fatalf("diff: %q, %v", diff, err)
	}
}

func TestUnifiedDiff(t *testing.T) {
	for _, tc := range []struct{ name, old, next, want string }{
		{"one line", "a\nb\nc\n", "a\nB\nc\n", "@@ -2,1 +2,1 @@\n-b\n+B\n"},
		{"insert and delete", "a\nb\n", "x\na\n", "@@ -0,0 +1,1 @@\n+x\n@@ -2,1 +2,0 @@\n-b\n"},
		{"no final newline", "x", "x\n", "@@ -1,1 +1,1 @@\n-x\n\\ No newline at end of file\n+x\n"},
		{"binary", "\x00", "data", "Binary files differ\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var out strings.Builder
			writeDiff(&out, change{src: "repo", dst: "local", before: []byte(tc.old), after: []byte(tc.next)})
			if got := out.String(); got != "--- local\n+++ repo\n"+tc.want {
				t.Fatalf("diff: %q", got)
			}
		})
	}
}
