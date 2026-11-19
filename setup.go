package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

type setupEvent struct {
	Type     string         `json:"type"`
	Text     string         `json:"text,omitempty"`
	Field    string         `json:"field,omitempty"`
	Path     string         `json:"path,omitempty"`
	Value    int            `json:"value,omitempty"`
	Total    int            `json:"total,omitempty"`
	Settings *setupSettings `json:"settings,omitempty"`
}

type setupSettings struct {
	Options map[string]bool `json:"options"`
}

type setupFieldError struct {
	field string
	error
}

func runSetup(args []string) error {
	output := json.NewEncoder(os.Stdout)
	err := setupCommand(args, output.Encode)
	if errors.Is(err, context.Canceled) {
		return output.Encode(setupEvent{Type: "stopped"})
	}
	if err == nil {
		return nil
	}
	event := setupEvent{Type: "error", Text: err.Error()}
	var fieldError setupFieldError
	if errors.As(err, &fieldError) {
		event.Field = fieldError.field
	}
	return errors.Join(err, output.Encode(event))
}

func setupCommand(args []string, emit func(any) error) error {
	if len(args) == 0 {
		return errors.New("provide a setup command")
	}
	command := args[0]
	switch command {
	case "import-textures", "export-textures", "list-textures":
		return setupTextureTransfer(command, args[1:], emit)
	case "inspect", "install", "configure", "remove":
	default:
		return fmt.Errorf("unknown setup command %q", command)
	}
	flags := flag.NewFlagSet("setup "+command, flag.ContinueOnError)
	game := flags.String("game", "", "SimCity installation folder")
	cache := flags.String("cache", "", "texture cache folder")
	uiBuild := flags.String("ui-build", "", "folder with the prepared UHD interface package")
	worldBuild := flags.String("world-build", "", "folder with the prepared UHD World build")
	cleanup := flags.Bool("cleanup", true, "install SimCity Cleanup")
	ui := flags.Bool("ui", false, "install UHD interface textures")
	world := flags.Bool("world", false, "install UHD world textures")
	cleanupFlags := make(map[string]*bool)
	for _, part := range cleanupParts {
		cleanupFlags[part.id] = flags.Bool(part.id, true, "include this Cleanup option")
	}
	worldFlags := make(map[string]*bool)
	for _, name := range worldSets {
		worldFlags[name] = flags.Bool("world-"+name, true, "include this world texture set")
	}
	interactive := flags.Bool("interactive", false, "pause preparations when the control pipe closes")
	if err := flags.Parse(args[1:]); err != nil {
		return err
	}
	if flags.NArg() != 0 {
		return fmt.Errorf("unexpected argument %q", flags.Arg(0))
	}
	explicitWorldSets := false
	flags.Visit(func(f *flag.Flag) {
		name, prefixed := strings.CutPrefix(f.Name, "world-")
		if prefixed && worldFlags[name] != nil {
			explicitWorldSets = true
		}
	})
	if command == "inspect" && *game == "" {
		*game = findGame()
		if *game == "" {
			return nil
		}
		if err := emit(setupEvent{Type: "field", Field: "game", Path: *game}); err != nil {
			return err
		}
	}
	if !filepath.IsAbs(*game) || !regularFile(filepath.Join(*game, "SimCityData", "SimCity_App.package")) {
		return setupFieldError{"game", errors.New("Choose the SimCity installation folder containing SimCityData and its original game archives.")}
	}
	gamePath, err := filepath.EvalSymlinks(*game)
	if err != nil {
		return setupFieldError{"game", err}
	}
	data := filepath.Join(gamePath, "SimCityData")
	installed := detectComponents(data)
	report := func() error {
		for _, enabled := range installed {
			if enabled {
				return emit(setupEvent{Type: "installed", Settings: &setupSettings{Options: installed}})
			}
		}
		if command == "inspect" {
			return nil
		}
		return emit(setupEvent{Type: "removed"})
	}
	if command == "inspect" {
		return report()
	}
	if command == "remove" {
		*cleanup, *ui, *world = false, false, false
	}
	wantedCleanup := make(map[string]bool)
	for name, selected := range cleanupFlags {
		if *cleanup && *selected {
			wantedCleanup[name] = true
		}
	}
	wantedWorld := make(map[string]bool)
	for name, selected := range worldFlags {
		if *world && *selected {
			wantedWorld[name] = true
		}
	}
	if command == "install" && len(wantedCleanup) == 0 && !*ui && len(wantedWorld) == 0 {
		return errors.New("Select at least one component to install.")
	}
	if err := requireClosed(); err != nil {
		return err
	}
	unlock, err := lockGame(data)
	if err != nil {
		return err
	}
	defer unlock()
	installed = detectComponents(data)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if *interactive {
		go func() {
			_, _ = io.Copy(io.Discard, os.Stdin)
			cancel()
		}()
	}

	_ = emit(setupEvent{Type: "overall", Total: 2})
	var packages map[string][]byte
	var keep map[string]bool
	removeCleanup := func(name string) bool { return !keep[name] }
	if len(wantedCleanup) > 0 || installed["cleanup"] {
		_ = emit(setupEvent{Type: "step", Text: "Preparing SimCity Cleanup…"})
		packages, keep, err = prepareCleanup(data, wantedCleanup, installed)
		if err != nil {
			return setupFieldError{"game", fmt.Errorf("Check the game archives for the selected Cleanup options. Hiding Cities of Tomorrow buildings requires the expansion.\n\n%w", err)}
		}
		if _, err := planChanges(data, packages, removeCleanup); err != nil {
			return err
		}
	}
	var changes [2]hdChange
	if *ui || len(wantedWorld) > 0 || installed["ui"] || installed["world"] || regularFile(filepath.Join(data, worldReceiptName)) {
		*cache, err = setupCachePath(*cache, gamePath)
		if err != nil {
			return setupFieldError{"cache", err}
		}
		for _, field := range []struct{ id, path string }{{"ui-build", *uiBuild}, {"world-build", *worldBuild}} {
			if field.path != "" && (!filepath.IsAbs(field.path) || insideGame(gamePath, field.path)) {
				return setupFieldError{field.id, errors.New("Choose an absolute build folder outside the game installation.")}
			}
		}
		unlockCache, err := lockSetupPath(filepath.Join(*cache, ".setup.lock"))
		if err != nil {
			return err
		}
		defer unlockCache()
		scratch, err := os.MkdirTemp(*cache, ".setup-build-")
		if err != nil {
			return err
		}
		defer os.RemoveAll(scratch)
		hd := setupHD{game: gamePath, data: data, cache: *cache, scratch: scratch,
			runtime: setupRuntime{dependencies: filepath.Join(*cache, "SetupDependencies"), scripts: filepath.Join(scratch, "scripts"), emit: emit}}
		changes[0], err = hd.planWorld(ctx, wantedWorld, installed, *worldBuild, explicitWorldSets)
		if err == nil {
			changes[1], err = hd.planUI(ctx, *ui, installed["ui"], *uiBuild)
		}
		if err != nil {
			return err
		}
		for _, change := range changes {
			if change.preflight != nil {
				if err := change.preflight(ctx); err != nil {
					return err
				}
			}
		}
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := requireClosed(); err != nil {
		return err
	}
	_ = emit(setupEvent{Type: "overall", Value: 1, Total: 2})
	// Once writes start, finish each component before reacting to the window closing.
	for _, change := range changes {
		if change.apply != nil {
			if err := change.apply(); err != nil {
				return err
			}
		}
	}
	if packages != nil {
		_ = emit(setupEvent{Type: "step", Text: "Applying SimCity Cleanup selection…"})
		if err := applyCleanup(data, packages, removeCleanup, os.Stderr); err != nil {
			return err
		}
	}
	installed = detectComponents(data)
	_ = emit(setupEvent{Type: "overall", Value: 2, Total: 2})
	return report()
}

func insideGame(game, candidate string) bool {
	path, err := filepath.EvalSymlinks(candidate)
	if err != nil {
		path = filepath.Clean(candidate)
	}
	relative, err := filepath.Rel(game, path)
	return err == nil && relative != ".." && !strings.HasPrefix(relative, ".."+string(filepath.Separator))
}

func setupCachePath(cache, game string) (string, error) {
	if cache == "" {
		base := os.Getenv("SETUP_EXE_DIR")
		if base == "" {
			exe, err := os.Executable()
			if err != nil {
				return "", err
			}
			base = filepath.Dir(exe)
		}
		cache = filepath.Join(base, "SimCity2013Cache")
	}
	if !filepath.IsAbs(cache) || insideGame(game, cache) {
		return "", errors.New("Choose an absolute texture cache path outside the game installation.")
	}
	if err := os.MkdirAll(cache, 0755); err != nil {
		return "", err
	}
	cache, err := filepath.EvalSymlinks(cache)
	if err != nil {
		return "", err
	}
	if insideGame(game, cache) {
		return "", errors.New("Choose a texture cache outside the game installation.")
	}
	return cache, nil
}
