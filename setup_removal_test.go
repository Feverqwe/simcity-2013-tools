package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestSetupRemovesOwnedWorldAndPreservesUnownedPackage(t *testing.T) {
	root := t.TempDir()
	game := filepath.Join(root, "game")
	data := filepath.Join(game, "SimCityData")
	prepared := filepath.Join(root, "prepared")
	for _, dir := range []string{data, prepared} {
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	write := func(path string, content []byte) {
		t.Helper()
		if err := os.WriteFile(path, content, 0600); err != nil {
			t.Fatal(err)
		}
	}
	assetHash := func(path string) string {
		t.Helper()
		hash, err := setupHash(path)
		if err != nil {
			t.Fatal(err)
		}
		return hash
	}
	write(filepath.Join(data, "SimCity_App.package"), []byte("game folder marker"))
	archiveName := "SimCity_Graphics.package"
	archive := filepath.Join(data, archiveName)
	patched := filepath.Join(prepared, archiveName)
	decals := worldPackages["decals"]
	write(archive, []byte("original Graphics archive"))
	write(patched, []byte("patched Graphics archive"))
	write(filepath.Join(prepared, decals), []byte("prepared decals package"))
	originalHash := assetHash(archive)
	manifest, err := json.Marshal(worldReceipt{
		Overlays: map[string]string{"decals": assetHash(filepath.Join(prepared, decals))},
		Archives: map[string]archiveReceipt{archiveName: {Original: originalHash, Patched: assetHash(patched)}},
	})
	if err != nil {
		t.Fatal(err)
	}
	write(filepath.Join(prepared, "install.json"), manifest)
	cache := filepath.Join(root, "cache-is-a-file")
	write(cache, []byte("unavailable cache"))
	run := func(command string, flags ...string) setupEvent {
		t.Helper()
		var last setupEvent
		args := append([]string{command, "-game", game, "-cache", cache}, flags...)
		if err := setupCommand(args, func(value any) error {
			last = value.(setupEvent)
			return nil
		}); err != nil {
			t.Fatalf("%s: %v", command, err)
		}
		return last
	}

	installed := run("install", "-cleanup=false", "-world=true", "-world-build", prepared)
	if !installed.Settings.Options["world-decals"] || !installed.Settings.Options["world-conflicts"] {
		t.Fatalf("expected both prepared World sets in the installed selection: %+v", installed)
	}
	unowned := filepath.Join(data, worldPackages["rw4"])
	write(unowned, []byte("unrelated package under a reserved name"))
	unownedHash := assetHash(unowned)
	if err := os.RemoveAll(prepared); err != nil {
		t.Fatal(err)
	}
	if result := run("remove", "-world-build", prepared); result.Type != "removed" {
		t.Fatalf("expected removal with the original build unavailable: %+v", result)
	}
	if assetHash(archive) != originalHash || assetHash(unowned) != unownedHash {
		t.Fatal("removal changed an unrelated file or failed to restore the original archive")
	}
	for _, path := range []string{archive + worldBackup, filepath.Join(data, decals)} {
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Fatalf("expected %s to be removed: %v", path, err)
		}
	}
}
