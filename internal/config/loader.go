package config

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"

	"github.com/spf13/viper"
	"gopkg.in/yaml.v3"
)

// ErrTargetNotFound indicates that a target glob matched no installed files.
var ErrTargetNotFound = errors.New("target not found")

var token = regexp.MustCompile(`\$\{[^}]+\}`)

type Resolver struct {
	goos  string
	paths map[string]string
	err   error
}

var _ PathResolver = (*Resolver)(nil)

func userHome(goos string, env func(string) string) (string, error) {
	if goos == "windows" && env("USERPROFILE") != "" {
		return env("USERPROFILE"), nil
	}
	if home := env("HOME"); home != "" {
		return home, nil
	}
	if home := env("USERPROFILE"); home != "" {
		return home, nil
	}
	return os.UserHomeDir()
}

func defaultWorkspace(goos, home string) (string, error) {
	if goos == "windows" {
		const drive = "D:\\"
		info, err := os.Stat(drive)
		if err == nil && info.IsDir() {
			return filepath.Join(drive, "workspace"), nil
		}
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return "", err
		}
	}
	return filepath.Join(home, "workspace"), nil
}

func NewResolver(goos, repoDir, workspaceDir string, env func(string) string) *Resolver {
	if goos == "" {
		goos = runtime.GOOS
	}
	if env == nil {
		env = os.Getenv
	}
	home, err := userHome(goos, env)
	if err == nil && workspaceDir == "" {
		workspaceDir, err = defaultWorkspace(goos, home)
	}
	xdg := env("XDG_CONFIG_HOME")
	if xdg == "" {
		xdg = filepath.Join(home, ".config")
	}
	appData, localData := env("APPDATA"), env("LOCALAPPDATA")
	switch goos {
	case "darwin":
		appData = filepath.Join(home, "Library", "Application Support")
		localData = filepath.Join(home, "Library", "Caches")
	case "linux":
		appData = xdg
		localData = filepath.Join(home, ".local", "share")
	}
	xdgData := env("XDG_DATA_HOME")
	if xdgData == "" {
		xdgData = appData
		if goos == "linux" {
			xdgData = localData
		}
	}
	return &Resolver{goos: goos, err: err, paths: map[string]string{
		"HOME": home, "REPO": repoDir, "WORKSPACE": workspaceDir,
		"APPDATA": appData, "LOCALAPPDATA": localData, "XDG_CONFIG_HOME": xdg,
		"XDG_DATA_HOME": xdgData, "DOCUMENTS": filepath.Join(home, "Documents"),
	}}
}

func (r *Resolver) OS() string { return r.goos }

func (r *Resolver) Expand(raw string) (string, error) {
	if r.err != nil {
		return "", r.err
	}
	var missing string
	path := token.ReplaceAllStringFunc(raw, func(name string) string {
		value := r.paths[name[2:len(name)-1]]
		if value == "" {
			missing = name
		}
		return value
	})
	if missing != "" {
		return "", fmt.Errorf("unresolved path token %s", missing)
	}
	path = filepath.Clean(path)
	if !strings.Contains(path, "*") {
		return path, nil
	}
	// Glob may never check the pattern when the directory is empty.
	if _, err := filepath.Match(path, path); err != nil {
		return "", err
	}
	matches, err := filepath.Glob(path)
	if err != nil {
		return "", err
	}
	if len(matches) == 0 {
		return "", fmt.Errorf("%w: %s", ErrTargetNotFound, path)
	}
	return slices.Min(matches), nil
}

func isUnix(goos string) bool { return goos == "darwin" || goos == "linux" }

func TargetForOS(targets map[string]string, goos string) (string, bool) {
	if path, ok := targets[goos]; ok {
		return path, true
	}
	if isUnix(goos) {
		if path, ok := targets["unix"]; ok {
			return path, true
		}
	}
	path, ok := targets["default"]
	return path, ok
}

func MatchesOS(allowed []string, goos string) bool {
	for _, name := range allowed {
		if name == goos || name == "unix" && isUnix(goos) {
			return true
		}
	}
	return len(allowed) == 0
}

func loadManifest[T any](repoDir, name string) (T, error) {
	return readManifest[T](filepath.Join(repoDir, "manifests", name+".yaml"))
}

