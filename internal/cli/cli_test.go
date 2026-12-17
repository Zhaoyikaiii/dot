package cli

import (
	"bytes"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

type fixture struct {
	repo, home, ws string
}

func setup(t *testing.T) fixture {
	t.Helper()
	root := t.TempDir()
	f := fixture{filepath.Join(root, "dot"), filepath.Join(root, "home"), filepath.Join(root, "work")}
	t.Setenv("HOME", f.home)
	t.Setenv("USERPROFILE", f.home)
	t.Setenv("DOT_REPO", f.repo)
	t.Setenv("DOT_WORKSPACE", f.ws)
	t.Setenv("DOT_OS", "linux")
	t.Setenv("DOT_DRY_RUN", "")
	t.Setenv("DOT_VERBOSE", "")
	t.Setenv("DOT_VALUES_REPO", "")
	t.Setenv("DOT_VALUES_DIR", "")
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(f.home, ".config"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(f.home, ".local", "share"))
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_COUNT", "0")
	for _, role := range []string{"AUTHOR", "COMMITTER"} {
		t.Setenv("GIT_"+role+"_NAME", "Dots Test")
		t.Setenv("GIT_"+role+"_EMAIL", "dots@example.invalid")
	}

	write(t, f.repo, "manifests/dotfiles.yaml", `version: 1
modules:
  - name: shell
    files:
      - id: aliases
        source: configs/aliases
        targets: {default: "${HOME}/aliases"}
  - name: zed
    files:
      - id: settings
        source: configs/settings.json
        targets: {default: "${HOME}/settings.json"}
        mode: json-merge
        preserve_keys: [machine]
`)
	write(t, f.repo, "manifests/rules.yaml", `version: 1
base_template: rules/base.md
rules_dir: rules
skills_dir: skills
profiles:
  global: {rules: [base.md]}
  go: {rules: [go.md]}
  testing: {rules: [testing.md]}
global_targets:
  - name: agent
    agents_file: {default: "${HOME}/agent/AGENTS.md"}
    rules_dir: {default: "${HOME}/agent/rules"}
    skills_dir: {default: "${HOME}/agent/skills"}
  - name: other
    agents_file: {default: "${HOME}/other/AGENTS.md"}
`)
	write(t, f.repo, "manifests/apps.yaml", `version: 1
apps:
  - name: demo
    group: core
    check_paths: {linux: ["${REPO}/configs/aliases"]}
    install: {linux: {manager: apt, package: demo-package}}
  - name: editor
    group: editors
    install: {linux: {manager: npm, package: editor-package}}
`)
	write(t, f.repo, "manifests/workspace.yaml", `version: 1
roots: {default: "${HOME}/default"}
repos:
  - {name: project, repo: example/project}
  - {name: tools, repo: example/tools}
`)
	write(t, f.repo, "configs/aliases", "shared\n")
	write(t, f.repo, "configs/settings.json", `{"theme":"dark"}`)
	write(t, f.repo, "rules/base.md", "Base instructions\n")
	write(t, f.repo, "rules/go.md", "Write Go\n")
	write(t, f.repo, "rules/testing.md", "Test it\n")
	write(t, f.repo, "skills/demo/SKILL.md", "Demo skill\n")
	return f
}

func write(t *testing.T, dir, name, data string) {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
}

func read(t *testing.T, dir, name string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, name))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func absent(t *testing.T, path string) {
	t.Helper()
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("expected %s to be absent, got %v", path, err)
	}
}

func contains(t *testing.T, got string, want ...string) {
	t.Helper()
	for _, s := range want {
		if !strings.Contains(got, s) {
			t.Errorf("missing %q in:\n%s", s, got)
		}
	}
}

func execute(t *testing.T, args ...string) (string, string, error) {
	t.Helper()
	cmd := NewRootCmd()
	var out, stderr bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(&stderr)
	cmd.SetArgs(args)
	err := cmd.ExecuteContext(t.Context())
	return out.String(), stderr.String(), err
}

func run(t *testing.T, args ...string) string {
	t.Helper()
	out, stderr, err := execute(t, args...)
	if err != nil {
		t.Fatalf("dots %v: %v\n%s%s", args, err, out, stderr)
	}
	return out
}

func git(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), "git", args...)
	cmd.Dir = dir
	data, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, data)
	}
	return strings.TrimSpace(string(data))
}

