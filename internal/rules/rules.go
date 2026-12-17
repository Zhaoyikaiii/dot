// Package rules distributes agent instructions, rule profiles and skills.
package rules

import (
	"bytes"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/Zhaoyikaiii/dot/internal/config"
)

type Action struct {
	Target, Kind, Path string
	Changed, Skipped   bool
	Detail             string
}

type SyncOptions struct {
	Targets []string
	DryRun  bool
}

func resolveTarget(targets map[string]string, goos string) (string, bool) {
	if path, ok := targets[goos]; ok {
		return path, true
	}
	if goos == "darwin" || goos == "linux" {
		if path, ok := targets["unix"]; ok {
			return path, true
		}
	}
	path, ok := targets["default"]
	return path, ok
}

func ruleFiles(manifest config.RulesManifest, profiles []string) ([]string, error) {
	seen := make(map[string]bool)
	var files []string
	for _, name := range profiles {
		profile, ok := manifest.Profiles[name]
		if !ok {
			return nil, fmt.Errorf("unknown profile %q", name)
		}
		for _, file := range profile.Rules {
			if !filepath.IsLocal(file) {
				return nil, fmt.Errorf("invalid rule path %q in profile %q", file, name)
			}
			file = filepath.ToSlash(filepath.Clean(file))
			if !seen[file] {
				seen[file] = true
				files = append(files, file)
			}
		}
	}
	return files, nil
}

func ruleIndex(dir, description string, files []string) string {
	var b strings.Builder
	b.WriteString("## Agent rules\n\n")
	if description != "" {
		b.WriteString(description + "\n\n")
	}
	if len(files) > 0 {
		b.WriteString("Before starting a task, read these rules in order and apply those relevant to the task.\n\n")
	}
	for _, file := range files {
		fmt.Fprintf(&b, "- [%s](%s/%s)\n", file, dir, file)
	}
	return b.String()
}

func RenderGlobalAgents(repoDir string, manifest config.RulesManifest, profileName string) ([]byte, error) {
	files, err := ruleFiles(manifest, []string{profileName})
	if err != nil {
		return nil, err
	}
	var base string
	if manifest.BaseTemplate != "" {
		data, err := os.ReadFile(filepath.Join(repoDir, manifest.BaseTemplate))
		if err != nil {
			return nil, err
		}
		base = strings.TrimRight(string(data), "\r\n")
		if base != "" {
			base += "\n\n"
		}
	}
	content := base + ruleIndex("rules", manifest.Profiles[profileName].Description, files)
	return []byte(strings.NewReplacer("\r\n", "\n", "\r", "\n").Replace(content)), nil
}

type syncRun struct {
	target  string
	dryRun  bool
	actions []Action
}

func SyncGlobal(repoDir string, manifest config.RulesManifest, resolver config.PathResolver, opts SyncOptions) ([]Action, error) {
	run := syncRun{dryRun: opts.DryRun}
	goos := resolver.OS()
	for _, target := range manifest.GlobalTargets {
		if len(opts.Targets) > 0 && !slices.Contains(opts.Targets, target.Name) {
			continue
		}
		if !config.MatchesOS(target.OS, goos) {
			continue
		}
		run.target = target.Name
		if err := run.syncTarget(repoDir, manifest, resolver, target); err != nil {
			return run.actions, fmt.Errorf("sync %s: %w", target.Name, err)
		}
	}
	return run.actions, nil
}

func (s *syncRun) syncTarget(repoDir string, manifest config.RulesManifest, resolver config.PathResolver, target config.AgentTarget) error {
	expand := func(paths map[string]string) (string, error) {
		raw, ok := resolveTarget(paths, resolver.OS())
		if !ok || raw == "" {
			return "", nil
		}
		return resolver.Expand(raw)
	}
	check, err := expand(target.OnlyIfDir)
	if err != nil {
		return err
	}
	if check != "" {
		info, err := os.Stat(check)
		if err != nil && !os.IsNotExist(err) {
			return err
		}
		if os.IsNotExist(err) || !info.IsDir() {
			s.actions = append(s.actions, Action{Target: s.target, Kind: "target", Path: check, Skipped: true, Detail: "tool not installed"})
			return nil
		}
	}

	profile := target.Profile
	if profile == "" {
		profile = "global"
	}
	agents, err := expand(target.AgentsFile)
	if err != nil {
		return err
	}
	if agents != "" {
		content, err := RenderGlobalAgents(repoDir, manifest, profile)
		if err != nil {
			return err
		}
		if err := s.write("agents", agents, content, 0o644); err != nil {
			return err
		}
	}
	rules, err := expand(target.RulesDir)
	if err != nil {
		return err
	}
	if rules != "" {
		files, err := ruleFiles(manifest, []string{profile})
		if err != nil {
			return err
		}
		if err := s.copyRules(filepath.Join(repoDir, manifest.RulesDir), rules, files); err != nil {
			return err
		}
	}
	if manifest.SkillsDir == "" {
		return nil
	}
	skills, err := expand(target.SkillsDir)
	if err != nil || skills == "" {
		return err
	}
	return s.copySkills(filepath.Join(repoDir, manifest.SkillsDir), skills)
}

