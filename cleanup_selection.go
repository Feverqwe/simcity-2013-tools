package main

import (
	"path/filepath"
)

const expansionMenuMod = "000_Codex_EP1_Menu_Test.package"

var legacyExpansionPackages = []struct{ name, hash string }{
	{"000_Codex_EP1_No_Balloons.package", "3e09454954aa2a06a95d5a490c0f330df9e45951c5a9d6cab6f8897021fe1762"},
	{"000_Codex_EP1_Unbind_Test.package", "524ee1773176bf0a12fda51c53011fe2846ecd9dc0496aa8661e565705acf3dc"},
	{filepath.Join("Locale", "ru-ru", "000_Codex_EP1_Russian_Thoughts.package"), "0abd2b4f2d9b1108253776a03c89e1f7e036101bf1e62bb71098adfde61d7d69"},
}

type cleanupPart struct {
	id    string
	files []string
	build func(string) (map[string][]byte, error)
}

var cleanupParts = []cleanupPart{
	{"cleanup-intro", []string{startupMod}, singleCleanupPackage(startupMod, skipIntroPackage)},
	{"cleanup-expansion", []string{ep1BindingsMod, expansionMenuMod}, buildExpansionCleanup},
	{"cleanup-sponsored", []string{sponsoredMod}, singleCleanupPackage(sponsoredMod, buildSponsoredCleanup)},
	{"cleanup-bubbles", []string{thoughtBubbleMod}, singleCleanupPackage(thoughtBubbleMod, thoughtBubblePackage)},
	{"cleanup-buildings", []string{buildingInfoMod}, singleCleanupPackage(buildingInfoMod, buildingInfoPackage)},
}

func singleCleanupPackage(name string, buildPackage func(string) ([]byte, error)) func(string) (map[string][]byte, error) {
	return func(data string) (map[string][]byte, error) {
		content, err := buildPackage(data)
		if err != nil {
			return nil, err
		}
		return map[string][]byte{name: content}, nil
	}
}

func build(data string) (map[string][]byte, error) {
	all := make(map[string]bool)
	for _, part := range cleanupParts {
		all[part.id] = true
	}
	packages, _, err := prepareCleanup(data, all, nil)
	return packages, err
}

func prepareCleanup(data string, wanted, installed map[string]bool) (map[string][]byte, map[string]bool, error) {
	packages := make(map[string][]byte)
	keep := make(map[string]bool)
	for _, part := range cleanupParts {
		selected, present := wanted[part.id], installed[part.id]
		if part.id == "cleanup-intro" {
			selected = selected && !wanted[offlineOption]
			present = regularFile(filepath.Join(data, startupMod))
		}
		if !selected && !present {
			continue
		}
		files, err := part.build(data)
		if err != nil {
			return nil, nil, err
		}
		for name, content := range files {
			packages[name] = content
			keep[name] = selected
		}
	}
	return packages, keep, nil
}

func planGamePatches(data string, wanted, installed map[string]bool) ([]setupFileChange, error) {
	packages, keep, err := prepareCleanup(data, wanted, installed)
	if err != nil {
		return nil, err
	}
	changes, err := planCleanupChanges(data, packages, func(name string) bool { return !keep[name] })
	if err != nil || !wanted[offlineOption] && !installed[offlineOption] {
		return changes, err
	}
	offline, err := planOfflineChanges(data, wanted[offlineOption], wanted["cleanup-intro"])
	if err != nil {
		return nil, err
	}
	native, err := planOfflineNativeChanges(data, wanted[offlineOption])
	if err != nil {
		return nil, err
	}
	changes = append(changes, offline...)
	return append(changes, native...), nil
}

func (part cleanupPart) installed(data string) bool {
	if part.id == "cleanup-intro" && regularFile(filepath.Join(data, offlineWithIntroMod)) {
		return true
	}
	for _, name := range part.files {
		if regularFile(filepath.Join(data, name)) {
			return true
		}
	}
	if part.id == "cleanup-expansion" {
		for _, file := range legacyExpansionPackages {
			if regularFile(filepath.Join(data, file.name)) {
				return true
			}
		}
	}
	return false
}
