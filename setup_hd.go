package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
)

const uiPackage = "000_Codex_UI_IllustrationJaNai.package"
const worldBackup = ".before-world-hd.bak"
const worldReceiptName = ".simcity-2013-world.json"

var worldPackages = map[string]string{
	"rw4": "000_Codex_World_RW4.package", "l8": "000_Codex_World_L8.package",
	"decals": "000_Codex_World_Decals.package", "raster": "000_Codex_World_Raster.package",
	"cubemaps": "000_Codex_World_Cubemaps.package",
}

var worldSets = append([]string{"conflicts"}, slices.Sorted(maps.Keys(worldPackages))...)

type worldReceipt struct {
	Overlays map[string]string         `json:"overlays"`
	Archives map[string]archiveReceipt `json:"archives"`
}

type archiveReceipt struct {
	Original string `json:"original"`
	Patched  string `json:"patched"`
}

type setupHD struct {
	game, data, cache, scratch string
	inputKey, inputs           string
	archives                   []sourceArchive
	runtime                    setupRuntime
}

func setupHash(path string) (string, error) {
	input, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer input.Close()
	digest := sha256.New()
	if _, err := io.Copy(digest, input); err != nil {
		return "", err
	}
	return fmt.Sprintf("%x", digest.Sum(nil)), nil
}

func writeSetupFile(path string, write func(io.Writer) error) error {
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return err
	}
	output, err := os.CreateTemp(filepath.Dir(path), ".setup-")
	if err != nil {
		return err
	}
	defer os.Remove(output.Name())
	if err := errors.Join(write(output), output.Close()); err != nil {
		return err
	}
	return os.Rename(output.Name(), path)
}

func copySetupFile(source, target string) error {
	input, err := os.Open(source)
	if err != nil {
		return err
	}
	defer input.Close()
	return writeSetupFile(target, func(output io.Writer) error {
		_, err := io.Copy(output, input)
		return err
	})
}

func writeSetupBytes(path string, data []byte) error {
	return writeSetupFile(path, func(output io.Writer) error {
		_, err := output.Write(data)
		return err
	})
}

func regularFile(path string) bool {
	info, err := os.Lstat(path)
	return err == nil && info.Mode().IsRegular()
}

func detectComponents(data string) map[string]bool {
	options := map[string]bool{"cleanup": false, "world": false, "ui": regularFile(filepath.Join(data, uiPackage))}
	for _, part := range cleanupParts {
		options[part.id] = part.installed(data)
		options["cleanup"] = options["cleanup"] || options[part.id]
	}
	for name, file := range worldPackages {
		options["world-"+name] = regularFile(filepath.Join(data, file))
		options["world"] = options["world"] || options["world-"+name]
	}
	backups, _ := filepath.Glob(filepath.Join(data, "*"+worldBackup))
	options["world-conflicts"] = len(backups) != 0
	options["world"] = options["world"] || options["world-conflicts"]
	return options
}

type sourceArchive struct {
	name, path, hash string
}

func (h *setupHD) resolveInputs(ctx context.Context) error {
	if h.inputKey != "" {
		return nil
	}
	h.runtime.step("Checking the original game archives…")
	entries, err := os.ReadDir(h.data)
	if err != nil {
		return err
	}
	files, err := hdSource.ReadDir("ui-hd")
	if err != nil {
		return err
	}
	digest := sha256.New()
	for _, entry := range files {
		content, err := hdSource.ReadFile("ui-hd/" + entry.Name())
		if err != nil {
			return err
		}
		fmt.Fprintf(digest, "%s %x\n", entry.Name(), sha256.Sum256(content))
	}
	for _, entry := range entries {
		if err := ctx.Err(); err != nil {
			return err
		}
		name := entry.Name()
		if !strings.HasPrefix(name, "SimCity") || !strings.HasSuffix(name, ".package") || strings.HasPrefix(name, "SimCity_Audio_") {
			continue
		}
		original := filepath.Join(h.data, name)
		if regularFile(original + worldBackup) {
			original += worldBackup
		}
		hash, err := setupHash(original)
		if err != nil {
			return err
		}
		h.archives = append(h.archives, sourceArchive{name, original, hash})
		fmt.Fprintf(digest, "%s %s\n", name, hash)
	}
	h.inputKey = fmt.Sprintf("%x", digest.Sum(nil))
	return nil
}

