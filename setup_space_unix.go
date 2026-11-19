//go:build darwin || linux

package main

import (
	"fmt"
	"syscall"
)

func lookupSetupVolume(path string) (setupVolume, error) {
	path, err := setupSpaceDirectory(path)
	if err != nil {
		return setupVolume{}, err
	}
	var info syscall.Statfs_t
	if err := syscall.Statfs(path, &info); err != nil {
		return setupVolume{}, err
	}
	return setupVolume{
		id: fmt.Sprint(info.Fsid), name: path,
		free: uint64(info.Bavail) * uint64(info.Bsize),
	}, nil
}
