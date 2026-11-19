//go:build !windows

package main

import (
	"os"
	"os/exec"
)

func requireClosed() error { return nil }

func findGame() string { return "" }

func backgroundProcess(*exec.Cmd) {}

func publishTextureArchive(source, target string) error { return os.Link(source, target) }