func (h *setupHD) stageInputs(ctx context.Context) error {
	if h.inputs != "" {
		return nil
	}
	h.inputs = filepath.Join(h.scratch, "game")
	sourceDir := filepath.Join(h.inputs, "SimCityData")
	if err := os.MkdirAll(sourceDir, 0700); err != nil {
		return err
	}
	for _, archive := range h.archives {
		if err := ctx.Err(); err != nil {
			return err
		}
		target := filepath.Join(sourceDir, archive.name)
		if err := os.Link(archive.path, target); err != nil {
			if err := copySetupFile(archive.path, target); err != nil {
				return err
			}
		}
		if hash, err := setupHash(target); err != nil || hash != archive.hash {
			return fmt.Errorf("game archive changed while staging it: %s", archive.path)
		}
	}
	return nil
}

func (h *setupHD) prepareBuild(ctx context.Context, component string, sets ...string) (string, error) {
	if err := h.resolveInputs(ctx); err != nil {
		return "", err
	}
	root := filepath.Join(h.cache, "Packages", h.inputKey)
	target := filepath.Join(root, "world")
	marker := filepath.Join(target, "install.json")
	if component == "ui" {
		target = filepath.Join(root, uiPackage)
		marker = target
	}
	if len(sets) > 0 && len(sets) < len(worldSets) && !regularFile(marker) {
		target = filepath.Join(root, "world-"+strings.Join(sets, "-"))
		marker = filepath.Join(target, "install.json")
	}
	if regularFile(marker) {
		return target, nil
	}
	if err := h.stageInputs(ctx); err != nil {
		return "", err
	}
	if err := h.runtime.prepare(ctx); err != nil {
		return "", err
	}
	h.runtime.step("Preparing " + component + " textures from the cache…")
	args := []string{component, "--game", h.inputs, "--cache", h.cache, "--output", target,
		"--weights", filepath.Join(h.runtime.dependencies, modelZIP)}
	if len(sets) > 0 {
		args = append(args, "--sets")
		args = append(args, sets...)
	}
	err := h.runtime.script(ctx, "build.py", append(args, "--cached-only")...)
	var commandError *exec.ExitError
	if errors.As(err, &commandError) && commandError.ExitCode() == 3 {
		device, err := h.runtime.prepareInference(ctx)
		if err != nil {
			return "", err
		}
		h.runtime.step("Upscaling " + component + " textures…")
		return target, h.runtime.script(ctx, "build.py", append(args, "--device", device)...)
	}
	return target, err
}

func readWorldReceipt(path string) (worldReceipt, error) {
	var manifest worldReceipt
	data, err := os.ReadFile(path)
	if err != nil {
		return manifest, err
	}
	if err := json.Unmarshal(data, &manifest); err != nil {
		return manifest, err
	}
	if len(manifest.Archives)+len(manifest.Overlays) == 0 {
		return manifest, fmt.Errorf("no World sets in %s", path)
	}
	for name, hash := range manifest.Archives {
		if !validSetupHash(hash.Original) || !validSetupHash(hash.Patched) || hash.Original == hash.Patched {
			return manifest, fmt.Errorf("invalid World archive checksums for %s", name)
		}
		if !filepath.IsLocal(name) || filepath.Base(name) != name || !strings.HasPrefix(name, "SimCity") || !strings.HasSuffix(name, ".package") {
			return manifest, fmt.Errorf("unexpected World archive name %q", name)
		}
	}
	for name, hash := range manifest.Overlays {
		if !validSetupHash(hash) {
			return manifest, fmt.Errorf("invalid World overlay checksum for %s", name)
		}
		if worldPackages[name] == "" {
			return manifest, fmt.Errorf("unknown World set %q", name)
		}
	}
	return manifest, nil
}

func validSetupHash(hash string) bool {
	_, err := hex.DecodeString(hash)
	return len(hash) == 2*sha256.Size && err == nil && hash == strings.ToLower(hash)
}

func (m worldReceipt) installed(data string) bool {
	for name, hash := range m.Overlays {
		if current, _ := setupHash(filepath.Join(data, worldPackages[name])); current != hash {
			return false
		}
	}
	for name, hash := range m.Archives {
		path := filepath.Join(data, name)
		current, _ := setupHash(path)
		backup, _ := setupHash(path + worldBackup)
		if current != hash.Patched || backup != hash.Original {
			return false
		}
	}
	return true
}

type hdChange struct {
	preflight func(context.Context) error
	apply     func() error
}

func (m worldReceipt) sets() []string {
	names := slices.Sorted(maps.Keys(m.Overlays))
	if len(m.Archives) > 0 {
		names = append(names, "conflicts")
	}
	return names
}

func (m worldReceipt) selectSets(selected map[string]bool, keep bool) worldReceipt {
	result := worldReceipt{Overlays: map[string]string{}, Archives: map[string]archiveReceipt{}}
	for name, hash := range m.Overlays {
		if selected[name] == keep {
			result.Overlays[name] = hash
		}
	}
	if selected["conflicts"] == keep {
		maps.Copy(result.Archives, m.Archives)
	}
	return result
}

