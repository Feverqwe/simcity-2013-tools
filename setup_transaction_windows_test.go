package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

func TestSetupRollsBackEarlierComponentsAfterSharingViolation(t *testing.T) {
	data := t.TempDir()
	world := worldPackages["decals"]
	ui := uiPackage
	cleanup := startupMod
	originals := map[string]string{world: "world", ui: "interface", cleanup: "cleanup"}
	hashes := make(map[string]string)
	for name, original := range originals {
		path := filepath.Join(data, name)
		if err := os.WriteFile(path, []byte(original), 0600); err != nil {
			t.Fatal(err)
		}
		digest, err := setupHash(path)
		if err != nil {
			t.Fatal(err)
		}
		hashes[name] = digest
	}
	unlock, err := lockGame(data)
	if err != nil {
		t.Fatal(err)
	}
	defer unlock()
	locked, err := syscall.UTF16PtrFromString(filepath.Join(data, cleanup))
	if err != nil {
		t.Fatal(err)
	}
	// Permit the validation reads and deny the final component's rename.
	handle, err := syscall.CreateFile(locked, syscall.GENERIC_READ, syscall.FILE_SHARE_READ,
		nil, syscall.OPEN_EXISTING, syscall.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer syscall.CloseHandle(handle)

	err = applySetupFiles(context.Background(), data, []setupFileChange{
		setupBytesChange(world, hashes[world], []byte("updated World")),
		setupRemoval(ui, hashes[ui]),
		setupRemoval(cleanup, hashes[cleanup]),
	})
	var rename *os.LinkError
	if !errors.As(err, &rename) || rename.Old != filepath.Join(data, cleanup) {
		t.Fatalf("expected the Cleanup rename to fail after updating World and Interface, got %v", err)
	}
	for name, digest := range hashes {
		if err := checkSetupState(filepath.Join(data, name), digest); err != nil {
			t.Fatal(err)
		}
	}
	if pending, err := setupPending(data); pending || err != nil {
		t.Fatalf("rollback left a pending transaction: %v, %v", pending, err)
	}
}
