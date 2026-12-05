package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

const setupJournal = ".simcity-2013-setup.transaction"
const setupDraft = ".simcity-2013-setup.work"

type setupFileRecord struct {
	Name   string
	Before string
	After  string
}

type setupFileChange struct {
	setupFileRecord
	source string
	bytes  []byte
	reuse  bool
}

func setupFileState(path string) (string, error) {
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() {
		return "", fmt.Errorf("expected a regular file: %s", path)
	}
	return setupHash(path)
}

func checkSetupState(path, expected string) error {
	actual, err := setupFileState(path)
	if err != nil {
		return err
	}
	if actual != expected {
		return fmt.Errorf("unexpected SHA-256 or presence of %s", path)
	}
	return nil
}

func setupBytesChange(name, before string, content []byte) setupFileChange {
	return setupFileChange{
		setupFileRecord: setupFileRecord{name, before, fmt.Sprintf("%x", sha256.Sum256(content))},
		bytes:           content,
	}
}

func setupSourceChange(name, before, after, source string, reuse bool) setupFileChange {
	return setupFileChange{setupFileRecord: setupFileRecord{name, before, after}, source: source, reuse: reuse}
}

func setupRemoval(name, before string) setupFileChange {
	return setupFileChange{setupFileRecord: setupFileRecord{Name: name, Before: before}}
}

func setupTarget(data, name string) (string, error) {
	if name != filepath.ToSlash(filepath.Clean(filepath.FromSlash(name))) || !filepath.IsLocal(name) || !setupManagedFile(name) {
		return "", fmt.Errorf("unexpected path in setup transaction: %q", name)
	}
	root := filepath.Clean(data)
	if name == offlineRenderer || name == offlineRendererBackup {
		root = filepath.Dir(root)
	}
	target := filepath.Join(root, filepath.FromSlash(name))
	for dir := filepath.Dir(target); dir != root; dir = filepath.Dir(dir) {
		info, err := os.Lstat(dir)
		if err != nil {
			return "", err
		}
		if !info.IsDir() {
			return "", fmt.Errorf("expected a directory: %s", dir)
		}
	}
	return target, nil
}

func setupManagedFile(name string) bool {
	switch name {
	case uiPackage, uiReceiptName, worldReceiptName, offlineMod, offlineWithIntroMod, offlineReceiptName, offlineRenderer, offlineRendererBackup:
		return true
	}
	for _, file := range worldPackages {
		if name == file {
			return true
		}
	}
	for _, part := range cleanupParts {
		for _, file := range part.files {
			if name == file {
				return true
			}
		}
	}
	for _, legacy := range legacyExpansionPackages {
		if name == filepath.ToSlash(legacy.name) {
			return true
		}
	}
	return worldArchiveName(strings.TrimSuffix(name, worldBackup))
}

func worldArchiveName(name string) bool {
	return filepath.IsLocal(name) && !strings.ContainsAny(name, "/\\:") &&
		strings.HasPrefix(name, "SimCity") && strings.HasSuffix(name, ".package")
}

func setupEntry(dir, kind string, index int) string {
	return filepath.Join(dir, fmt.Sprintf("%s-%d", kind, index))
}

func clearSetupDraft(data string) error {
	path := filepath.Join(data, setupDraft)
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return fmt.Errorf("setup staging path is occupied: %s", path)
	}
	entries, err := os.ReadDir(path)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		name := entry.Name()
		if !entry.Type().IsRegular() || (name != "changes.json" &&
			!numberedSetupEntry(name, "incoming") && !numberedSetupEntry(name, "previous")) {
			return fmt.Errorf("setup staging path contains an unfamiliar entry: %s", filepath.Join(path, name))
		}
	}
	return os.RemoveAll(path)
}

func numberedSetupEntry(name, prefix string) bool {
	suffix, ok := strings.CutPrefix(name, prefix+"-")
	if !ok {
		return false
	}
	index, err := strconv.Atoi(suffix)
	return err == nil && index >= 0 && strconv.Itoa(index) == suffix
}

func setupPending(data string) (bool, error) {
	for _, name := range []string{setupJournal, setupDraft} {
		_, err := os.Lstat(filepath.Join(data, name))
		if err == nil {
			return true, nil
		}
		if !errors.Is(err, os.ErrNotExist) {
			return false, err
		}
	}
	return false, nil
}

