// Package syncer synchronizes only the files and directory trees named in a manifest.
package syncer

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/Zhaoyikaiii/dot/internal/config"
	"github.com/Zhaoyikaiii/dot/internal/jsonmerge"
	"github.com/Zhaoyikaiii/dot/internal/secret"
)

type State string

const (
	StateSynced       State = "synced"
	StateModified     State = "modified"
	StateMissingLocal State = "missing-local"
	StateMissingRepo  State = "missing-repo"
	StateSkipped      State = "skipped"
)

type ItemStatus struct {
	Module, ID, Mode, SourcePath, TargetPath string
	State                                    State
	Detail                                   string
}

type ActionResult struct {
	Module, ID, Direction, SourcePath, TargetPath, BackupPath string
	Changed                                                   bool
	Skipped                                                   bool
	Detail                                                    string
}

type Options struct {
	Modules     []string
	DryRun      bool
	KeepBackups int
}

type Engine struct {
	repoDir  string
	resolver config.PathResolver
	manifest config.DotfilesManifest
}

func New(repoDir string, resolver config.PathResolver, manifest config.DotfilesManifest) *Engine {
	return &Engine{repoDir: repoDir, resolver: resolver, manifest: manifest}
}

const (
	pull        = "pull"
	save        = "save"
	backupDir   = ".dot-backups"
	stampLayout = "20060102T150405.000000000Z"
)

// A plan keeps the exact bytes checked by the scanner until the write phase.
type change struct {
	src, dst, rel string
	before, after []byte
	exists        bool
	perm          fs.FileMode
}

type item struct {
	ItemStatus
	rule      config.FileRule
	direction string
	changes   []change
}

func (e *Engine) plan(opts Options, direction string) ([]item, error) {
	var items []item
	for _, module := range e.manifest.Modules {
		if !config.MatchesOS(module.OS, e.resolver.OS()) || len(opts.Modules) > 0 && !slices.Contains(opts.Modules, module.Name) {
			continue
		}
		for _, rule := range module.Files {
			it := item{
				ItemStatus: ItemStatus{Module: module.Name, ID: rule.ID, Mode: rule.Mode},
				rule:       rule, direction: direction,
			}
			if err := e.prepare(&it); err != nil {
				return nil, fmt.Errorf("%s/%s: %w", module.Name, rule.ID, err)
			}
			items = append(items, it)
		}
	}
	return items, nil
}

func (it *item) skip(reason string) {
	it.State, it.Detail = StateSkipped, reason
}

// Repository paths are relative to the checkout, including overlay paths.
func (e *Engine) repoPath(name string) (string, error) {
	if !filepath.IsLocal(name) {
		return "", fmt.Errorf("invalid repository path %q", name)
	}
	return filepath.Join(e.repoDir, name), nil
}

// inspect distinguishes a missing path from a failed read or a type mismatch.
func inspect(path string, dir bool) (fs.FileInfo, error) {
	info, err := os.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if dir && !info.IsDir() || !dir && !info.Mode().IsRegular() {
		return nil, fmt.Errorf("unexpected file type at %s: %s", path, info.Mode().Type())
	}
	return info, nil
}

func (e *Engine) prepare(it *item) error {
	rule, direction := it.rule, it.direction
	switch it.Mode {
	case "":
		it.Mode = "file"
	case "file", "dir", "json-merge":
	default:
		return fmt.Errorf("unknown mode %q", it.Mode)
	}
	repo, err := e.repoPath(rule.Source)
	if err != nil {
		return err
	}
	it.SourcePath = repo
	raw, ok := config.TargetForOS(rule.Targets, e.resolver.OS())
	if !ok {
		it.skip("no target for " + e.resolver.OS())
		return nil
	}
	if raw == "" {
		return errors.New("empty target")
	}
	local, err := e.resolver.Expand(raw)
	if err != nil {
		if rule.Optional && errors.Is(err, config.ErrTargetNotFound) {
			it.skip(err.Error())
			return nil
		}
		return err
	}
	it.TargetPath = local
	dir := it.Mode == "dir"
	localInfo, err := inspect(local, dir)
	if err != nil {
		return err
	}
	if localInfo == nil && rule.Optional {
		it.skip("optional target missing")
		return nil
	}
	repoInfo, err := inspect(repo, dir)
	if err != nil {
		return err
	}
	if repoInfo == nil && direction == pull {
		it.State = StateMissingRepo
		if rule.Optional {
			it.skip("optional source missing")
		}
		return nil
	}
	if localInfo == nil && direction == save {
		it.State = StateMissingLocal
		return nil
	}

	src, dst := repo, local
	srcInfo, dstInfo := repoInfo, localInfo
	if direction == save {
		src, dst = local, repo
		srcInfo, dstInfo = localInfo, repoInfo
	}
	if dir {
		err = e.walk(it, src, dst)
	} else {
		c := change{src: src, dst: dst, rel: filepath.Base(dst)}
		err = e.compare(it, c, srcInfo, dstInfo)
	}
	if err != nil {
		return err
	}
	switch {
	case localInfo == nil:
		it.State = StateMissingLocal
	case repoInfo == nil:
		it.State = StateMissingRepo
	case len(it.changes) > 0:
		it.State = StateModified
	default:
		it.State = StateSynced
	}
	return nil
}

