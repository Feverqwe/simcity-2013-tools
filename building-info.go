package main

import (
	"bytes"
	"fmt"
	"path/filepath"
)

const buildingInfoMod = "000_Codex_Building_Info.package"

func buildingInfoPackage(dataDir string) ([]byte, error) {
	const archive = "SimCity_Game.package"
	clinic := resourceID{property, 0x40e1c000, 0x30236d71}
	clinicStates := []resourceID{
		{property, clinic.group, 0x1a917f86},
		{property, clinic.group, 0x1a917f95},
	}
	ui := resourceID{0x67771f5c, 0x40464200, 0x7ccc548c}
	entries, err := readPackage(filepath.Join(dataDir, archive), func(id resourceID) bool {
		return id == ui || id == clinic || id == clinicStates[0] || id == clinicStates[1]
	})
	if err != nil {
		return nil, fmt.Errorf("%s building information: %w", archive, err)
	}

	// The clinic's alternate graphic states inherit the hospital's rollover
	// lists, which include a wellness van. Use the clinic's own lists instead.
	base, err := rolloverLists(entries[clinic])
	if err != nil {
		return nil, err
	}
	delete(entries, clinic)
	for _, id := range clinicStates {
		patched, err := addClinicRolloverLists(entries[id], base)
		if err != nil {
			return nil, fmt.Errorf("clinic state %08x: %w", id.instance, err)
		}
		entries[id] = patched
	}

	const oldWarning = "100*(a.germs/a.germs.capacity)>simcity.Water.kPollutionMedium"
	const warning = "100*(a.germs.amount/a.germs.capacity)>simcity.Water.kPollutionMedium"
	if bytes.Count(entries[ui], []byte(oldWarning)) != 1 {
		return nil, fmt.Errorf("%s: unsupported water pollution warning", archive)
	}
	entries[ui] = bytes.Replace(entries[ui], []byte(oldWarning), []byte(warning), 1)
	return writePackage(entries), nil
}

var baseRollover = []byte{0x0c, 0xab, 0xb2, 0xfc, 0x00, 0x0a, 0x80, 0x9c}
var extendedRollover = []byte{0x0c, 0xaf, 0xbd, 0xc3, 0x00, 0x0a, 0x80, 0x9c}

func rolloverLists(clinic []byte) ([]byte, error) {
	var lists []byte
	for _, header := range [][]byte{baseRollover, extendedRollover} {
		offset := bytes.Index(clinic, header)
		if offset < 4 || len(clinic)-offset < 16 || bytes.Count(clinic, header) != 1 {
			return nil, fmt.Errorf("missing or ambiguous clinic rollover property %x", header[:4])
		}
		count, width := be.Uint32(clinic[offset+8:]), be.Uint32(clinic[offset+12:])
		if count == 0 || width != 4 || uint64(count)*4 > uint64(len(clinic)-offset-16) {
			return nil, fmt.Errorf("invalid clinic rollover property %x", header[:4])
		}
		lists = append(lists, clinic[offset:offset+16+int(count)*4]...)
	}
	return lists, nil
}

func addClinicRolloverLists(state, lists []byte) ([]byte, error) {
	// This existing Vector2 property follows both rollover lists by property ID.
	anchor := []byte{0x0c, 0xcb, 0x7f, 0xc8, 0x00, 0x30, 0x80, 0x00}
	offset := bytes.Index(state, anchor)
	if offset < 4 || len(state)-offset < 16 || bytes.Count(state, anchor) != 1 ||
		bytes.Contains(state, baseRollover[:4]) || bytes.Contains(state, extendedRollover[:4]) {
		return nil, fmt.Errorf("unsupported clinic state properties")
	}
	patched := make([]byte, 0, len(state)+len(lists))
	patched = append(patched, state[:offset]...)
	patched = append(patched, lists...)
	patched = append(patched, state[offset:]...)
	be.PutUint32(patched, be.Uint32(state)+2)
	return patched, nil
}
