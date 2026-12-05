package main

import (
	"bytes"
	"crypto/sha256"
	"debug/pe"
	_ "embed"
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

const (
	offlineRenderer             = "SimCity/D3DX9_43.dll"
	offlineRendererBackup       = offlineRenderer + ".simcity-2013-original"
	offlineGameHash             = "4e5f136a7bf58a52c4b97ed9c9a615a118d4a696e13aa8caa6a0a51fd4516d35"
	offlineOriginalRendererHash = "0b28546be22c71834501f7d7185ede5d79742457331c7ee09efc14490dd64f5f"
	offlineLegacyRendererHash   = "7a1aadea6cc83590abc949e5b6a17f7412e14ab0211c811b80d7d4ff7562c156"
	offlinePresenceRendererHash = "65351d0ba724437af9845133c0bb8197b5db46eb09562e3c49399ad465f61887"
	offlinePatchedRendererHash  = "a5e6da92b7959dcdaadb1222dd1566828984a3b9045ca901f04f43b6fab2a1fd"
)

//go:embed offline-native/renderer.bin
var offlineRendererCode []byte

func buildOfflineRenderer(original []byte) ([]byte, error) {
	out, err := buildRendererImage(original, offlineRendererCode)
	if err != nil {
		return nil, err
	}
	if fmt.Sprintf("%x", sha256.Sum256(out)) != offlinePatchedRendererHash {
		return nil, errors.New("generated renderer DLL does not match the verified patch")
	}
	return out, nil
}

func buildRendererImage(original, code []byte) ([]byte, error) {
	if fmt.Sprintf("%x", sha256.Sum256(original)) != offlineOriginalRendererHash {
		return nil, errors.New("unsupported original renderer DLL")
	}
	image, err := pe.NewFile(bytes.NewReader(original))
	if err != nil {
		return nil, err
	}
	defer image.Close()
	header := image.OptionalHeader.(*pe.OptionalHeader32)
	endOfCode := header.DataDirectory[pe.IMAGE_DIRECTORY_ENTRY_SECURITY].VirtualAddress
	nextAddress := header.SizeOfImage
	aligned := func(size, alignment uint32) uint32 {
		return (size + alignment - 1) / alignment * alignment
	}
	codeSize := uint32(len(code))
	rawSize := aligned(codeSize, header.FileAlignment)
	out := make([]byte, endOfCode+rawSize)
	copy(out, original[:endOfCode])
	copy(out[endOfCode:], code)
	// The original file ends with its Authenticode certificate, which cannot
	// describe the edited image. The transaction keeps the original verbatim.
	peOffset := binary.LittleEndian.Uint32(out[0x3c:])
	binary.LittleEndian.PutUint16(out[peOffset+6:], image.NumberOfSections+1)
	optional := out[peOffset+24:]
	binary.LittleEndian.PutUint32(optional[4:], header.SizeOfCode+rawSize)
	binary.LittleEndian.PutUint32(optional[16:], nextAddress)
	binary.LittleEndian.PutUint32(optional[56:], aligned(nextAddress+codeSize, header.SectionAlignment))
	binary.LittleEndian.PutUint32(optional[64:], 0)
	clear(optional[128:136])
	sectionOffset := int(image.SizeOfOptionalHeader) + int(image.NumberOfSections)*40
	section := optional[sectionOffset : sectionOffset+40]
	clear(section)
	copy(section, ".offline")
	binary.LittleEndian.PutUint32(section[8:], codeSize)
	binary.LittleEndian.PutUint32(section[12:], nextAddress)
	binary.LittleEndian.PutUint32(section[16:], rawSize)
	binary.LittleEndian.PutUint32(section[20:], endOfCode)
	binary.LittleEndian.PutUint32(section[36:], 0x60000020) // executable, readable code
	return out, nil
}

func offlineNativePresent(data string) bool {
	backup := filepath.Join(filepath.Dir(data), filepath.FromSlash(offlineRendererBackup))
	_, err := os.Lstat(backup)
	if !errors.Is(err, os.ErrNotExist) {
		return true
	}
	target, err := setupTarget(data, offlineRenderer)
	if err != nil {
		return false
	}
	state, err := setupFileState(target)
	return err == nil && isOfflineRendererPatch(state)
}

func isOfflineRendererPatch(hash string) bool {
	return hash == offlinePatchedRendererHash || hash == offlinePresenceRendererHash || hash == offlineLegacyRendererHash
}

func planOfflineNativeChanges(data string, enable bool) ([]setupFileChange, error) {
	if !enable && !offlineNativePresent(data) {
		return nil, nil
	}
	target, err := setupTarget(data, offlineRenderer)
	if err != nil {
		return nil, err
	}
	backup, err := setupTarget(data, offlineRendererBackup)
	if err != nil {
		return nil, err
	}
	current, err := setupFileState(target)
	if err != nil {
		return nil, err
	}
	original, err := setupFileState(backup)
	if err != nil {
		return nil, err
	}
	if original != "" && original != offlineOriginalRendererHash {
		return nil, errors.New("the offline renderer backup is unfamiliar")
	}
	hasPatch := isOfflineRendererPatch(current)
	if current != offlineOriginalRendererHash && !hasPatch {
		return nil, errors.New("unsupported or missing renderer DLL")
	}
	if hasPatch && original != offlineOriginalRendererHash {
		return nil, errors.New("the offline renderer patch is missing its original backup")
	}
	if !enable {
		var changes []setupFileChange
		if hasPatch {
			changes = append(changes, setupSourceChange(offlineRenderer, current, original, backup, false))
		}
		return append(changes, setupRemoval(offlineRendererBackup, original)), nil
	}
	if err := checkSetupState(filepath.Join(filepath.Dir(target), "SimCity.exe"), offlineGameHash); err != nil {
		return nil, fmt.Errorf("unsupported SimCity executable: %w", err)
	}
	if current == offlinePatchedRendererHash {
		return nil, nil
	}
	source := target
	if hasPatch {
		source = backup
	}
	originalBytes, err := os.ReadFile(source)
	if err != nil {
		return nil, err
	}
	patched, err := buildOfflineRenderer(originalBytes)
	if err != nil {
		return nil, err
	}
	var changes []setupFileChange
	if original == "" {
		changes = append(changes, setupBytesChange(offlineRendererBackup, "", originalBytes))
	}
	return append(changes, setupBytesChange(offlineRenderer, current, patched)), nil
}
