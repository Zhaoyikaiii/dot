package rules

import (
	"os"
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
	return filepath.FromSlash(strings.ReplaceAll(raw, "$HOME", r.home)), nil
}

func put(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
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
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("expected %s to be absent, stat error = %v", path, err)
	}
}

func fixture(t *testing.T) (string, config.RulesManifest) {
	t.Helper()
	repo := t.TempDir()
	put(t, filepath.Join(repo, "rules", "base.md"), "# Welcome\r\nBase instructions\r\n")
	for _, name := range []string{"general.md", "go.md", "tests.md"} {
		put(t, filepath.Join(repo, "rules", name), "contents of "+name)
	}
	return repo, config.RulesManifest{
		BaseTemplate: "rules/base.md", RulesDir: "rules", SkillsDir: "skills",
		Profiles: map[string]config.RuleProfile{
			"global": {Description: "All tasks", Rules: []string{"general.md", "go.md"}},
			"test":   {Rules: []string{"tests.md", "go.md"}},
		},
	}
}

func TestInit(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "dots.rules")
	created, err := Init(dir)
	if err != nil || !slices.Equal(created, []string{"rules.yaml", "AGENTS.base.md", ".gitignore", "README.md"}) {
		t.Fatalf("created %v, %v", created, err)
	}
	for _, name := range []string{"rules", "skills"} {
		if info, err := os.Stat(filepath.Join(dir, name)); err != nil || !info.IsDir() {
			t.Fatalf("expected directory %s: %v", name, err)
		}
	}
	m, err := config.LoadRules(dir)
	if err != nil || m.BaseTemplate != "AGENTS.base.md" || m.RulesDir != "rules" || m.SkillsDir != "skills" {
		t.Fatalf("manifest: %+v, %v", m, err)
	}
	if _, err := RenderGlobalAgents(dir, m, "global"); err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, target := range m.GlobalTargets {
		names = append(names, target.Name)
	}
	if !slices.Equal(names, []string{"agents-shared", "codex", "claude", "agy", "zed"}) {
		t.Fatalf("starter targets: %v", names)
	}
	for _, file := range created {
		put(t, filepath.Join(dir, file), "keep me")
	}
	if again, err := Init(dir); err != nil || len(again) != 0 {
		t.Fatalf("second init: %v, %v", again, err)
	}
	for _, file := range created {
		if got := read(t, filepath.Join(dir, file)); got != "keep me" {
			t.Errorf("overwrote %s", file)
		}
	}
}

func TestResolveTarget(t *testing.T) {
	for _, tt := range []struct {
		goos    string
		targets map[string]string
		want    string
	}{
		{"windows", map[string]string{"windows": "win", "default": "fallback"}, "win"},
		{"linux", map[string]string{"linux": "linux", "unix": "unix", "default": "fallback"}, "linux"},
		{"darwin", map[string]string{"unix": "unix", "default": "fallback"}, "unix"},
		{"linux", map[string]string{"default": "fallback"}, "fallback"},
		{"windows", map[string]string{"unix": "unix"}, ""},
	} {
		t.Run(tt.goos+"/"+tt.want, func(t *testing.T) {
			if got, ok := resolveTarget(tt.targets, tt.goos); got != tt.want || ok != (tt.want != "") {
				t.Fatalf("resolveTarget = %q, %v", got, ok)
			}
		})
	}
}

func TestRenderGlobalAgents(t *testing.T) {
	for _, tt := range []struct {
		name, base, profile string
		wantErr             bool
	}{
		{"template normalized", "rules/base.md", "global", false},
		{"profile without template", "", "test", false},
		{"missing template", "absent.md", "test", true},
		{"unknown profile", "", "absent", true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			repo, manifest := fixture(t)
			manifest.BaseTemplate = tt.base
			data, err := RenderGlobalAgents(repo, manifest, tt.profile)
			if (err != nil) != tt.wantErr {
				t.Fatalf("RenderGlobalAgents error = %v", err)
			}
			if tt.wantErr {
				return
			}
			got := string(data)
			if strings.Contains(got, "\r") || strings.HasPrefix(got, "# Welcome\nBase instructions\n\n") != (tt.base != "") {
				t.Fatalf("unexpected template: %q", got)
			}
			profile := manifest.Profiles[tt.profile]
			if !strings.Contains(got, profile.Description) {
				t.Fatalf("missing profile description: %q", got)
			}
			assertIndex(t, got, "rules", profile.Rules)
		})
	}
}

func assertIndex(t *testing.T, content, dir string, files []string) {
	t.Helper()
	last := -1
	for _, file := range files {
		link := "(" + dir + "/" + file + ")"
		pos := strings.Index(content, link)
		if pos <= last || strings.Count(content, link) != 1 {
			t.Fatalf("expected %s exactly once in profile order: %q", link, content)
		}
		last = pos
	}
}