func writeWorldReceipt(path string, manifest worldReceipt) error {
	data, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return err
	}
	return writeSetupBytes(path, append(data, '\n'))
}

func (h *setupHD) planWorld(ctx context.Context, wanted, installed map[string]bool, prepared string, explicitSets bool) (hdChange, error) {
	receipt := filepath.Join(h.data, worldReceiptName)
	old, err := readWorldReceipt(receipt)
	registered := err == nil
	if !registered && !errors.Is(err, os.ErrNotExist) {
		return hdChange{}, err
	}

	if !registered && installed["world"] {
		if prepared == "" {
			if len(wanted) > 0 && (!explicitSets || slices.Equal(slices.Sorted(maps.Keys(wanted)), installedWorldSets(installed))) {
				return hdChange{}, nil
			}
			return hdChange{}, setupFieldError{"world-build", errors.New("To change a manually installed world mod, use install-world.py with the original build folder.")}
		}
		manifest, err := readWorldReceipt(filepath.Join(prepared, "install.json"))
		if err != nil {
			return hdChange{}, setupFieldError{"world-build", err}
		}
		present := make(map[string]bool)
		for _, name := range installedWorldSets(installed) {
			present[name] = true
		}
		old = manifest.selectSets(present, true)
		if len(old.sets()) != len(present) {
			return hdChange{}, setupFieldError{"world-build", errors.New("The supplied build does not cover all installed world texture sets.")}
		}
	}

	desired := old.selectSets(wanted, true)
	removed := old.selectSets(wanted, false)
	if registered {
		owned := make(map[string]bool)
		for _, name := range old.sets() {
			owned[name] = true
		}
		for _, name := range installedWorldSets(installed) {
			if !owned[name] && !wanted[name] {
				return hdChange{}, errors.New("A world texture set was installed manually. Use install-world.py with its original build folder to remove it.")
			}
		}
	}
	var installArgs []string
	if len(wanted) > 0 && (prepared != "" || len(desired.sets()) != len(wanted) || !desired.installed(h.data)) {
		installFolder := prepared
		if installFolder == "" {
			installFolder, err = h.prepareBuild(ctx, "world", slices.Sorted(maps.Keys(wanted))...)
			if err != nil {
				return hdChange{}, err
			}
		}
		incoming, err := readWorldReceipt(filepath.Join(installFolder, "install.json"))
		if err != nil {
			return hdChange{}, err
		}
		desired = incoming.selectSets(wanted, true)
		if len(desired.sets()) == 0 {
			return hdChange{}, errors.New("The build has none of the selected world texture sets.")
		}
		installArgs = []string{"install", "--game", h.game, "--build", installFolder, "--sets"}
		installArgs = append(installArgs, desired.sets()...)
		for name, hash := range desired.Overlays {
			if previous, ok := old.Overlays[name]; ok && previous != hash {
				return hdChange{}, errors.New("Remove the installed world texture set before replacing it with a different build.")
			}
		}
		if len(old.Archives) > 0 && len(desired.Archives) > 0 && !maps.Equal(old.Archives, desired.Archives) {
			return hdChange{}, errors.New("Remove the installed shared world textures before replacing them with a different build.")
		}
		// A build may omit a selected set when it contains no supported resources.
		// Keep any already-installed selected set that the new build omits.
		maps.Copy(desired.Overlays, old.selectSets(wanted, true).Overlays)
		if wanted["conflicts"] && len(desired.Archives) == 0 {
			maps.Copy(desired.Archives, old.Archives)
		}
	}

	var removeArgs []string
	if len(removed.sets()) > 0 {
		folder := filepath.Join(h.scratch, "world-receipt")
		if err := writeWorldReceipt(filepath.Join(folder, "install.json"), removed); err != nil {
			return hdChange{}, err
		}
		removeArgs = []string{"uninstall", "--game", h.game, "--build", folder}
	}
	if len(removeArgs)+len(installArgs) == 0 {
		return hdChange{}, nil
	}

	if err := h.runtime.prepare(ctx); err != nil {
		return hdChange{}, err
	}
	pending := old.selectSets(wanted, true)
	maps.Copy(pending.Overlays, removed.Overlays)
	maps.Copy(pending.Overlays, desired.Overlays)
	maps.Copy(pending.Archives, removed.Archives)
	maps.Copy(pending.Archives, desired.Archives)
	return hdChange{
		preflight: func(ctx context.Context) error {
			for _, args := range [][]string{removeArgs, installArgs} {
				if len(args) > 0 {
					if err := h.runtime.script(ctx, "install-world.py", append(slices.Clone(args), "--validate")...); err != nil {
						return err
					}
				}
			}
			return nil
		},
		apply: func() error {
			// Record both sides of the change before writing game files so a retry can verify them.
			if err := writeWorldReceipt(receipt, pending); err != nil {
				return err
			}
			if len(removeArgs) > 0 {
				h.runtime.step("Removing world textures…")
				if err := h.runtime.script(context.Background(), "install-world.py", removeArgs...); err != nil {
					return err
				}
			}
			if len(installArgs) > 0 {
				h.runtime.step("Installing world textures…")
				if err := h.runtime.script(context.Background(), "install-world.py", installArgs...); err != nil {
					return err
				}
			}
			if len(desired.sets()) == 0 {
				return os.Remove(receipt)
			}
			return writeWorldReceipt(receipt, desired)
		},
	}, nil
}