func readManifest[T any](path string) (T, error) {
	var manifest T
	data, err := os.ReadFile(path)
	if err != nil {
		return manifest, err
	}
	if err := yaml.Unmarshal(data, &manifest); err != nil {
		return manifest, fmt.Errorf("%s: %w", path, err)
	}
	return manifest, nil
}

func LoadDotfiles(repoDir string) (DotfilesManifest, error) {
	return loadManifest[DotfilesManifest](repoDir, "dotfiles")
}

func LoadRules(rulesDir string) (RulesManifest, error) {
	m, err := readManifest[RulesManifest](filepath.Join(rulesDir, "rules.yaml"))
	if errors.Is(err, fs.ErrNotExist) {
		return loadManifest[RulesManifest](rulesDir, "rules")
	}
	return m, err
}

func LoadApps(repoDir string) (AppsManifest, error) {
	return loadManifest[AppsManifest](repoDir, "apps")
}

func LoadWorkspace(repoDir string) (WorkspaceManifest, error) {
	return loadManifest[WorkspaceManifest](repoDir, "workspace")
}

func LoadValues(valuesDir string) (ValuesConfig, error) {
	var cfg ValuesConfig
	path := filepath.Join(valuesDir, "values.yaml")
	data, err := os.ReadFile(path)
	if err != nil {
		return cfg, err
	}
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		// YAML type errors can include the contents of private fields.
		return ValuesConfig{}, fmt.Errorf("%s: invalid values YAML", path)
	}
	return cfg, nil
}