func (f fixture) initGit(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git unavailable")
	}
	git(t, f.repo, "init", "-b", "main")
	git(t, f.repo, "add", ".")
	git(t, f.repo, "commit", "-m", "initial")
}

func TestVersion(t *testing.T) {
	t.Setenv("DOT_DRY_RUN", "invalid")
	contains(t, run(t, "--version"), "dots version "+Version)
}

type brokenOutput struct{}

func (brokenOutput) Write([]byte) (int, error) { return 0, io.ErrClosedPipe }

func TestOutputFailure(t *testing.T) {
	setup(t)
	cmd := NewRootCmd()
	cmd.SetArgs([]string{"apps", "list"})
	cmd.SetOut(brokenOutput{})
	cmd.SetErr(io.Discard)
	if err := cmd.ExecuteContext(t.Context()); !errors.Is(err, io.ErrClosedPipe) {
		t.Fatalf("expected output error, got %v", err)
	}
}

func TestStatusAndOverrides(t *testing.T) {
	f := setup(t)
	f.initGit(t)
	t.Setenv("DOT_REPO", t.TempDir())
	ws := filepath.Join(f.ws, "override")
	write(t, ws, "tools/.git", "gitdir: elsewhere")
	out, stderr, err := execute(t, "--repo", f.repo, "status", "--os", "darwin", "--workspace", ws, "--module", "shell", "-v")
	if err != nil {
		t.Fatal(err)
	}
	contains(t, out, f.repo, "darwin", "main", "clean", "shell", "missing_local", "agent", "would change", ws, "exists", "missing")
	contains(t, stderr, "DEBUG")
	if strings.Contains(out, "DEBUG") || strings.Contains(out, "zed") {
		t.Fatal(out)
	}
	absent(t, f.home)
}

func TestDiffPullSave(t *testing.T) {
	f := setup(t)
	f.initGit(t)
	write(t, f.home, "aliases", "local\n")
	diff := run(t, "diff", "--module", "shell")
	contains(t, diff, "--- ", "+++ ", "@@ ", "-local", "+shared")
	if strings.Contains(diff, "settings.json") {
		t.Fatal(diff)
	}
	contains(t, run(t, "pull", "--no-git"), "changed", "backup:", ".dot-backups")
	contains(t, read(t, f.home, "aliases"), "shared")
	contains(t, read(t, f.home, "agent/AGENTS.md"), "Base instructions")
	if got := run(t, "diff"); got != "No dotfile differences.\n" {
		t.Fatal(got)
	}

	write(t, f.home, "aliases", "captured\n")
	write(t, f.home, "settings.json", `{"theme":"light","machine":"private"}`)
	contains(t, run(t, "save", "--no-commit"), "shell/aliases", "zed/settings", "configs/aliases")
	contains(t, read(t, f.repo, "configs/aliases"), "captured")
	settings := read(t, f.repo, "configs/settings.json")
	contains(t, settings, "light")
	if strings.Contains(settings, "private") || git(t, f.repo, "log", "-1", "--format=%s") != "initial" {
		t.Fatal("save leaked a preserved value or committed despite --no-commit")
	}
}

func TestSaveBlocksSecrets(t *testing.T) {
	f := setup(t)
	write(t, f.home, "aliases", "password: do-not-echo\n")
	out, stderr, err := execute(t, "save", "--no-commit", "--module", "shell")
	if err == nil || strings.Contains(out+stderr+err.Error(), "do-not-echo") {
		t.Fatalf("unexpected secret handling: %v", err)
	}
	contains(t, stderr, "secret detected", "[REDACTED]")
	contains(t, read(t, f.repo, "configs/aliases"), "shared")
}

func TestPullSelectionAndLocalCommit(t *testing.T) {
	f := setup(t)
	f.initGit(t)
	run(t, "pull", "--skip-rules", "--module", "shell")
	absent(t, filepath.Join(f.home, "agent"))
	absent(t, filepath.Join(f.home, "settings.json"))
	write(t, f.home, "aliases", "local change\n")
	run(t, "pull", "--only-rules", "--no-git")
	contains(t, read(t, f.home, "agent/AGENTS.md"), "Base instructions")
	contains(t, read(t, f.home, "aliases"), "local change")
	run(t, "save", "--module", "shell", "--no-push")
	if got := git(t, f.repo, "log", "-1", "--format=%s"); got != defaultMessage {
		t.Fatalf("unexpected commit message %q", got)
	}
	contains(t, git(t, f.repo, "show", "HEAD:configs/aliases"), "local change")
}