func (e *Engine) walk(it *item, src, dst string) error {
	return filepath.WalkDir(src, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || path == src {
			return err
		}
		if entry.Name() == backupDir || entry.Name() == ".git" {
			if entry.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		// Check each destination directory before descending through it.
		dstInfo, err := inspect(target, entry.IsDir())
		if err != nil || entry.IsDir() {
			return err
		}
		srcInfo, err := entry.Info()
		if err != nil {
			return err
		}
		if !srcInfo.Mode().IsRegular() {
			return fmt.Errorf("not a regular file: %s", path)
		}
		return e.compare(it, change{src: path, dst: target, rel: rel}, srcInfo, dstInfo)
	})
}

func (e *Engine) compare(it *item, c change, src, dst fs.FileInfo) error {
	var err error
	c.after, err = os.ReadFile(c.src)
	if err != nil {
		return err
	}
	c.perm = src.Mode().Perm()
	c.exists = dst != nil
	if c.exists {
		c.before, err = os.ReadFile(c.dst)
		if err != nil {
			return err
		}
		c.perm = dst.Mode().Perm()
	}
	if it.Mode == "json-merge" {
		if err := e.renderJSON(&c, it.rule, it.direction); err != nil {
			return fmt.Errorf("%s: %w", c.src, err)
		}
	}
	if it.direction == save && it.rule.NormalizeLF {
		c.after = bytes.ReplaceAll(c.after, []byte("\r\n"), []byte("\n"))
	}
	if c.exists && (bytes.Equal(c.before, c.after) || it.Mode == "json-merge" && jsonmerge.Equal(c.before, c.after)) {
		return nil
	}
	it.changes = append(it.changes, c)
	return nil
}

func (e *Engine) renderJSON(c *change, rule config.FileRule, direction string) error {
	var err error
	if direction == save {
		c.after, err = jsonmerge.Strip(c.after, rule.PreserveKeys)
		return err
	}
	var overlay []byte
	if name, ok := config.TargetForOS(rule.Overlays, e.resolver.OS()); ok {
		path, err := e.repoPath(name)
		if err != nil {
			return err
		}
		overlay, err = os.ReadFile(path)
		if err != nil {
			return err
		}
	}
	c.after, err = jsonmerge.Apply(c.after, overlay, c.before, rule.PreserveKeys)
	return err
}

func (e *Engine) Status(opts Options) ([]ItemStatus, error) {
	items, err := e.plan(opts, pull)
	if err != nil {
		return nil, err
	}
	status := make([]ItemStatus, len(items))
	for i, it := range items {
		status[i] = it.ItemStatus
	}
	return status, nil
}

func (e *Engine) Pull(opts Options) ([]ActionResult, error) {
	return e.run(opts, pull)
}

func (e *Engine) Save(opts Options) ([]ActionResult, error) {
	return e.run(opts, save)
}

func preflight(items []item) error {
	var problems []error
	for _, it := range items {
		if it.direction == pull && it.State == StateMissingRepo {
			return fmt.Errorf("%s: %w", it.SourcePath, fs.ErrNotExist)
		}
		if it.direction != save {
			continue
		}
		if it.State == StateMissingLocal {
			problems = append(problems, fmt.Errorf("%s: %w", it.TargetPath, fs.ErrNotExist))
			continue
		}
		for _, c := range it.changes {
			for _, f := range secret.ScanContent(c.src, c.after) {
				problems = append(problems, fmt.Errorf("%s:%d: secret detected (%s) %s", f.Path, f.Line, f.Rule, f.Snippet))
			}
		}
	}
	return errors.Join(problems...)
}

func (e *Engine) run(opts Options, direction string) ([]ActionResult, error) {
	items, err := e.plan(opts, direction)
	if err != nil {
		return nil, err
	}
	if err := preflight(items); err != nil {
		return nil, err
	}

	// All rules writing to the same directory share a single pull snapshot.
	snapshots := make(map[string]string)
	var results []ActionResult
	for _, it := range items {
		result := ActionResult{
			Module: it.Module, ID: it.ID, Direction: direction, Detail: it.Detail,
			SourcePath: it.SourcePath, TargetPath: it.TargetPath,
		}
		if direction == save {
			result.SourcePath, result.TargetPath = it.TargetPath, it.SourcePath
		}
		switch {
		case it.State == StateSkipped:
			result.Skipped = true
		case it.State == StateSynced:
			result.Skipped, result.Detail = true, "already synced"
		case opts.DryRun:
			result.Changed, result.Detail = true, "dry run"
		default:
			if err := it.write(&result, snapshots); err != nil {
				return results, fmt.Errorf("%s/%s: %w", it.Module, it.ID, err)
			}
			result.Changed = true
		}
		results = append(results, result)
	}
	for root := range snapshots {
		if err := prune(root, opts.KeepBackups); err != nil {
			return results, err
		}
	}
	return results, nil
}

