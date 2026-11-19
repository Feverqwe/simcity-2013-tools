//go:build darwin || linux

package main

import (
	"fmt"
	"os"
	"path/filepath"
	"syscall"
)

func lockGame(dataDir string) (func(), error) {
	return lockSetupPath(filepath.Join(dataDir, ".simcity-cleanup.lock"))
}

func lockSetupPath(name string) (func(), error) {
	file, err := os.OpenFile(name, os.O_CREATE|os.O_RDWR|syscall.O_NOFOLLOW, 0600)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(file.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		_ = file.Close()
		return nil, fmt.Errorf("lock SimCity setup path %s: %w", name, err)
	}
	return func() { _ = file.Close() }, nil
}