func TestSyncGlobal(t *testing.T) {
	for _, tt := range []struct {
		name                         string
		missing, dryRun, initialFile bool
	}{
		{name: "tool not installed", missing: true},
		{name: "preview new files", dryRun: true},
		{name: "preview overwrite", dryRun: true, initialFile: true},
		{name: "new install"},
		{name: "backup only before first overwrite", initialFile: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			repo, manifest := fixture(t)
			// 技能目录下的脚本和二进制资源需递归复制，根目录说明文件不分发。
			skills := map[string]string{"one/SKILL.md": "first", "one/bin/tool": "a\x00b", "two/SKILL.md": "second"}
			for file, content := range skills {
				put(t, filepath.Join(repo, "skills", file), content)
			}
			put(t, filepath.Join(repo, "skills", "README.md"), "repo only")
			home := t.TempDir()
			resolver := testResolver{"linux", home}
			dest := filepath.Join(home, "tool")
			agents := filepath.Join(dest, "AGENTS.md")
			backup := agents + ".dot-bak"
			if !tt.missing {
				if err := os.Mkdir(dest, 0o755); err != nil {
					t.Fatal(err)
				}
			}
			if tt.initialFile {
				put(t, agents, "original\r\n")
			}
			manifest.GlobalTargets = []config.AgentTarget{
				{Name: "tool", OS: []string{"linux"}, OnlyIfDir: map[string]string{"unix": "$HOME/tool"},
					AgentsFile: map[string]string{"default": "$HOME/tool/AGENTS.md"},
					RulesDir:   map[string]string{"linux": "$HOME/tool/rules"},
					SkillsDir:  map[string]string{"unix": "$HOME/tool/skills"}},
				// 两个不匹配的目标故意引用无效配置，以验证先过滤再读取。
				{Name: "ignored", Profile: "missing", AgentsFile: map[string]string{"default": "$HOME/ignored"}},
				{Name: "windows", OS: []string{"windows"}, Profile: "missing", AgentsFile: map[string]string{"default": "$HOME/windows"}},
			}
			opts := SyncOptions{Targets: []string{"tool", "windows"}, DryRun: tt.dryRun}
			actions, err := SyncGlobal(repo, manifest, resolver, opts)
			if err != nil {
				t.Fatal(err)
			}
			if tt.missing {
				if len(actions) != 1 || !actions[0].Skipped || actions[0].Detail != "tool not installed" {
					t.Fatalf("actions = %+v", actions)
				}
				absent(t, dest)
				return
			}
			checkActions(t, actions, 6, true)
			if tt.dryRun {
				absent(t, backup)
				absent(t, filepath.Join(dest, "rules"))
				absent(t, filepath.Join(dest, "skills"))
				if !tt.initialFile {
					absent(t, agents)
				} else if read(t, agents) != "original\r\n" {
					t.Fatal("dry run overwrote instructions")
				}
				return
			}
			if tt.initialFile {
				if read(t, backup) != "original\r\n" {
					t.Fatal("backup differs from original")
				}
			} else {
				absent(t, backup)
			}
			first := read(t, agents)
			assertIndex(t, first, "rules", manifest.Profiles["global"].Rules)
			for _, file := range manifest.Profiles["global"].Rules {
				if read(t, filepath.Join(dest, "rules", file)) != "contents of "+file {
					t.Fatalf("incorrect rule %s", file)
				}
			}
			for file, content := range skills {
				if read(t, filepath.Join(dest, "skills", file)) != content {
					t.Fatalf("incorrect skill %s", file)
				}
			}
			absent(t, filepath.Join(dest, "skills", "README.md"))
			actions, err = SyncGlobal(repo, manifest, resolver, opts)
			if err != nil {
				t.Fatal(err)
			}
			checkActions(t, actions, 6, false)
			if !tt.initialFile {
				absent(t, backup)
			}

			// 再次变更时，备份必须保留首次覆盖前的内容。
			put(t, filepath.Join(repo, manifest.BaseTemplate), "new base")
			if _, err := SyncGlobal(repo, manifest, resolver, opts); err != nil {
				t.Fatal(err)
			}
			want := first
			if tt.initialFile {
				want = "original\r\n"
			}
			if read(t, backup) != want || !strings.HasPrefix(read(t, agents), "new base\n") {
				t.Fatal("unexpected backup or new content")
			}
		})
	}
}

func checkActions(t *testing.T, actions []Action, count int, changed bool) {
	t.Helper()
	if len(actions) != count {
		t.Fatalf("want %d actions, got %+v", count, actions)
	}
	for _, a := range actions {
		if a.Changed != changed || a.Skipped == changed {
			t.Fatalf("want changed=%v, got %+v", changed, a)
		}
	}
}