func installedWorldSets(installed map[string]bool) []string {
	var names []string
	for _, name := range worldSets {
		if installed["world-"+name] {
			names = append(names, name)
		}
	}
	return names
}

func verifyInterface(path string) error {
	manifest, err := hdSource.ReadFile("ui-hd/ui-manifest.json")
	if err != nil {
		return err
	}
	var rows []struct {
		Kind, Group, Instance uint32
	}
	if err := json.Unmarshal(manifest, &rows); err != nil {
		return err
	}
	expected := make(map[resourceID]bool)
	for _, row := range rows {
		expected[resourceID{row.Kind, row.Group, row.Instance}] = true
	}
	var unexpected bool
	_, err = readPackage(path, func(id resourceID) bool {
		if !expected[id] {
			unexpected = true
		}
		delete(expected, id)
		return false
	})
	if err != nil {
		return err
	}
	if unexpected || len(expected) != 0 {
		return fmt.Errorf("incomplete interface texture package: %s", path)
	}
	return nil
}

func (h *setupHD) planUI(ctx context.Context, enabled, present bool, prepared string) (hdChange, error) {
	target := filepath.Join(h.data, uiPackage)
	receipt := filepath.Join(h.data, ".simcity-2013-ui.sha256")
	if !enabled && !present {
		return hdChange{}, nil
	}
	var current string
	if present {
		digest, err := setupHash(target)
		if err != nil {
			return hdChange{}, err
		}
		current = digest
		expected, err := os.ReadFile(receipt)
		switch {
		case err == nil && strings.TrimSpace(string(expected)) != current:
			return hdChange{}, fmt.Errorf("the installed interface package differs from its receipt: %s", target)
		case errors.Is(err, os.ErrNotExist):
			if err := verifyInterface(target); err != nil {
				return hdChange{}, err
			}
		case err != nil:
			return hdChange{}, err
		}
	}
	if enabled && present && prepared == "" {
		return hdChange{}, nil
	}
	if !enabled {
		return hdChange{apply: func() error {
			h.runtime.step("Removing interface textures…")
			if err := requireClosed(); err != nil {
				return err
			}
			if actual, err := setupHash(target); err != nil || actual != current {
				return fmt.Errorf("the interface package changed before removal: %s", target)
			}
			if err := os.Remove(target); err != nil {
				return err
			}
			if err := os.Remove(receipt); err != nil && !errors.Is(err, os.ErrNotExist) {
				return err
			}
			return nil
		}}, nil
	}

	source := filepath.Join(prepared, uiPackage)
	if prepared == "" {
		var err error
		source, err = h.prepareBuild(ctx, "ui")
		if err != nil {
			return hdChange{}, err
		}
	}
	if err := verifyInterface(source); err != nil {
		return hdChange{}, err
	}
	expected, err := setupHash(source)
	if err != nil {
		return hdChange{}, err
	}
	if present && current != expected {
		return hdChange{}, errors.New("The prepared interface package differs from the installed package. Remove the installed interface component before replacing it.")
	}
	return hdChange{apply: func() error {
		h.runtime.step("Installing interface textures…")
		if err := requireClosed(); err != nil {
			return err
		}
		if present {
			return writeSetupBytes(receipt, []byte(expected+"\n"))
		}
		stage, err := os.MkdirTemp(h.data, ".setup-ui-")
		if err != nil {
			return err
		}
		defer os.RemoveAll(stage)
		staged := filepath.Join(stage, uiPackage)
		if err := copySetupFile(source, staged); err != nil {
			return err
		}
		if actual, err := setupHash(staged); err != nil || actual != expected {
			return fmt.Errorf("the interface package changed while copying: %s", source)
		}
		if err := os.Link(staged, target); err != nil {
			return err
		}
		return writeSetupBytes(receipt, []byte(expected+"\n"))
	}}, nil
}
