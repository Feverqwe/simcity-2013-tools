package main

import (
	"bytes"
	"fmt"
	"image"
	"image/png"
	"path/filepath"
	"regexp"
	"strings"
)

const thoughtBubbleMod = "000_Codex_Thought_Bubbles.package"
const bubblePadding = 2

var bubbleStylesID = resourceID{0x2c978db6, 0, 0x7f44f9ee}
var bubbleSliceRule = regexp.MustCompile(`(?m)^\.ui_(?:wantsfears_tb_happy[1-5]|Disasters)_stretch\.(pin(?:Top|Bottom)(?:Left|Right)?|pinLeft|pinRight)[ \t]*\{[^\r\n]*background-image:url\("\.\./Graphics/AutoGen/([^"/]+)\.png"\);`)

type bubbleSlice struct {
	end     int
	padding image.Point
}

func thoughtBubblePackage(dataDir string) ([]byte, error) {
	path := filepath.Join(dataDir, "SimCity_App.package")
	styles, err := readPackage(path, func(id resourceID) bool { return id == bubbleStylesID })
	if err != nil {
		return nil, fmt.Errorf("read thought bubble styles: %w", err)
	}
	css := styles[bubbleStylesID]
	matches := bubbleSliceRule.FindAllSubmatchIndex(css, -1)
	if len(matches) != 6*8 {
		return nil, fmt.Errorf("unsupported thought bubble stylesheet")
	}

	slices := make(map[resourceID]bubbleSlice, len(matches))
	for _, match := range matches {
		pin := string(css[match[2]:match[3]])
		name := string(css[match[4]:match[5]])
		id := resourceID{0x2f7d0004, 0, imageNameID(name)}
		if _, ok := slices[id]; ok {
			return nil, fmt.Errorf("shared thought bubble slice %s", name)
		}
		var pad image.Point
		if strings.HasSuffix(pin, "Left") || strings.HasSuffix(pin, "Right") {
			pad.X = bubblePadding
		}
		if strings.HasPrefix(pin, "pinTop") || strings.HasPrefix(pin, "pinBottom") {
			pad.Y = bubblePadding
		}
		slices[id] = bubbleSlice{match[1], pad}
	}

	images, err := readPackage(path, func(id resourceID) bool {
		_, ok := slices[id]
		return ok
	})
	if err != nil {
		return nil, fmt.Errorf("read thought bubble images: %w", err)
	}
	if len(images) != len(slices) {
		return nil, fmt.Errorf("missing thought bubble images")
	}

	var updated bytes.Buffer
	start := 0
	for _, match := range matches {
		id := resourceID{0x2f7d0004, 0, imageNameID(string(css[match[4]:match[5]]))}
		slice := slices[id]
		images[id], err = padBubbleSlice(images[id], slice.padding)
		if err != nil {
			return nil, fmt.Errorf("pad thought bubble image %08x: %w", id.instance, err)
		}
		updated.Write(css[start:slice.end])
		fmt.Fprintf(&updated, " background-position:%dpx %dpx;", -slice.padding.X, -slice.padding.Y)
		start = slice.end
	}
	updated.Write(css[start:])
	images[bubbleStylesID] = updated.Bytes()
	return writePackage(images), nil
}

func imageNameID(name string) uint32 {
	hash := uint32(2166136261)
	for _, c := range []byte(strings.ToLower(name)) {
		hash = hash*16777619 ^ uint32(c)
	}
	return hash
}

func padBubbleSlice(raw []byte, pad image.Point) ([]byte, error) {
	source, err := png.Decode(bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	size := source.Bounds().Size()
	if size != image.Pt(32, 32) {
		return nil, fmt.Errorf("unexpected slice size %v", size)
	}

	// Keep the CSS box at its original size. Copy the edge texels outside
	// that box so filtering cannot sample the opposite edge on a fixed axis.
	// Leave the texture period intact on every axis that actually tiles.
	padded := image.NewNRGBA(image.Rect(0, 0, size.X+2*pad.X, size.Y+2*pad.Y))
	for y := range padded.Bounds().Dy() {
		for x := range padded.Bounds().Dx() {
			sx := min(max(x-pad.X, 0), size.X-1)
			sy := min(max(y-pad.Y, 0), size.Y-1)
			padded.Set(x, y, source.At(sx, sy))
		}
	}
	var output bytes.Buffer
	if err := png.Encode(&output, padded); err != nil {
		return nil, err
	}
	return output.Bytes(), nil
}