func TestRules(t *testing.T) {
	f := setup(t)
	contains(t, run(t, "rules", "list"), "global", "go.md", "testing.md", "agent", "other")
	contains(t, run(t, "rules", "sync", "--target", "agent"), "changed")
	contains(t, read(t, f.home, "agent/skills/demo/SKILL.md"), "Demo skill")
	contains(t, read(t, f.home, "agent/rules/base.md"), "Base instructions")
	absent(t, filepath.Join(f.home, "other"))
	project := t.TempDir()
	write(t, project, "AGENTS.md", "# Project\n")
	for range 2 {
		run(t, "rules", "apply", "--profile", "go,testing", "--dir", project)
	}
	content := read(t, project, "AGENTS.md")
	contains(t, content, "# Project", ".agents/rules/go.md", ".agents/rules/testing.md")
	if strings.Count(content, "<!-- dot:rules:start -->") != 1 {
		t.Fatal(content)
	}
	contains(t, read(t, project, ".agents/rules/go.md"), "Write Go")
	if _, _, err := execute(t, "rules", "apply", "--dir", project); err == nil {
		t.Fatal("accepted missing profile")
	}
}

func TestAppsAndWorkspace(t *testing.T) {
	f := setup(t)
	out := run(t, "apps", "list", "--group", "core")
	contains(t, out, "NAME", "GROUP", "STATUS", "MANAGER", "PACKAGE", "demo", "installed", "apt", "demo-package")
	if strings.Contains(out, "editor") {
		t.Fatal(out)
	}
	contains(t, run(t, "apps", "install", "--only", "demo", "--force", "--dry-run"), "apt-get install -y demo-package")
	contains(t, run(t, "workspace", "status"), "project", "missing", f.ws)
	contains(t, run(t, "workspace", "init", "--dry-run"), "would-clone")
	absent(t, f.ws)
}

func TestBootstrap(t *testing.T) {
	f := setup(t)
	out := run(t, "bootstrap", "--dry-run")
	contains(t, out, "would-clone", "npm install", "shell/aliases", "agent")
	absent(t, f.ws)
	absent(t, f.home)
	run(t, "bootstrap", "--skip-apps", "--no-git", "--skip-rules")
	if _, err := os.Stat(f.ws); err != nil {
		t.Fatal(err)
	}
	absent(t, filepath.Join(f.ws, "project"))
	absent(t, filepath.Join(f.home, "agent"))
	contains(t, read(t, f.home, "aliases"), "shared")
}

func TestDoctor(t *testing.T) {
	f := setup(t)
	f.initGit(t)
	out := run(t, "doctor")
	contains(t, out, "linux", f.repo, f.ws, "git", "gh", "apt-get", "pacman",
		"dotfiles.yaml", "rules.yaml", "apps.yaml", "workspace.yaml", "Secret scan passed (5 files)")
	write(t, f.repo, "configs/local.txt", "password: ignored-untracked\n")
	write(t, f.repo, "rules/new file.md", "line one\npassword: do-not-echo\n")
	git(t, f.repo, "add", "rules/new file.md")
	write(t, f.repo, "configs/aliases", "password: do-not-echo\n")
	out, stderr, err := execute(t, "doctor")
	if err == nil || strings.Contains(out+stderr+err.Error(), "do-not-echo") || strings.Contains(stderr, "local.txt") {
		t.Fatalf("unexpected scan result: %v", err)
	}
	contains(t, stderr, "rules/new file.md:2", "configs/aliases:1", "secret detected", "[REDACTED]")
}

func TestDoctorWithoutGit(t *testing.T) {
	f := setup(t)
	t.Setenv("DOT_WORKSPACE", "")
	want := filepath.Join(f.home, "default")
	contains(t, run(t, "doctor", "--os", "windows"), "winget", "scoop", "Secret scan passed", want)
	contains(t, run(t, "workspace", "status", "--os", "windows"), want)
	absent(t, want)
	write(t, f.repo, "configs/extra", "password: do-not-echo\n")
	write(t, f.repo, "manifests/apps.yaml", "apps: [")
	_, stderr, err := execute(t, "doctor")
	if err == nil {
		t.Fatal("expected failed checks")
	}
	contains(t, stderr, "apps.yaml", "configs/extra:1", "secret detected")
}

