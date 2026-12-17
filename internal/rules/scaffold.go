package rules

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
)

const starter = `version: 1
base_template: "AGENTS.base.md"
rules_dir: "rules"
skills_dir: "skills"

profiles:
  global:
    rules: []

global_targets:
  - name: agents-shared
    skills_dir: { default: "${HOME}/.agents/skills" }
    rules_dir: { default: "${HOME}/.agents/rules" }
  - name: codex
    profile: global
    only_if_dir: { default: "${HOME}/.codex" }
    agents_file: { default: "${HOME}/.codex/AGENTS.md" }
    skills_dir: { default: "${HOME}/.codex/skills" }
  - name: claude
    profile: global
    only_if_dir: { default: "${HOME}/.claude" }
    agents_file: { default: "${HOME}/.claude/CLAUDE.md" }
  - name: agy
    profile: global
    only_if_dir: { default: "${HOME}/.gemini/config" }
    agents_file: { default: "${HOME}/.gemini/config/AGENTS.md" }
    rules_dir: { default: "${HOME}/.gemini/config/rules" }
  - name: zed
    profile: global
    only_if_dir:
      windows: "${APPDATA}/Zed"
      unix: "${XDG_CONFIG_HOME}/zed"
    agents_file:
      windows: "${APPDATA}/Zed/AGENTS.md"
      unix: "${XDG_CONFIG_HOME}/zed/AGENTS.md"
`

// Init creates missing starter files and returns their checkout-relative paths.
func Init(rulesDir string) ([]string, error) {
	for _, dir := range []string{"rules", "skills"} {
		if err := os.MkdirAll(filepath.Join(rulesDir, dir), 0o755); err != nil {
			return nil, err
		}
	}
	var created []string
	for _, entry := range []struct{ name, content string }{
		{"rules.yaml", starter},
		{"AGENTS.base.md", "# Global instructions\n\nFollow the project's instructions and verify your changes.\n"},
		{".gitignore", "*.dot-bak\n.dot-backups/\n.dot-tmp-*\n.DS_Store\n"},
		{"README.md", "# dots.rules\n\nEdit `AGENTS.base.md` for shared instructions. List files from `rules/` in the profiles in `rules.yaml`.\n" +
			"Add each skill under `skills/<name>/SKILL.md`. Preview changes with `dots rules sync --dry-run`.\n"},
	} {
		path := filepath.Join(rulesDir, entry.name)
		f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
		if errors.Is(err, fs.ErrExist) {
			continue
		}
		if err != nil {
			return created, err
		}
		if err := writeAndClose(f, []byte(entry.content)); err != nil {
			return created, errors.Join(err, os.Remove(path))
		}
		created = append(created, entry.name)
	}
	return created, nil
}
