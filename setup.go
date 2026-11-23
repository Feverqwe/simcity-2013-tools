package main

import (
	"bufio"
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
		cleanupFlags[part.id] = flags.Bool(part.id, part.id != "cleanup-expansion", "include this Cleanup option")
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
	if !filepath.IsAbs(*game) {
		return setupFieldError{"game", errors.New("Choose the SimCity installation folder containing SimCityData and its original game archives.")}
	}
	gamePath, err := filepath.EvalSymlinks(*game)
	if err != nil {
		return setupFieldError{"game", err}
	}
	data := filepath.Join(gamePath, "SimCityData")
	if info, err := os.Stat(data); err != nil || !info.IsDir() {
		return setupFieldError{"game", errors.New("Choose the SimCity installation folder containing SimCityData and its original game archives.")}
	}
	// Inspection normally only reads the installation. An interrupted write needs the game lock.
	active, err := setupPending(data)
	if err != nil {
		return err
	}
	if command != "inspect" || active {
		if err := requireClosed(); err != nil {
			return err
		}
		unlock, err := lockGame(data)
		if err != nil {
			return err
		}
		defer unlock()
		if err := recoverSetup(data); err != nil {
			return err
		}
	}
	if !regularFile(filepath.Join(data, "SimCity_App.package")) {
		return setupFieldError{"game", errors.New("Choose the SimCity installation folder containing SimCityData and its original game archives.")}
	}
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
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var waitForRetry func() error
	if *interactive {
		waitForRetry = setupRetryControl(ctx, cancel, os.Stdin)
	}

	_ = emit(setupEvent{Type: "overall", Total: 2})
	var cleanupChanges []setupFileChange
	if len(wantedCleanup) > 0 || installed["cleanup"] {
		_ = emit(setupEvent{Type: "step", Text: "Preparing SimCity Cleanup…"})
		packages, keep, err := prepareCleanup(data, wantedCleanup, installed)
		if err != nil {
			return setupFieldError{"game", fmt.Errorf("Check the game archives for the selected Cleanup options. Hiding Cities of Tomorrow buildings requires the expansion.\n\n%w", err)}
		}
		cleanupChanges, err = planCleanupChanges(data, packages, func(name string) bool { return !keep[name] })
		if err != nil {
			return err
		}
	}
	var changes []setupFileChange
	if *ui || len(wantedWorld) > 0 || installed["ui"] || installed["world"] || regularFile(filepath.Join(data, worldReceiptName)) {
		for _, field := range []struct{ id, path string }{{"ui-build", *uiBuild}, {"world-build", *worldBuild}} {
			if field.path != "" && (!filepath.IsAbs(field.path) || insideGame(gamePath, field.path)) {
				return setupFieldError{field.id, errors.New("Choose an absolute build folder outside the game installation.")}
			}
		}
		hd := setupHD{data: data, game: gamePath, cacheOption: *cache,
			runtime: setupRuntime{emit: emit, waitForRetry: waitForRetry}}
		defer hd.closeCache()
		plans := []func() ([]setupFileChange, error){
			func() ([]setupFileChange, error) {
				return hd.planWorld(ctx, wantedWorld, installed, *worldBuild, explicitWorldSets)
			},
			func() ([]setupFileChange, error) {
				return hd.planUI(ctx, *ui, installed["ui"], *uiBuild)
			},
		}
		for i, plan := range plans {
			files, err := plan()
			if errors.Is(err, errSetupBuildNeeded) {
				continue
			}
			if err != nil {
				return err
			}
			changes = append(changes, files...)
			plans[i] = nil
		}
		known := append(append([]setupFileChange(nil), changes...), cleanupChanges...)
		if err := hd.generateBuilds(ctx, known); err != nil {
			return err
		}
		for _, plan := range plans {
			if plan != nil {
				files, err := plan()
				if err != nil {
					return err
				}
				changes = append(changes, files...)
			}
		}
	}
	changes = append(changes, cleanupChanges...)
	if err := ctx.Err(); err != nil {
		return err
	}
	_ = emit(setupEvent{Type: "overall", Value: 1, Total: 2})
	_ = emit(setupEvent{Type: "step", Text: "Staging and applying game packages…"})
	if err := applySetupFiles(ctx, data, changes); err != nil {
		return err
	}
	installed = detectComponents(data)
	_ = emit(setupEvent{Type: "overall", Value: 2, Total: 2})
	return report()
}

// Keep reading during preparation so EOF can cancel an active download or build.
func setupRetryControl(ctx context.Context, cancel context.CancelFunc, input io.Reader) func() error {
	retry := make(chan struct{}, 1)
	go func() {
		defer cancel()
		scanner := bufio.NewScanner(input)
		for scanner.Scan() {
			if strings.TrimSpace(scanner.Text()) == "retry" {
				select {
				case retry <- struct{}{}:
				default:
				}
			}
		}
	}()
	return func() error {
		select {
		case <-ctx.Done():
		case <-retry:
		}
		return ctx.Err()
	}
}

func insideGame(game, candidate string) bool {
	path, err := filepath.EvalSymlinks(candidate)
	if err != nil {
		path = filepath.Clean(candidate)
	}
	relative, err := filepath.Rel(game, path)
	return err == nil && relative != ".." && !strings.HasPrefix(relative, ".."+string(filepath.Separator))
}

func setupCacheLocation(cache string) (string, error) {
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
	return cache, nil
}

func setupCachePath(cache, game string) (string, error) {
	cache, err := setupCacheLocation(cache)
	if err != nil {
		return "", err
	}
	if !filepath.IsAbs(cache) || insideGame(game, cache) {
		return "", errors.New("Choose an absolute texture cache path outside the game installation.")
	}
	if err := os.MkdirAll(cache, 0755); err != nil {
		return "", err
	}
	cache, err = filepath.EvalSymlinks(cache)
	if err != nil {
		return "", err
	}
	if insideGame(game, cache) {
		return "", errors.New("Choose a texture cache outside the game installation.")
	}
	return cache, nil
}

type setupContextReader struct {
	ctx context.Context
	io.Reader
}

func (r setupContextReader) Read(data []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.Reader.Read(data)
}