func TestSyncWithOrigin(t *testing.T) {
	f := setup(t)
	f.initGit(t)
	dir := t.TempDir()
	remote := filepath.Join(dir, "origin.git")
	git(t, dir, "init", "--bare", "-b", "main", remote)
	url := remote
	if runtime.GOOS == "windows" {
		// Like the gitops tests, run Git's local transport without an MSYS shell.
		t.Setenv("GIT_CONFIG_COUNT", "1")
		t.Setenv("GIT_CONFIG_KEY_0", "protocol.ext.allow")
		t.Setenv("GIT_CONFIG_VALUE_0", "always")
		url = "ext::git %s " + strings.NewReplacer("%", "%%", " ", "% ").Replace(filepath.ToSlash(remote))
	}
	git(t, f.repo, "remote", "add", "origin", url)
	git(t, f.repo, "push", "-u", "origin", "main")
	run(t, "pull", "--no-git")
	other := filepath.Join(dir, "second")
	git(t, dir, "clone", url, other)
	write(t, other, "rules/base.md", "Changed upstream\n")
	git(t, other, "commit", "-am", "upstream")
	git(t, other, "push", "origin", "main")

	write(t, f.home, "aliases", "local edit\n")
	run(t, "sync", "--dry-run")
	contains(t, read(t, f.repo, "configs/aliases"), "shared")
	contains(t, read(t, f.home, "agent/AGENTS.md"), "Base instructions")
	run(t, "sync", "-m", "local", "--no-push")
	contains(t, read(t, f.home, "agent/AGENTS.md"), "Changed upstream")
	if got := git(t, remote, "log", "-1", "--format=%s"); got != "upstream" {
		t.Fatalf("--no-push changed origin: %q", got)
	}
	// A second sync has no new changes to commit, but must still push.
	run(t, "sync")
	if got := git(t, remote, "log", "-3", "--format=%s"); got != "local\nupstream\ninitial" {
		t.Fatalf("unexpected remote history: %q", got)
	}
	contains(t, git(t, remote, "show", "main:configs/aliases"), "local edit")
}

const valuesFixture = `version: 1
clash:
  subscriptions:
    - name: Demo
      id: main
      url: https://sub.example.invalid/api/hidden-path?key=hidden-query
zed_local: {proxy: hidden-proxy}
files:
  - id: demo
    source: files/demo
    targets: {unix: "${HOME}/private-file"}
`

func TestValuesLocal(t *testing.T) {
	f := setup(t)
	f.initGit(t)
	dir := filepath.Join(f.ws, "dots.values")
	contains(t, run(t, "values", "status"), "not configured")
	contains(t, run(t, "values", "init", "--dry-run"), dir)
	absent(t, f.ws)
	contains(t, run(t, "values", "init"), "values.yaml", "private GitHub")
	write(t, dir, "values.yaml", valuesFixture)
	write(t, dir, "files/demo", "hidden-raw-file")
	run(t, "values", "init")
	if read(t, dir, "values.yaml") != valuesFixture {
		t.Fatal("init replaced values.yaml")
	}
	t.Setenv("DOT_VALUES_REPO", "other/checkout")
	t.Setenv("DOT_VALUES_DIR", t.TempDir())
	args := []string{"--values-dir", dir, "--values-repo", "owner/dots.values"}
	checkMasked := func(out string) {
		t.Helper()
		if strings.Contains(out, "hidden-") {
			t.Fatal("private value in output")
		}
		contains(t, out, "Values", dir, "git@github.com:owner/dots.values.git", "Clash subscriptions")
	}
	out := run(t, append(args, "values", "status")...)
	checkMasked(out)
	contains(t, out, "Branch", "Working tree", "Demo", "https://sub.example.invalid/api/***", "zed_local keys", "proxy", "Private files")
	checkMasked(run(t, append(args, "status")...))
	for _, cmd := range [][]string{
		{"values", "apply"}, {"values", "pull", "--no-git"}, {"pull", "--no-git"},
		{"bootstrap", "--skip-apps", "--skip-workspace"},
	} {
		out := run(t, append(append(args, "--dry-run"), cmd...)...)
		contains(t, out, "would configure", "Demo", "would change")
		absent(t, f.home)
	}
	for _, flags := range [][]string{{"--no-commit"}, {"--dry-run"}} {
		run(t, append(append(args, "values", "save"), flags...)...)
		if got := git(t, dir, "diff", "--cached", "--name-only"); got != "" {
			t.Fatalf("staged private changes: %s", got)
		}
	}
	run(t, append(args, "values", "save", "--no-push", "-m", "initial values")...)
	if got := git(t, dir, "log", "-1", "--format=%s"); got != "initial values" {
		t.Fatalf("commit: %q", got)
	}
	contains(t, run(t, append(args, "values", "apply", "--no-fetch")...), "fetch skipped")
	contains(t, read(t, f.home, ".config/zed/settings.json"), "hidden-proxy")
	contains(t, read(t, f.home, ".local/share/io.github.clash-verge-rev.clash-verge-rev/profiles/R_dots_main.yaml"), "Subscription will refresh")
	contains(t, read(t, f.home, "private-file"), "hidden-raw-file")
	if got := git(t, f.repo, "status", "--short"); got != "" {
		t.Fatal("changed dot checkout", got)
	}
}