func TestSyncGlobalProfileWithoutSkills(t *testing.T) {
	repo, manifest := fixture(t)
	home := t.TempDir()
	manifest.GlobalTargets = []config.AgentTarget{{
		Name: "tool", Profile: "test", AgentsFile: map[string]string{"windows": "$HOME/AGENTS.md"},
		SkillsDir: map[string]string{"default": "$HOME/skills"},
	}}
	actions, err := SyncGlobal(repo, manifest, testResolver{"windows", home}, SyncOptions{})
	if err != nil {
		t.Fatal(err)
	}
	checkActions(t, actions, 1, true)
	assertIndex(t, read(t, filepath.Join(home, "AGENTS.md")), "rules", manifest.Profiles["test"].Rules)
	absent(t, filepath.Join(home, "skills"))
}

func TestSyncGlobalBackupFailure(t *testing.T) {
	repo, manifest := fixture(t)
	home := t.TempDir()
	path := filepath.Join(home, "AGENTS.md")
	put(t, path, "original")
	// 同名目录不能充当备份，备份失败时必须保留原文件。
	if err := os.Mkdir(path+".dot-bak", 0o755); err != nil {
		t.Fatal(err)
	}
	manifest.GlobalTargets = []config.AgentTarget{{
		Name: "tool", AgentsFile: map[string]string{"default": "$HOME/AGENTS.md"},
	}}
	_, err := SyncGlobal(repo, manifest, testResolver{"windows", home}, SyncOptions{})
	if err == nil || read(t, path) != "original" {
		t.Fatalf("expected a backup error and unchanged file, got %v", err)
	}
}

func TestApplyProject(t *testing.T) {
	const before = "# Project\r\nKeep this.\r\n\r\n"
	const after = "\r\n\r\nLocal notes.\r\n"
	for _, tt := range []struct {
		name, existing, prefix, suffix string
		dryRun, invalid                bool
	}{
		{name: "create", suffix: "\n"},
		{name: "append after text", existing: "local", prefix: "local\n\n", suffix: "\n"},
		{name: "append after blank line", existing: "local\n\n", prefix: "local\n\n", suffix: "\n"},
		{name: "replace only block", existing: before + startMarker + "\r\noutdated\r\n" + endMarker + after, prefix: before, suffix: after},
		{name: "preview creation", dryRun: true},
		{name: "preview replacement", dryRun: true, existing: startMarker + "\nold\n" + endMarker},
		{name: "reject incomplete block", existing: "local\n" + startMarker, invalid: true},
		{name: "reject reversed markers", existing: endMarker + "\nlocal\n" + startMarker, invalid: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			repo, manifest := fixture(t)
			project := t.TempDir()
			agents := filepath.Join(project, "AGENTS.md")
			if tt.existing != "" {
				put(t, agents, tt.existing)
			}
			// go.md 同时出现在两个配置中，合并时保留首次出现的位置。
			profiles := []string{"test", "global"}
			actions, err := ApplyProject(repo, project, manifest, profiles, tt.dryRun)
			if (err != nil) != tt.invalid {
				t.Fatalf("ApplyProject error = %v", err)
			}
			if !tt.invalid {
				checkActions(t, actions, 4, true)
			}
			if tt.invalid || tt.dryRun {
				absent(t, filepath.Join(project, ".agents"))
				if tt.existing == "" {
					absent(t, agents)
				} else if read(t, agents) != tt.existing {
					t.Fatal("changed existing AGENTS.md")
				}
				return
			}
			got := read(t, agents)
			if !strings.HasPrefix(got, tt.prefix+startMarker) || !strings.HasSuffix(got, endMarker+tt.suffix) ||
				strings.Contains(got, "outdated") || strings.Count(got, startMarker) != 1 || strings.Count(got, endMarker) != 1 {
				t.Fatalf("unexpected managed block: %q", got)
			}
			files := []string{"tests.md", "go.md", "general.md"}
			assertIndex(t, got, ".agents/rules", files)
			for _, file := range files {
				if read(t, filepath.Join(project, ".agents", "rules", file)) != "contents of "+file {
					t.Fatalf("incorrect project rule %s", file)
				}
			}
			actions, err = ApplyProject(repo, project, manifest, profiles, false)
			if err != nil {
				t.Fatal(err)
			}
			checkActions(t, actions, 4, false)
			if read(t, agents) != got {
				t.Fatal("rerun modified AGENTS.md")
			}
		})
	}
}

func TestApplyProjectUnknownProfile(t *testing.T) {
	repo, manifest := fixture(t)
	project := t.TempDir()
	// 后一个配置名非法时，前一个配置的文件也不应写入。
	_, err := ApplyProject(repo, project, manifest, []string{"global", "unknown"}, false)
	if err == nil || !strings.Contains(err.Error(), "unknown") {
		t.Fatalf("expected unknown profile error, got %v", err)
	}
	absent(t, filepath.Join(project, "AGENTS.md"))
	absent(t, filepath.Join(project, ".agents"))
}
