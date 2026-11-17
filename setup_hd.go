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
	"strings"
)

const uiPackage = "000_Codex_UI_IllustrationJaNai.package"
const worldBackup = ".before-world-hd.bak"

var worldPackages = map[string]string{
	"rw4": "000_Codex_World_RW4.package", "l8": "000_Codex_World_L8.package",
	"decals": "000_Codex_World_Decals.package", "raster": "000_Codex_World_Raster.package",
	"cubemaps": "000_Codex_World_Cubemaps.package",
}

type worldReceipt struct {
	Overlays map[string]string         `json:"overlays"`
	Archives map[string]archiveReceipt `json:"archives"`
}

type archiveReceipt struct {
	Original string `json:"original"`
	Patched  string `json:"patched"`
}

type setupHD struct {
	game, data, cache, scratch, device string
	inputKey, inputs                   string
	archives                           []sourceArchive
	runtime                            setupRuntime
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
	cleanup := false
	for _, name := range []string{startupMod, ep1BindingsMod, sponsoredMod, buildingInfoMod,
		thoughtBubbleMod, "000_Codex_EP1_Menu_Test.package", "000_Codex_EP1_No_Balloons.package",
		"000_Codex_EP1_Unbind_Test.package", filepath.Join("Locale", "ru-ru", "000_Codex_EP1_Russian_Thoughts.package")} {
		cleanup = cleanup || regularFile(filepath.Join(data, name))
	}
	world := false
	for _, name := range worldPackages {
		world = world || regularFile(filepath.Join(data, name))
	}
	backups, _ := filepath.Glob(filepath.Join(data, "*"+worldBackup))
	return map[string]bool{"cleanup": cleanup, "ui": regularFile(filepath.Join(data, uiPackage)), "world": world || len(backups) != 0}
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

func (h *setupHD) prepareBuild(ctx context.Context, component string) (string, error) {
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
	if regularFile(marker) {
		return target, nil
	}
	if err := h.stageInputs(ctx); err != nil {
		return "", err
	}
	if err := h.runtime.prepare(ctx); err != nil {
		return "", err
	}
	h.runtime.step("Preparing UHD " + component + " textures from the cache…")
	args := []string{component, "--game", h.inputs, "--cache", h.cache, "--output", target,
		"--weights", filepath.Join(h.runtime.dependencies, modelZIP)}
	err := h.runtime.script(ctx, "build.py", append(args, "--cached-only")...)
	var commandError *exec.ExitError
	if errors.As(err, &commandError) && commandError.ExitCode() == 3 {
		device, err := h.runtime.prepareInference(ctx, h.device)
		if err != nil {
			return "", err
		}
		h.runtime.step("Upscaling UHD " + component + " textures…")
		return target, h.runtime.script(ctx, "build.py", append(args, "--device", device)...)
	}
	return target, err
}

func readWorldReceipt(path string) (worldReceipt, []byte, error) {
	var manifest worldReceipt
	data, err := os.ReadFile(path)
	if err != nil {
		return manifest, nil, err
	}
	if err := json.Unmarshal(data, &manifest); err != nil {
		return manifest, nil, err
	}
	if len(manifest.Archives)+len(manifest.Overlays) == 0 {
		return manifest, nil, fmt.Errorf("no World sets in %s", path)
	}
	for name, hash := range manifest.Archives {
		if !validSetupHash(hash.Original) || !validSetupHash(hash.Patched) || hash.Original == hash.Patched {
			return manifest, nil, fmt.Errorf("invalid World archive checksums for %s", name)
		}
		if !filepath.IsLocal(name) || filepath.Base(name) != name || !strings.HasPrefix(name, "SimCity") || !strings.HasSuffix(name, ".package") {
			return manifest, nil, fmt.Errorf("unexpected World archive name %q", name)
		}
	}
	for name, hash := range manifest.Overlays {
		if !validSetupHash(hash) {
			return manifest, nil, fmt.Errorf("invalid World overlay checksum for %s", name)
		}
		if worldPackages[name] == "" {
			return manifest, nil, fmt.Errorf("unknown World set %q", name)
		}
	}
	return manifest, data, nil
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

func (h *setupHD) planWorld(ctx context.Context, enabled, present bool, prepared string) (hdChange, error) {
	receipt := filepath.Join(h.data, ".simcity-2013-world.json")
	old, oldData, err := readWorldReceipt(receipt)
	registered := err == nil
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return hdChange{}, err
	}
	if !enabled && !present {
		return hdChange{}, nil
	}
	if enabled && present && prepared == "" && (!registered || old.installed(h.data)) {
		return hdChange{}, nil
	}
	mode := "install"
	folder := prepared
	var manifest []byte
	if !enabled {
		mode = "uninstall"
		if registered {
			folder = filepath.Join(h.scratch, "world-receipt")
			if err := writeSetupBytes(filepath.Join(folder, "install.json"), oldData); err != nil {
				return hdChange{}, err
			}
		} else if folder == "" {
			return hdChange{}, setupFieldError{"world-build", errors.New("Select the World build used for this installation so setup can verify and restore the archives.")}
		}
	} else if folder == "" {
		folder, err = h.prepareBuild(ctx, "world")
		if err != nil {
			return hdChange{}, err
		}
	}
	if enabled {
		incoming, data, err := readWorldReceipt(filepath.Join(folder, "install.json"))
		if err != nil {
			return hdChange{}, err
		}
		if registered && present && (!maps.Equal(old.Archives, incoming.Archives) || !maps.Equal(old.Overlays, incoming.Overlays)) {
			return hdChange{}, errors.New("The selected World build differs from the installed build. Remove the installed World component before replacing it.")
		}
		manifest = data
	}
	if err := h.runtime.prepare(ctx); err != nil {
		return hdChange{}, err
	}
	args := []string{mode, "--game", h.game, "--build", folder}
	return hdChange{
		preflight: func(ctx context.Context) error {
			err := h.runtime.script(ctx, "install-world.py", append(args, "--validate")...)
			if err != nil && prepared != "" && !errors.Is(err, context.Canceled) {
				return setupFieldError{"world-build", err}
			}
			return err
		},
		apply: func() error {
			if enabled {
				h.runtime.step("Installing UHD world textures…")
			} else {
				h.runtime.step("Removing UHD world textures…")
			}
			if enabled {
				if err := writeSetupBytes(receipt, manifest); err != nil {
					return err
				}
			}
			if err := h.runtime.script(context.Background(), "install-world.py", args...); err != nil {
				return err
			}
			if !enabled && registered {
				return os.Remove(receipt)
			}
			return nil
		},
	}, nil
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
		return fmt.Errorf("not a complete UHD interface package: %s", path)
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
			return hdChange{}, fmt.Errorf("the installed UHD interface package differs from its receipt: %s", target)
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
			h.runtime.step("Removing UHD interface textures…")
			if err := requireClosed(); err != nil {
				return err
			}
			if actual, err := setupHash(target); err != nil || actual != current {
				return fmt.Errorf("the UHD interface package changed before removal: %s", target)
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
		return hdChange{}, errors.New("The prepared UHD interface package differs from the installed package. Remove the installed interface component before replacing it.")
	}
	return hdChange{apply: func() error {
		h.runtime.step("Installing UHD interface textures…")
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
			return fmt.Errorf("the UHD interface package changed while copying: %s", source)
		}
		if err := os.Link(staged, target); err != nil {
			return err
		}
		return writeSetupBytes(receipt, []byte(expected+"\n"))
	}}, nil
}
