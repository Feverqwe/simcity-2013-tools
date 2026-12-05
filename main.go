package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
)

const property = 0x00b1b104
const ep1File = "SimCityDataEP1.package"
const sponsoredFile = "SimCity_DLC0.package"

var ep1LoaderID = resourceID{0x67771f5c, 0xa31e060f, 0x05afd67d}
var ep1ScriptLoad = regexp.MustCompile(`(?m)^simcity\.DynamicScriptLoader\.LoadScriptFromSrc\('[^'\r\n]+'\);[ \t]*\r?\n`)

const ep1BindingsMod = "000_Codex_EP1_Unbind.package"

var sponsoredIDs = []resourceID{
	{property, 0x53f0c900, 0xfb212a3c},                                     // Nissan
	{property, 0x56f0c900, 0x2ad521ba}, {property, 0x56f0c900, 0xd1c6c819}, // Crest
	{property, 0x56f0c900, 0xdae498c6}, {property, 0x56f0c900, 0xed2cd768},
	{property, 0x56f0c900, 0x51b708a9}, {property, 0x56f0c900, 0x3cfdeaba},
	{property, 0x56f0c900, 0x103bb38a}, {property, 0x56f0c900, 0x83559008},
	{property, 0x56f0c900, 0x59f58f96}, {property, 0x56f0c900, 0x83b7f016},
}

func buildExpansionCleanup(dataDir string) (map[string][]byte, error) {
	ep1, err := readPackage(filepath.Join(dataDir, ep1File), func(id resourceID) bool {
		return id == ep1LoaderID || (id.kind == property && id.group&0xffff == 0xc900)
	})
	if err != nil {
		return nil, fmt.Errorf("%s: %w", ep1File, err)
	}
	loader := ep1[ep1LoaderID]
	if len(ep1ScriptLoad.FindAllIndex(loader, -1)) != 12 ||
		!bytes.Contains(loader, []byte("simcity.DLC_EP1.kResourceIDDLC_EP1")) {
		return nil, fmt.Errorf("unsupported Cities of Tomorrow UI loader")
	}
	unbound := ep1ScriptLoad.ReplaceAll(loader, nil)
	delete(ep1, ep1LoaderID)

	menu := make(resources)
	for id, original := range ep1 {
		updated, err := withoutCategory(original)
		if err != nil {
			return nil, err
		}
		if len(updated) != len(original) {
			menu[id] = updated
		}
	}
	if len(menu) == 0 {
		return nil, fmt.Errorf("no Cities of Tomorrow menu entries found")
	}

	return map[string][]byte{
		expansionMenuMod: writePackage(menu),
		ep1BindingsMod:   writePackage(resources{ep1LoaderID: unbound}),
	}, nil
}

func buildSponsoredCleanup(dataDir string) ([]byte, error) {
	sponsored, err := readPackage(filepath.Join(dataDir, sponsoredFile), func(id resourceID) bool {
		for _, candidate := range sponsoredIDs {
			if id == candidate {
				return true
			}
		}
		return false
	})
	if err != nil {
		return nil, fmt.Errorf("%s: %w", sponsoredFile, err)
	}
	if len(sponsored) != len(sponsoredIDs) {
		return nil, fmt.Errorf("some sponsored building entries are missing")
	}
	for id, original := range sponsored {
		updated, err := withoutCategory(original)
		if err != nil || len(updated) == len(original) {
			return nil, fmt.Errorf("cannot hide sponsored entry %08x", id.instance)
		}
		sponsored[id] = updated
	}

	return writePackage(sponsored), nil
}

const startupMod = "000_Codex_Skip_Intro.package"
const legacyStartupHash = "af033cb4eae9ec6c43a59c3439499544c5de1e0dcd5743e8546231d3d5b1dbd3"
const legacyLogoHash = "37cc97ee766ade2d1690a855045977893275e5e60f2fbf0995ea8f1746abf5f3"
const sponsoredMod = "000_Codex_Sponsored_Buildings.package"
const legacySponsoredHash = "b8371e6c0cd36568328975bebbbb78090998ba03ac0dd7b5b63f62ef76307cda"