func readSetupJournal(data string) ([]setupFileRecord, error) {
	dir := filepath.Join(data, setupJournal)
	info, err := os.Lstat(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	path := filepath.Join(dir, "changes.json")
	if !info.IsDir() || !regularFile(path) {
		return nil, fmt.Errorf("invalid setup journal: %s", dir)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var records []setupFileRecord
	if err := json.Unmarshal(raw, &records); err != nil {
		return nil, err
	}
	if len(records) == 0 {
		return nil, fmt.Errorf("empty setup journal: %s", dir)
	}
	seen := make(map[string]bool)
	for _, rec := range records {
		key := strings.ToLower(rec.Name)
		if seen[key] || rec.Before == rec.After ||
			(rec.Before != "" && !validSetupHash(rec.Before)) || (rec.After != "" && !validSetupHash(rec.After)) {
			return nil, fmt.Errorf("invalid file record in setup journal: %q", rec.Name)
		}
		if _, err := setupTarget(data, rec.Name); err != nil {
			return nil, err
		}
		seen[key] = true
	}
	return records, nil
}

func restoreSetupFiles(data string, records []setupFileRecord) error {
	dir := filepath.Join(data, setupJournal)
	var result error
	for i := len(records) - 1; i >= 0; i-- {
		if err := restoreSetupFile(data, dir, i, records[i]); err != nil {
			result = errors.Join(result, err)
		}
	}
	if result != nil {
		return fmt.Errorf("restore previous installation from %s: %w", dir, result)
	}
	return os.Rename(dir, filepath.Join(data, setupDraft))
}

func restoreSetupFile(data, dir string, index int, rec setupFileRecord) error {
	target, err := setupTarget(data, rec.Name)
	if err != nil {
		return err
	}
	previous := setupEntry(dir, "previous", index)
	oldInfo, err := os.Lstat(previous)
	if errors.Is(err, os.ErrNotExist) && rec.Before != "" {
		return checkSetupState(target, rec.Before)
	}
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if oldInfo != nil {
		if rec.Before == "" || !oldInfo.Mode().IsRegular() {
			return fmt.Errorf("unexpected rollback file: %s", previous)
		}
		if err := checkSetupState(previous, rec.Before); err != nil {
			return err
		}
	}
	current, err := os.Lstat(target)
	if err == nil {
		incoming, stageErr := os.Lstat(setupEntry(dir, "incoming", index))
		if stageErr != nil || !current.Mode().IsRegular() || !os.SameFile(current, incoming) {
			return fmt.Errorf("file changed during setup: %s", target)
		}
		if err := checkSetupState(target, rec.After); err != nil {
			return err
		}
		if err := os.Remove(target); err != nil {
			return err
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if oldInfo != nil {
		return os.Rename(previous, target)
	}
	return nil
}

// Call under the game lock before reading or modifying packages.
func recoverSetup(data string) error {
	records, err := readSetupJournal(data)
	if err != nil {
		return err
	}
	if err := clearSetupDraft(data); err != nil {
		return err
	}
	if len(records) == 0 {
		return nil
	}
	if err := requireClosed(); err != nil {
		return err
	}
	if err := restoreSetupFiles(data, records); err != nil {
		return err
	}
	return clearSetupDraft(data)
}

func setupStagingBytes(changes []setupFileChange) (uint64, error) {
	var size uint64
	for _, change := range changes {
		size += 8192 // Allow for allocation rounding and journal metadata.
		if change.source != "" && !change.reuse {
			info, err := os.Lstat(change.source)
			if err != nil {
				return 0, err
			}
			if !info.Mode().IsRegular() {
				return 0, fmt.Errorf("expected a regular build file: %s", change.source)
			}
			size += uint64(info.Size())
		}
		size += uint64(len(change.bytes))
	}
	return size, nil
}

func stageSetupFile(ctx context.Context, path string, c setupFileChange) error {
	if c.reuse {
		return os.Link(c.source, path)
	}
	if c.source == "" {
		return writeSetupStage(path, func(output io.Writer) error {
			_, err := output.Write(c.bytes)
			return err
		})
	}
	input, err := os.Open(c.source)
	if err != nil {
		return err
	}
	defer input.Close()
	return writeSetupStage(path, func(output io.Writer) error {
		_, err := io.Copy(output, setupContextReader{ctx, input})
		return err
	})
}

func writeSetupStage(path string, write func(io.Writer) error) error {
	output, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0644)
	if err != nil {
		return err
	}
	return errors.Join(write(output), output.Sync(), output.Close())
}

func applySetupFiles(ctx context.Context, data string, changes []setupFileChange) (result error) {
	if len(changes) == 0 {
		return nil
	}
	size, err := setupStagingBytes(changes)
	if err != nil {
		return err
	}
	if err := checkSetupSpace(setupSpaceRequest{data, "staged game files", size}); err != nil {
		return err
	}
	draft := filepath.Join(data, setupDraft)
	if err := os.Mkdir(draft, 0700); err != nil {
		return err
	}
	defer func() { _ = clearSetupDraft(data) }()
	records := make([]setupFileRecord, 0, len(changes))
	targets := make([]string, 0, len(changes))
	seen := make(map[string]bool)
	for i, change := range changes {
		if err := ctx.Err(); err != nil {
			return err
		}
		target, err := setupTarget(data, change.Name)
		if err != nil {
			return err
		}
		key := strings.ToLower(change.Name)
		if seen[key] || change.Before == change.After {
			return fmt.Errorf("conflicting setup changes for %s", target)
		}
		seen[key] = true
		targets = append(targets, target)
		records = append(records, change.setupFileRecord)
		if change.After != "" {
			staged := setupEntry(draft, "incoming", i)
			if err := stageSetupFile(ctx, staged, change); err != nil {
				return err
			}
			if err := checkSetupState(staged, change.After); err != nil {
				return err
			}
		}
	}
	// Validate all live versions before publishing the journal and touching the game.
	for i, target := range targets {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := checkSetupState(target, records[i].Before); err != nil {
			return err
		}
	}
	if err := writeSetupStage(filepath.Join(draft, "changes.json"), func(output io.Writer) error {
		return json.NewEncoder(output).Encode(records)
	}); err != nil {
		return err
	}
	if err := requireClosed(); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	dir := filepath.Join(data, setupJournal)
	if err := os.Rename(draft, dir); err != nil {
		return err
	}
	defer func() {
		if result != nil {
			result = errors.Join(result, restoreSetupFiles(data, records))
		}
	}()
	for i, target := range targets {
		rec := records[i]
		if rec.Before != "" {
			if err := checkSetupState(target, rec.Before); err != nil {
				return err
			}
			if err := os.Rename(target, setupEntry(dir, "previous", i)); err != nil {
				return err
			}
		}
		if rec.After != "" {
			if err := os.Link(setupEntry(dir, "incoming", i), target); err != nil {
				return err
			}
		}
	}
	return os.Rename(dir, draft)
}