func (s *syncRun) copyRules(src, dst string, files []string) error {
	for _, file := range files {
		data, err := os.ReadFile(filepath.Join(src, file))
		if err != nil {
			return err
		}
		if err := s.write("rule", filepath.Join(dst, file), data, 0o644); err != nil {
			return err
		}
	}
	return nil
}

func (s *syncRun) copySkills(src, dst string) error {
	entries, err := os.ReadDir(src)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		err := filepath.WalkDir(filepath.Join(src, entry.Name()), func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if !d.Type().IsRegular() {
				return nil
			}
			rel, err := filepath.Rel(src, path)
			if err != nil {
				return err
			}
			info, err := d.Info()
			if err != nil {
				return err
			}
			data, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			return s.write("skill", filepath.Join(dst, rel), data, info.Mode().Perm())
		})
		if err != nil {
			return err
		}
	}
	return nil
}

const (
	startMarker = "<!-- dot:rules:start -->"
	endMarker   = "<!-- dot:rules:end -->"
)

func ApplyProject(repoDir, projectDir string, manifest config.RulesManifest, profiles []string, dryRun bool) ([]Action, error) {
	files, err := ruleFiles(manifest, profiles)
	if err != nil {
		return nil, err
	}
	path := filepath.Join(projectDir, "AGENTS.md")
	old, err := readExisting(path)
	if err != nil {
		return nil, err
	}
	content, err := projectContent(string(old), ruleIndex(".agents/rules", "", files))
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	run := syncRun{target: "project", dryRun: dryRun}
	if err := run.copyRules(filepath.Join(repoDir, manifest.RulesDir), filepath.Join(projectDir, ".agents", "rules"), files); err != nil {
		return run.actions, err
	}
	err = run.save("agents", path, old, []byte(content), 0o644, false)
	return run.actions, err
}

func projectContent(old, index string) (string, error) {
	eol := "\n"
	if strings.Contains(old, "\r\n") {
		eol = "\r\n"
	}
	block := startMarker + eol + strings.ReplaceAll(index, "\n", eol) + endMarker
	start, end := strings.Index(old, startMarker), strings.Index(old, endMarker)
	if start >= 0 || end >= 0 {
		if start < 0 || end < start || strings.Count(old, startMarker) != 1 || strings.Count(old, endMarker) != 1 {
			return "", fmt.Errorf("invalid dot rules markers")
		}
		return old[:start] + block + old[end+len(endMarker):], nil
	}
	if old != "" && !strings.HasSuffix(old, eol+eol) {
		if !strings.HasSuffix(old, "\n") {
			old += eol
		}
		old += eol
	}
	return old + block + eol, nil
}

func readExisting(path string) ([]byte, error) {
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return nil, nil
	}
	return data, err
}

func (s *syncRun) write(kind, path string, data []byte, perm fs.FileMode) error {
	old, err := readExisting(path)
	if err != nil {
		return err
	}
	return s.save(kind, path, old, data, perm, kind == "agents")
}

func (s *syncRun) save(kind, path string, old, data []byte, perm fs.FileMode, backup bool) error {
	changed := old == nil || !bytes.Equal(old, data)
	action := Action{Target: s.target, Kind: kind, Path: path, Changed: changed}
	if !changed {
		action.Skipped, action.Detail = true, "unchanged"
	} else if !s.dryRun {
		if old != nil && kind == "agents" {
			info, err := os.Stat(path)
			if err != nil {
				return err
			}
			perm = info.Mode().Perm()
		}
		if backup && old != nil {
			if err := backupOnce(path+".dot-bak", old); err != nil {
				return err
			}
		}
		if err := writeAtomic(path, data, perm); err != nil {
			return err
		}
	}
	s.actions = append(s.actions, action)
	return nil
}

func backupOnce(path string, data []byte) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if os.IsExist(err) {
		info, err := os.Lstat(path)
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("backup path %q is not a regular file", path)
		}
		return nil
	}
	if err != nil {
		return err
	}
	if err := writeAndClose(f, data); err != nil {
		_ = os.Remove(path)
		return err
	}
	return nil
}

func writeAtomic(path string, data []byte, perm fs.FileMode) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".dot-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(f.Name()) }()
	if err := writeAndClose(f, data); err != nil {
		return err
	}
	if err := os.Chmod(f.Name(), perm); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}

func writeAndClose(f *os.File, data []byte) error {
	_, err := f.Write(data)
	closeErr := f.Close()
	if err != nil {
		return err
	}
	return closeErr
}