func TestValuesMissingAndSkip(t *testing.T) {
	f := setup(t)
	for _, cmd := range []string{"pull", "apply", "save"} {
		if _, _, err := execute(t, "values", cmd); err == nil {
			t.Errorf("accepted values %s without checkout", cmd)
		}
	}
	for _, cmd := range [][]string{
		{"values", "pull", "--dry-run"}, {"pull", "--dry-run"}, {"bootstrap", "--dry-run"},
	} {
		contains(t, run(t, append(cmd, "--values-repo", "owner/repo")...), "Would clone dots.values", "Would apply")
		absent(t, f.ws)
		absent(t, f.home)
	}
	bad := filepath.Join(f.repo, "nested")
	if _, _, err := execute(t, "values", "init", "--dir", bad); err == nil {
		t.Fatal("initialized private repo inside dot")
	}
	absent(t, bad)
	if _, _, err := execute(t, "values", "save", "--values-dir", filepath.Dir(f.repo)); err == nil {
		t.Fatal("saved a non-repository")
	}
	dir := filepath.Join(f.ws, "dots.values")
	write(t, dir, "values.yaml", valuesFixture)
	write(t, dir, "files/demo", "initial")
	run(t, "bootstrap", "--no-git", "--skip-apps", "--skip-values", "--values-repo", "owner/repo")
	run(t, "pull", "--no-git", "--skip-values")
	run(t, "pull", "--no-git", "--only-rules")
	absent(t, filepath.Join(f.home, ".config", "dots"))
	absent(t, filepath.Join(f.home, "private-file"))
	run(t, "values", "pull", "--no-git", "--no-fetch")
	contains(t, read(t, f.home, "private-file"), "initial")
}

// Map a GitHub-style SSH remote to an isolated local Git server for this test.
func valuesRemote(t *testing.T) (remote, seed, localURL string) {
	t.Helper()
	root := t.TempDir()
	remote, seed = filepath.Join(root, "origin.git"), filepath.Join(root, "seed")
	git(t, root, "init", "--bare", "-b", "main", remote)
	localURL = remote
	if runtime.GOOS == "windows" {
		localURL = "ext::git %s " + strings.NewReplacer("%", "%%", " ", "% ").Replace(filepath.ToSlash(remote))
	}
	t.Setenv("GIT_ALLOW_PROTOCOL", "ext:file")
	t.Setenv("GIT_CONFIG_COUNT", "1")
	t.Setenv("GIT_CONFIG_KEY_0", "url."+localURL+".insteadOf")
	t.Setenv("GIT_CONFIG_VALUE_0", "git@github.com:owner/dots.values.git")
	run(t, "values", "init", "--dir", seed)
	git(t, seed, "branch", "-M", "main")
	git(t, seed, "remote", "add", "origin", localURL)
	write(t, seed, "values.yaml", valuesFixture)
	write(t, seed, "files/demo", "remote one")
	run(t, "values", "save", "--values-dir", seed, "-m", "private initial")
	return remote, seed, localURL
}

