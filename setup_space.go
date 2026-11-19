package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const setupMiB = uint64(1 << 20)

type setupSpaceRequest struct {
	path, purpose string
	size          uint64
}

type setupVolume struct {
	id, name string
	free     uint64
}

func setupSpaceDirectory(path string) (string, error) {
	for {
		info, err := os.Stat(path)
		if err == nil {
			if !info.IsDir() {
				return "", fmt.Errorf("not a directory: %s", path)
			}
			return filepath.EvalSymlinks(path)
		}
		parent := filepath.Dir(path)
		if !errors.Is(err, os.ErrNotExist) || parent == path {
			return "", err
		}
		path = parent
	}
}

func checkSetupSpace(requests ...setupSpaceRequest) error {
	return checkSetupVolumes(lookupSetupVolume, requests)
}

func checkSetupVolumes(lookup func(string) (setupVolume, error), requests []setupSpaceRequest) error {
	type reservation struct {
		setupVolume
		needed   uint64
		purposes []string
	}
	byVolume := make(map[string]*reservation)
	var volumes []*reservation
	for _, request := range requests {
		if request.size == 0 {
			continue
		}
		volume, err := lookup(request.path)
		if err != nil {
			return fmt.Errorf("check free space for %s: %w", request.purpose, err)
		}
		group := byVolume[volume.id]
		if group == nil {
			group = &reservation{setupVolume: volume}
			byVolume[volume.id] = group
			volumes = append(volumes, group)
		}
		group.free = min(group.free, volume.free)
		group.needed += request.size
		group.purposes = append(group.purposes, request.purpose)
	}
	for _, group := range volumes {
		if group.needed > group.free {
			return fmt.Errorf("not enough free space on %s for %s (need %d MiB, available %d MiB)",
				group.name, strings.Join(group.purposes, ", "), (group.needed+setupMiB-1)/setupMiB, group.free/setupMiB)
		}
	}
	return nil
}
