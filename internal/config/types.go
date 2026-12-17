package config

// RuntimeConfig holds resolved CLI runtime settings (loaded via Viper + flags).
type RuntimeConfig struct {
	RepoDir      string
	WorkspaceDir string
	RulesRepo    string
	RulesDir     string
	ValuesRepo   string
	ValuesDir    string
	OS           string
	DryRun       bool
	Verbose      bool
}

// PathResolver expands platform tokens (${HOME}, ${APPDATA}, ${LOCALAPPDATA},
// ${XDG_CONFIG_HOME}, ${XDG_DATA_HOME}, ${DOCUMENTS}, ${WORKSPACE}, ${REPO}) and optional globs.
type PathResolver interface {
	OS() string
	Expand(raw string) (string, error)
}

// ValuesConfig is loaded only from the separate private checkout.
type ValuesConfig struct {
	Version  int              `yaml:"version"`
	Clash    ClashValues      `yaml:"clash,omitempty"`
	ZedLocal map[string]any   `yaml:"zed_local,omitempty"`
	Files    []ValuesFileRule `yaml:"files,omitempty"`
}

type ClashValues struct {
	Subscriptions []ClashSubscription `yaml:"subscriptions,omitempty"`
}

type ClashSubscription struct {
	ID             string `yaml:"id,omitempty"`
	Name           string `yaml:"name"`
	URL            string `yaml:"url"`
	Desc           string `yaml:"desc,omitempty"`
	Active         bool   `yaml:"active,omitempty"`
	UpdateInterval uint64 `yaml:"update_interval,omitempty"` // minutes
	UserAgent      string `yaml:"user_agent,omitempty"`
}

type ValuesFileRule struct {
	ID      string            `yaml:"id"`
	Source  string            `yaml:"source"`
	Targets map[string]string `yaml:"targets"`
	Mode    string            `yaml:"mode,omitempty"`
}

// DotfilesManifest describes all allowlisted application dotfiles managed by dots.
type DotfilesManifest struct {
	Version int         `yaml:"version"`
	Modules []DotModule `yaml:"modules"`
}

// DotModule groups related configuration files for one tool or application.
type DotModule struct {
	Name        string     `yaml:"name"`
	Description string     `yaml:"description,omitempty"`
	OS          []string   `yaml:"os,omitempty"`
	Files       []FileRule `yaml:"files"`
}

// FileRule maps one repository path to OS-specific target locations on disk.
type FileRule struct {
	ID           string            `yaml:"id"`
	Source       string            `yaml:"source"`
	Mode         string            `yaml:"mode,omitempty"` // "file" (default), "dir", "json-merge"
	Targets      map[string]string `yaml:"targets"`        // keyed by "windows", "darwin", "linux", or "default"
	Overlays     map[string]string `yaml:"overlays,omitempty"`
	PreserveKeys []string          `yaml:"preserve_keys,omitempty"`
	Optional     bool              `yaml:"optional,omitempty"`
	NormalizeLF  bool              `yaml:"normalize_lf,omitempty"`
}

// RulesManifest describes AI agent rules, profiles, skills, and global targets.
type RulesManifest struct {
	Version       int                    `yaml:"version"`
	BaseTemplate  string                 `yaml:"base_template"`
	RulesDir      string                 `yaml:"rules_dir"`
	SkillsDir     string                 `yaml:"skills_dir"`
	Profiles      map[string]RuleProfile `yaml:"profiles"`
	GlobalTargets []AgentTarget          `yaml:"global_targets"`
}

// RuleProfile lists the ordered rule files belonging to a named profile.
type RuleProfile struct {
	Description string   `yaml:"description,omitempty"`
	Rules       []string `yaml:"rules"`
}

// AgentTarget defines where global AGENTS.md, rules, and skills are synced for an AI tool.
type AgentTarget struct {
	Name       string            `yaml:"name"`
	OS         []string          `yaml:"os,omitempty"`
	Profile    string            `yaml:"profile,omitempty"`
	AgentsFile map[string]string `yaml:"agents_file,omitempty"`
	RulesDir   map[string]string `yaml:"rules_dir,omitempty"`
	SkillsDir  map[string]string `yaml:"skills_dir,omitempty"`
	OnlyIfDir  map[string]string `yaml:"only_if_dir,omitempty"`
}

// AppsManifest lists cross-platform software packages managed by `dots apps` and `dots bootstrap`.
type AppsManifest struct {
	Version int       `yaml:"version"`
	Apps    []AppSpec `yaml:"apps"`
}

// AppSpec describes how to detect and install one application across OSes.
type AppSpec struct {
	Name        string                   `yaml:"name"`
	Group       string                   `yaml:"group,omitempty"` // core, toolchains, lsp, linters, editors, browsers, agents
	Description string                   `yaml:"description,omitempty"`
	CheckCmd    string                   `yaml:"check_cmd,omitempty"`
	CheckPaths  map[string][]string      `yaml:"check_paths,omitempty"`
	Install     map[string]InstallMethod `yaml:"install"`
}

// InstallMethod specifies a package manager or shell command for one OS.
type InstallMethod struct {
	Manager string   `yaml:"manager"` // winget, scoop, brew, brew-cask, apt, pacman, npm, pnpm, go, uv, rustup, cargo, cmd
	Package string   `yaml:"package,omitempty"`
	Args    []string `yaml:"args,omitempty"`
	Command string   `yaml:"command,omitempty"`
	Note    string   `yaml:"note,omitempty"`
}

// WorkspaceManifest lists workspace roots per OS and repositories to clone.
type WorkspaceManifest struct {
	Version int               `yaml:"version"`
	Roots   map[string]string `yaml:"roots"`
	Repos   []RepoSpec        `yaml:"repos"`
}

// RepoSpec defines one Git repository inside the workspace.
type RepoSpec struct {
	Name     string `yaml:"name"`
	Repo     string `yaml:"repo"` // GitHub "owner/name" or full git URL
	Path     string `yaml:"path,omitempty"`
	Branch   string `yaml:"branch,omitempty"`
	Optional bool   `yaml:"optional,omitempty"`
}