func TestValuesGitIntegration(t *testing.T) {
	f := setup(t)
	write(t, f.repo, "manifests/dotfiles.yaml", `version: 1
modules:
  - name: zed
    files:
      - id: settings
        source: configs/settings.json
        targets: {default: "${XDG_CONFIG_HOME}/zed/settings.json"}
        mode: json-merge
        preserve_keys: [proxy, ssh_connections]
`)
	f.initGit(t)
	remote, seed, localURL := valuesRemote(t)
	dir := filepath.Join(f.ws, "custom checkout")
	run(t, "bootstrap", "--skip-apps", "--skip-workspace", "--no-fetch", "--values-repo", "owner/dots.values", "--values-dir", dir)
	contains(t, read(t, f.home, ".config/dots/dot.yaml"), "git@github.com:owner/dots.values.git", "custom checkout")
	absent(t, filepath.Join(f.repo, "dot.yaml"))
	contains(t, read(t, f.home, ".config/zed/settings.json"), "dark", "hidden-proxy")
	contains(t, read(t, f.home, "private-file"), "remote one")
	contains(t, run(t, "values", "status"), dir, "clean", "main")
	write(t, seed, "files/demo", "remote two")
	run(t, "values", "save", "--values-dir", seed, "-m", "private second")
	run(t, "pull", "--no-git", "--no-fetch")
	contains(t, read(t, f.home, "private-file"), "remote one")
	run(t, "pull", "--no-fetch")
	contains(t, read(t, f.home, "private-file"), "remote two")
	write(t, dir, "files/demo", "local private edit")
	run(t, "sync", "--no-fetch", "--dry-run")
	run(t, "sync", "--skip-values")
	contains(t, read(t, f.home, "private-file"), "remote two")
	run(t, "sync", "--no-fetch")
	contains(t, read(t, f.home, "private-file"), "local private edit")
	if got := git(t, f.repo, "status", "--short"); got != "" || strings.Contains(git(t, f.repo, "show", "HEAD:configs/settings.json"), "hidden-") {
		t.Fatal("private content reached public checkout")
	}
	if got := git(t, dir, "log", "-1", "--format=%s"); got != "private second" || git(t, dir, "status", "--short") == "" {
		t.Fatal("sync committed private work")
	}
	run(t, "values", "save", "-m", "explicit", "--no-push")
	if got := git(t, remote, "log", "-1", "--format=%s"); got != "private second" {
		t.Fatalf("--no-push changed remote: %s", got)
	}
	run(t, "values", "save")
	if got := git(t, remote, "log", "-1", "--format=%s"); got != "explicit" {
		t.Fatalf("save failed to push: %s", got)
	}
	clone := filepath.Join(t.TempDir(), "checkout")
	run(t, "values", "pull", "--no-fetch", "--values-repo", localURL, "--values-dir", clone)
	contains(t, read(t, clone, "files/demo"), "local private edit")
}

func TestPreventPrivateCapture(t *testing.T) {
	for _, tc := range []struct{ name, data, want string }{
		{"raw overlap", `files: [{id: local, source: files/local, targets: {unix: "${HOME}/aliases"}}]`, "targets overlap"},
		{"custom Zed key", `zed_local: {another: {key: hidden-data}}`, "preserve_keys"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := setup(t)
			write(t, f.repo, "manifests/dotfiles.yaml", strings.ReplaceAll(read(t, f.repo, "manifests/dotfiles.yaml"), "${HOME}/settings.json", "${XDG_CONFIG_HOME}/zed/settings.json"))
			dir := filepath.Join(f.ws, "dots.values")
			write(t, dir, "values.yaml", tc.data)
			write(t, dir, "files/local", "hidden-data")
			run(t, "pull", "--no-git")
			for _, cmd := range [][]string{{"save", "--no-commit"}, {"diff"}, {"sync", "--dry-run"}} {
				out, stderr, err := execute(t, cmd...)
				if err == nil || !strings.Contains(err.Error(), tc.want) || strings.Contains(out+stderr, "hidden-data") {
					t.Fatalf("unsafe %v: %v", cmd, err)
				}
			}
			contains(t, read(t, f.repo, "configs/aliases"), "shared")
			if strings.Contains(read(t, f.repo, "configs/settings.json"), "hidden-data") {
				t.Fatal("captured private Zed settings")
			}
		})
	}
}