func planCleanupChanges(dataDir string, packages map[string][]byte, remove func(string) bool) ([]setupFileChange, error) {
	var changes []setupFileChange
	for _, name := range sortedNames(packages) {
		path := filepath.Join(dataDir, name)
		hash, err := setupFileState(path)
		if err != nil {
			return nil, err
		}
		desired := setupBytesChange(name, hash, packages[name])
		legacy := (name == sponsoredMod && hash == legacySponsoredHash) ||
			(name == startupMod && (hash == legacyStartupHash || hash == legacyLogoHash))
		if hash != "" && hash != desired.After && !legacy {
			return nil, fmt.Errorf("existing file differs from this mod: %s", path)
		}
		if remove(name) {
			if hash != "" {
				changes = append(changes, setupRemoval(name, hash))
			}
		} else if hash != desired.After {
			changes = append(changes, desired)
		}
	}
	if _, included := packages[ep1BindingsMod]; included {
		for _, legacy := range legacyExpansionPackages {
			hash, err := setupFileState(filepath.Join(dataDir, legacy.name))
			if err != nil {
				return nil, err
			}
			if hash == legacy.hash {
				changes = append(changes, setupRemoval(filepath.ToSlash(legacy.name), hash))
			}
		}
	}
	return changes, nil
}

func reportCleanupChanges(output io.Writer, changes []setupFileChange) {
	if len(changes) == 0 {
		fmt.Fprintln(output, "No changes needed.")
		return
	}
	for _, item := range changes {
		action := "Installed"
		if item.After == "" {
			action = "Removed"
		}
		fmt.Fprintf(output, "%s %s\n", action, item.Name)
	}
}

func sortedNames(packages map[string][]byte) []string {
	names := make([]string, 0, len(packages))
	for name := range packages {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

func run(args []string) error {
	if len(args) > 0 && args[0] == "setup" {
		return runSetup(args[1:])
	}
	flags := flag.NewFlagSet("simcity-2013-tools", flag.ContinueOnError)
	check := flags.Bool("check", false, "build in memory and print checksums")
	remove := flags.Bool("remove", false, "remove matching generated mods")
	var scale byte
	flags.Func("ui-scale", "set the Windows UI scale (1, 2, or 3)", func(value string) error {
		if value != "1" && value != "2" && value != "3" {
			return fmt.Errorf("choose 1, 2, or 3")
		}
		scale = value[0]
		return nil
	})
	flags.Usage = func() {
		fmt.Fprintln(flags.Output(), "Usage: simcity-2013-tools-windows-amd64.exe [-check | -remove] <SimCity directory>")
		fmt.Fprintln(flags.Output(), "       simcity-2013-tools-windows-amd64.exe -ui-scale <1|2|3>")
		flags.PrintDefaults()
	}
	if err := flags.Parse(args); err != nil {
		return err
	}
	if scale != 0 {
		if flags.NArg() != 0 || *check || *remove {
			return fmt.Errorf("-ui-scale is a separate command and takes no game path")
		}
		return setUIScale(scale)
	}
	if flags.NArg() != 1 || (*check && *remove) {
		flags.Usage()
		return fmt.Errorf("provide the SimCity directory and at most one mode")
	}
	dataDir := filepath.Join(flags.Arg(0), "SimCityData")
	if !*check {
		if err := requireClosed(); err != nil {
			return err
		}
		unlock, err := lockGame(dataDir)
		if err != nil {
			return err
		}
		defer unlock()
		if err := recoverSetup(dataDir); err != nil {
			return err
		}
	}
	if *check {
		packages, err := build(dataDir)
		if err != nil {
			return err
		}
		for _, name := range sortedNames(packages) {
			fmt.Printf("%x  %s\n", sha256.Sum256(packages[name]), name)
		}
		return nil
	}
	changes, err := planCleanupCommand(dataDir, *remove)
	if err != nil {
		return err
	}
	if err := applySetupFiles(context.Background(), dataDir, changes); err != nil {
		return err
	}
	reportCleanupChanges(os.Stdout, changes)
	return nil
}

func planCleanupCommand(dataDir string, remove bool) ([]setupFileChange, error) {
	installed := detectComponents(dataDir)
	if !installed[offlineOption] {
		packages, err := build(dataDir)
		if err != nil {
			return nil, err
		}
		return planCleanupChanges(dataDir, packages, func(string) bool { return remove })
	}
	wanted := map[string]bool{offlineOption: true}
	for _, part := range cleanupParts {
		wanted[part.id] = !remove
	}
	return planGamePatches(dataDir, wanted, installed)
}

func main() {
	if err := run(os.Args[1:]); err != nil && !errors.Is(err, flag.ErrHelp) {
		fmt.Fprintln(os.Stderr, "SimCity 2013 Tools:", err)
		os.Exit(1)
	}
}
