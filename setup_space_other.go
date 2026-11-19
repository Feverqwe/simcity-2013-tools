//go:build !windows && !darwin && !linux

package main

import "fmt"

func lookupSetupVolume(path string) (setupVolume, error) {
	return setupVolume{}, fmt.Errorf("disk space lookup is unavailable on this platform: %s", path)
}

func lockGame(path string) (func(), error) {
	return lockSetupPath(path)
}

func lockSetupPath(path string) (func(), error) {
	return nil, fmt.Errorf("setup locking is unavailable on this platform: %s", path)
}