func NormalizeSSHRepo(raw string) string {
	raw = strings.TrimSpace(raw)
	owner, name, ok := strings.Cut(raw, "/")
	if !ok || owner == "" || owner == "." || owner == ".." || name == "" ||
		strings.ContainsAny(raw, `@:\`) || strings.Contains(name, "/") {
		return raw
	}
	return "git@github.com:" + strings.TrimSuffix(raw, ".git") + ".git"
}

func UserConfigPath(goos string, env func(string) string) (string, error) {
	if env == nil {
		env = os.Getenv
	}
	home, err := userHome(goos, env)
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".config", "dots", "dot.yaml"), nil
}

// SaveUserConfigAt updates only the supplied private checkout settings.
func SaveUserConfigAt(path, valuesRepo, valuesDir string) error {
	return saveCheckoutAt(path, "values", valuesRepo, valuesDir)
}

// SaveRulesUserConfigAt preserves the private checkout and other user settings.
func SaveRulesUserConfigAt(path, rulesRepo, rulesDir string) error {
	return saveCheckoutAt(path, "rules", rulesRepo, rulesDir)
}

func saveCheckoutAt(path, name, repo, dir string) error {
	if repo == "" && dir == "" {
		return nil
	}
	var settings map[string]any
	data, err := os.ReadFile(path)
	if err == nil {
		if err := yaml.Unmarshal(data, &settings); err != nil {
			return fmt.Errorf("%s: invalid user config", path)
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if settings == nil {
		settings = make(map[string]any)
	}
	if repo != "" {
		settings[name+"_repo"] = repo
	}
	if dir != "" {
		settings[name+"_dir"] = dir
	}
	data, err = yaml.Marshal(settings)
	if err != nil {
		return err
	}
	return WritePrivateFile(path, data, 0o600)
}

// WritePrivateFile stages private data in the destination directory before replacing the file.
func WritePrivateFile(path string, data []byte, mode fs.FileMode) (err error) {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".dot-tmp-*")
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			err = errors.Join(err, os.Remove(f.Name()))
		}
	}()
	if _, err = f.Write(data); err == nil {
		err = f.Chmod(mode)
	}
	if err = errors.Join(err, f.Close()); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}

func findRepo() (string, error) {
	dir, err := os.Getwd()
	if err != nil {
		return "", err
	}
	for {
		info, err := os.Stat(filepath.Join(dir, "manifests", "dotfiles.yaml"))
		if err == nil && info.Mode().IsRegular() {
			return dir, nil
		}
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return "", err
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", nil
		}
		dir = parent
	}
}

func readRuntimeFile(v *viper.Viper, repo, userPath string) error {
	v.SetConfigFile(filepath.Join(repo, "dot.yaml"))
	err := v.ReadInConfig()
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	// A checkout config still takes precedence. Fall back to the user's
	// standalone checkout settings even when the shared config exists.
	user := v
	if err == nil {
		user = viper.New()
	}
	user.SetConfigFile(userPath)
	if err := user.ReadInConfig(); errors.Is(err, fs.ErrNotExist) {
		return nil
	} else if err != nil {
		return err
	}
	if user != v {
		for _, key := range []string{"rules_repo", "rules_dir", "values_repo", "values_dir"} {
			v.SetDefault(key, user.GetString(key))
		}
	}
	return nil
}

// A misspelled dry_run must not silently enable writes.
func runtimeBool(v *viper.Viper, name string, flag bool) (bool, error) {
	if flag || !v.IsSet(name) {
		return flag, nil
	}
	value, err := strconv.ParseBool(v.GetString(name))
	if err != nil {
		return false, fmt.Errorf("%s: %w", name, err)
	}
	return value, nil
}

func hasFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular()
}

func LoadRuntime(repoDirOverride, workspaceOverride string, dryRun, verbose bool) (RuntimeConfig, error) {
	v := viper.New()
	v.SetEnvPrefix("DOT")
	v.AutomaticEnv()
	v.SetDefault("os", runtime.GOOS)

	repo := repoDirOverride
	if repo == "" {
		repo = v.GetString("repo")
	}
	if repo == "" {
		var err error
		repo, err = findRepo()
		if err != nil {
			return RuntimeConfig{}, err
		}
	}
	home, err := userHome(v.GetString("os"), os.Getenv)
	if err != nil {
		return RuntimeConfig{}, err
	}
	workspace := func() (string, error) {
		if workspaceOverride != "" {
			return workspaceOverride, nil
		}
		if dir := v.GetString("workspace"); dir != "" {
			return dir, nil
		}
		return defaultWorkspace(v.GetString("os"), home)
	}

	// Probe the default checkout before falling back to the per-user config.
	candidate := repo
	if candidate == "" {
		dir, err := workspace()
		if err != nil {
			return RuntimeConfig{}, err
		}
		candidate = filepath.Join(dir, "dot")
	}
	if err := readRuntimeFile(v, candidate, filepath.Join(home, ".config", "dots", "dot.yaml")); err != nil {
		return RuntimeConfig{}, err
	}
	dir, err := workspace()
	if err != nil {
		return RuntimeConfig{}, err
	}
	if repo == "" {
		repo = v.GetString("repo")
		if repo == "" {
			repo = filepath.Join(dir, "dot")
		}
	}
	dryRun, err = runtimeBool(v, "dry_run", dryRun)
	if err != nil {
		return RuntimeConfig{}, err
	}
	verbose, err = runtimeBool(v, "verbose", verbose)
	if err != nil {
		return RuntimeConfig{}, err
	}
	repo = filepath.Clean(repo)
	rulesRepo := strings.TrimSpace(v.GetString("rules_repo"))
	rulesDir := v.GetString("rules_dir")
	if rulesDir == "" {
		path := filepath.Join(dir, "dots.rules")
		switch {
		case rulesRepo != "" || hasFile(filepath.Join(path, "rules.yaml")):
			rulesDir = path
		case hasFile(filepath.Join(repo, "manifests", "rules.yaml")):
			rulesDir = repo
		}
	}
	valuesRepo := strings.TrimSpace(v.GetString("values_repo"))
	valuesDir := v.GetString("values_dir")
	if valuesDir == "" {
		path := filepath.Join(dir, "dots.values")
		if valuesRepo != "" || hasFile(filepath.Join(path, "values.yaml")) {
			valuesDir = path
		}
	}
	return RuntimeConfig{
		RepoDir:      repo,
		WorkspaceDir: filepath.Clean(dir),
		RulesRepo:    rulesRepo,
		RulesDir:     rulesDir,
		ValuesRepo:   valuesRepo,
		ValuesDir:    valuesDir,
		OS:           v.GetString("os"),
		DryRun:       dryRun,
		Verbose:      verbose,
	}, nil
}
