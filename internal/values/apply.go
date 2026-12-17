// Package values provisions local settings from a separate private checkout.
package values

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"time"

	"github.com/Zhaoyikaiii/dot/internal/config"
	"github.com/Zhaoyikaiii/dot/internal/jsonmerge"
)

type ApplyOptions struct {
	DryRun, NoFetch bool
	HTTPClient      *http.Client
	Now             func() time.Time
}

func (o ApplyOptions) now() time.Time {
	if o.Now != nil {
		return o.Now()
	}
	return time.Now()
}

type Action struct {
	Kind, Name, Target, Status, Detail string
}

func Apply(ctx context.Context, valuesDir string, resolver config.PathResolver, opts ApplyOptions) ([]Action, error) {
	cfg, err := config.LoadValues(valuesDir)
	if err != nil {
		return nil, err
	}
	actions, err := ApplyClash(ctx, cfg.Clash, resolver, opts)
	if err != nil {
		return actions, err
	}
	if len(cfg.ZedLocal) > 0 {
		a, err := applyZed(cfg.ZedLocal, resolver, opts)
		if err != nil {
			return actions, err
		}
		actions = append(actions, a)
	}
	for _, rule := range cfg.Files {
		a, err := applyFile(valuesDir, rule, resolver, opts)
		if err != nil {
			return actions, fmt.Errorf("private file %s: %w", rule.ID, err)
		}
		actions = append(actions, a)
	}
	return actions, nil
}

func ZedPath(resolver config.PathResolver) (string, error) {
	if resolver.OS() == "windows" {
		return resolver.Expand("${APPDATA}/Zed/settings.json")
	}
	return resolver.Expand("${XDG_CONFIG_HOME}/zed/settings.json")
}

func applyZed(local map[string]any, resolver config.PathResolver, opts ApplyOptions) (Action, error) {
	a := Action{Kind: "zed", Name: "settings", Status: "unchanged"}
	path, err := ZedPath(resolver)
	if err != nil {
		return a, err
	}
	if err := checkTarget(resolver, path); err != nil {
		return a, err
	}
	a.Target = path
	existing, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		existing = []byte("{}")
	} else if err != nil {
		return a, err
	}
	overlay, err := json.Marshal(local)
	if err != nil {
		return a, errors.New("zed_local must contain JSON-compatible values")
	}
	merged, err := jsonmerge.Apply(existing, overlay, nil, nil)
	if err != nil {
		return a, fmt.Errorf("merge %s: %w", path, err)
	}
	if jsonmerge.Equal(existing, merged) {
		return a, nil
	}
	if opts.DryRun {
		a.Status = "would change"
		return a, nil
	}
	a.Status = "changed"
	return a, config.WritePrivateFile(path, merged, 0o600)
}

func readSource(dir, name string) ([]byte, error) {
	if !filepath.IsLocal(name) {
		return nil, errors.New("source must be inside dots.values")
	}
	// IsLocal checks the spelling. OpenRoot also confines symlinks.
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	data, err := root.ReadFile(name)
	return data, errors.Join(err, root.Close())
}

func applyFile(dir string, rule config.ValuesFileRule, resolver config.PathResolver, opts ApplyOptions) (Action, error) {
	a := Action{Kind: "file", Name: rule.ID, Status: "skipped"}
	raw, ok := config.TargetForOS(rule.Targets, resolver.OS())
	if !ok {
		a.Detail = "no target for " + resolver.OS()
		return a, nil
	}
	if raw == "" {
		return a, errors.New("empty target")
	}
	path, err := resolver.Expand(raw)
	if err != nil {
		return a, err
	}
	a.Target = path
	if err := checkTarget(resolver, path); err != nil {
		return a, err
	}
	mode := fs.FileMode(0o600)
	if rule.Mode != "" {
		n, err := strconv.ParseUint(rule.Mode, 8, 9)
		if err != nil {
			return a, errors.New("expected an octal permission mode such as 0600")
		}
		mode = fs.FileMode(n)
	}
	data, err := readSource(dir, rule.Source)
	if err != nil {
		return a, err
	}
	before, err := os.ReadFile(path)
	exists := err == nil
	if !exists && !errors.Is(err, fs.ErrNotExist) {
		return a, err
	}
	same := exists && bytes.Equal(before, data)
	if same {
		info, err := os.Stat(path)
		if err != nil {
			return a, err
		}
		if info.Mode().Perm() == mode || runtime.GOOS == "windows" && info.Mode().Perm()&0o200 == mode&0o200 {
			a.Status = "unchanged"
			return a, nil
		}
	}
	if opts.DryRun {
		a.Status = "would change"
		return a, nil
	}
	if exists && !same {
		root := filepath.Join(filepath.Dir(path), ".dot-backups")
		if err := checkTarget(resolver, root); err != nil {
			return a, err
		}
		if err := os.MkdirAll(root, 0o700); err != nil {
			return a, err
		}
		snapshot, err := os.MkdirTemp(root, opts.now().UTC().Format("20060102T150405Z-"))
		if err != nil {
			return a, err
		}
		backup := filepath.Join(snapshot, filepath.Base(path))
		if err := config.WritePrivateFile(backup, before, 0o600); err != nil {
			return a, err
		}
		a.Detail = "backup: " + backup
	}
	a.Status = "changed"
	return a, config.WritePrivateFile(path, data, mode)
}

func checkTarget(resolver config.PathResolver, path string) error {
	// Standalone resolvers may have no shared checkout.
	repo, _ := resolver.Expand("${REPO}")
	if repo == "" {
		return nil
	}
	return CheckOutsideRepo(repo, path)
}

// CheckOutsideRepo prevents private checkouts and writes inside the shared tree.
func CheckOutsideRepo(repo, path string) error {
	inside, err := Within(repo, path)
	if inside {
		return errors.New("private values must be outside the dot checkout")
	}
	return err
}

// Within checks for overlapping paths, resolving existing parent links even
// when the destination does not yet exist.
func Within(dir, path string) (bool, error) {
	root, err := resolvedPath(dir)
	if err != nil {
		return false, err
	}
	target, err := resolvedPath(path)
	if err != nil {
		return false, err
	}
	rel, err := filepath.Rel(root, target)
	return err == nil && filepath.IsLocal(rel), nil // Different volumes cannot overlap.
}

func resolvedPath(path string) (string, error) {
	path, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	var tail string
	for {
		resolved, err := filepath.EvalSymlinks(path)
		if !errors.Is(err, fs.ErrNotExist) || filepath.Dir(path) == path {
			return filepath.Join(resolved, tail), err
		}
		tail = filepath.Join(filepath.Base(path), tail)
		path = filepath.Dir(path)
	}
}