func (it *item) write(result *ActionResult, snapshots map[string]string) error {
	root := result.TargetPath
	if it.Mode == "dir" {
		if err := os.MkdirAll(root, 0755); err != nil {
			return err
		}
	} else {
		root = filepath.Dir(root)
	}
	for _, c := range it.changes {
		if result.Direction == pull && c.exists {
			snapshot := snapshots[root]
			if snapshot == "" {
				var err error
				snapshot, err = newSnapshot(root)
				if err != nil {
					return err
				}
				snapshots[root] = snapshot
			}
			path := filepath.Join(snapshot, c.rel)
			if err := atomicWrite(path, c.before, 0600); err != nil {
				return err
			}
			result.BackupPath = path
			if it.Mode == "dir" {
				result.BackupPath = snapshot
			}
		}
		if err := atomicWrite(c.dst, c.after, c.perm); err != nil {
			return err
		}
	}
	return nil
}

func atomicWrite(path string, data []byte, perm fs.FileMode) (err error) {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0755); err != nil {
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
	_, err = f.Write(data)
	if err == nil {
		err = f.Chmod(perm)
	}
	if err = errors.Join(err, f.Close()); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}

func newSnapshot(root string) (string, error) {
	dir := filepath.Join(root, backupDir)
	if _, err := inspect(dir, true); err != nil {
		return "", err
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return "", err
	}
	for stamp := time.Now().UTC(); ; stamp = stamp.Add(time.Nanosecond) {
		path := filepath.Join(dir, stamp.Format(stampLayout))
		err := os.Mkdir(path, 0700)
		if !errors.Is(err, fs.ErrExist) {
			return path, err
		}
	}
}

func prune(root string, keep int) error {
	if keep <= 0 {
		keep = 5
	}
	dir := filepath.Join(root, backupDir)
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	// ReadDir sorts by name. Ignore anything that isn't a dots snapshot.
	for _, entry := range slices.Backward(entries) {
		if !entry.IsDir() {
			continue
		}
		if _, err := time.Parse(stampLayout, entry.Name()); err != nil {
			continue
		}
		if keep > 0 {
			keep--
			continue
		}
		if err := os.RemoveAll(filepath.Join(dir, entry.Name())); err != nil {
			return err
		}
	}
	return nil
}

// Diff shows the current local files on the minus side and the rendered
// repository files on the plus side. Omit context to keep local settings private.
func (e *Engine) Diff(opts Options) (string, error) {
	items, err := e.plan(opts, pull)
	if err != nil {
		return "", err
	}
	var out strings.Builder
	for _, it := range items {
		for _, c := range it.changes {
			if it.Mode == "json-merge" && len(c.before) > 0 {
				// Even a trailing comma change can expose an unchanged local value.
				c.before, err = jsonmerge.Strip(c.before, it.rule.PreserveKeys)
				if err != nil {
					return "", fmt.Errorf("%s: %w", c.dst, err)
				}
				c.after, err = jsonmerge.Strip(c.after, it.rule.PreserveKeys)
				if err != nil {
					return "", fmt.Errorf("%s: %w", c.src, err)
				}
			}
			writeDiff(&out, c)
		}
	}
	return out.String(), nil
}

func lines(data []byte) []string {
	parts := strings.SplitAfter(string(data), "\n")
	if parts[len(parts)-1] == "" {
		parts = parts[:len(parts)-1]
	}
	return parts
}

// Match the nearest unchanged line in the two remaining suffixes. Indexing
// the new lines avoids a quadratic edit table for large settings files.
func writeDiff(out *strings.Builder, c change) {
	fmt.Fprintf(out, "--- %s\n+++ %s\n", c.dst, c.src)
	if bytes.IndexByte(c.before, 0) >= 0 || bytes.IndexByte(c.after, 0) >= 0 {
		out.WriteString("Binary files differ\n")
		return
	}
	old, next := lines(c.before), lines(c.after)
	positions := make(map[string][]int)
	for j, line := range next {
		positions[line] = append(positions[line], j)
	}
	for i, j := 0, 0; i < len(old) || j < len(next); {
		if i < len(old) && j < len(next) && old[i] == next[j] {
			i++
			j++
			continue
		}
		endOld, endNew := len(old), len(next)
		for k := i; k < len(old) && k+j < endOld+endNew; k++ {
			js := positions[old[k]]
			at, _ := slices.BinarySearch(js, j)
			if at < len(js) && k+js[at] < endOld+endNew {
				endOld, endNew = k, js[at]
			}
		}
		fmt.Fprintf(out, "@@ -%d,%d +%d,%d @@\n", startLine(i, endOld), endOld-i, startLine(j, endNew), endNew-j)
		writeLines(out, '-', old[i:endOld])
		writeLines(out, '+', next[j:endNew])
		i, j = endOld, endNew
	}
}

func startLine(start, end int) int {
	if start == end {
		return start
	}
	return start + 1
}

func writeLines(out *strings.Builder, prefix byte, data []string) {
	for _, line := range data {
		out.WriteByte(prefix)
		out.WriteString(line)
		if !strings.HasSuffix(line, "\n") {
			out.WriteString("\n\\ No newline at end of file\n")
		}
	}
}
