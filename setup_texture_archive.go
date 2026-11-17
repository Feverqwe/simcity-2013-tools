package main

import (
	"archive/zip"
	"context"
	"encoding/binary"
	"errors"
	"flag"
	"fmt"
	"image/png"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

const textureArchivePrefix = "SimCity2013-Textures-v1/"
const maxTextureImageSize = 512 << 20

type textureImageFolder struct {
	id, label, path, extension string
}

var textureImageFolders = []textureImageFolder{
	{"world", "UHD world textures", "UpscaledImages", ".png"},
	{"ui", "UHD interface textures", "InterfaceTextures", ".webp"},
	{"world-illustrations", "UHD world illustrations", "world/world-illustration-v1", ".png"},
}

type setupTextureGroup struct {
	ID       string `json:"id"`
	Label    string `json:"label"`
	Prepared bool   `json:"prepared"`
}

func setupTextureTransfer(command string, args []string, emit func(any) error) error {
	flags := flag.NewFlagSet("setup "+command, flag.ContinueOnError)
	cache := flags.String("cache", "", "texture cache folder")
	archive := flags.String("archive", "", "texture archive file")
	game := flags.String("game", "", "SimCity installation folder")
	interactive := flags.Bool("interactive", false, "cancel the transfer when the control pipe closes")
	var groups string
	exporting := command == "export-textures"
	if exporting {
		flags.StringVar(&groups, "groups", "", "comma-separated texture groups to export")
	}
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 0 {
		return fmt.Errorf("unexpected argument %q", flags.Arg(0))
	}
	listing := command == "list-textures"
	if !listing && !filepath.IsAbs(*archive) {
		return errors.New("Choose an absolute path for the texture archive.")
	}
	selected := make(map[string]bool)
	if groups != "" {
		for _, id := range strings.Split(groups, ",") {
			if !slices.ContainsFunc(textureImageFolders, func(folder textureImageFolder) bool {
				return folder.id == id
			}) {
				return fmt.Errorf("Unknown texture group %q.", id)
			}
			selected[id] = true
		}
	}

	if *game == "" {
		*game = findGame()
	}
	if resolved, err := filepath.EvalSymlinks(*game); err == nil && *game != "" {
		*game = resolved
	}
	if exporting && *game != "" {
		parent, err := filepath.EvalSymlinks(filepath.Dir(*archive))
		if err != nil {
			return err
		}
		if insideGame(*game, filepath.Join(parent, filepath.Base(*archive))) {
			return errors.New("Choose a location for the texture archive outside the game installation.")
		}
	}
	folder, err := setupCachePath(*cache, *game)
	if err != nil {
		return setupFieldError{"cache", err}
	}
	unlock, err := lockSetupPath(filepath.Join(folder, ".setup.lock"))
	if err != nil {
		return err
	}
	defer unlock()
	root, err := os.OpenRoot(folder)
	if err != nil {
		return err
	}
	defer root.Close()

	if listing {
		_, available, err := scanTextureImages(context.Background(), root, nil, true)
		if err != nil {
			return setupFieldError{"cache", err}
		}
		return emit(struct {
			Type   string              `json:"type"`
			Groups []setupTextureGroup `json:"groups"`
		}{Type: "texture-groups", Groups: available})
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if *interactive {
		go func() {
			_, _ = io.Copy(io.Discard, os.Stdin)
			cancel()
		}()
	}
	step := "Importing texture images…"
	if exporting {
		step = "Exporting texture images…"
	}
	if err := emit(setupEvent{Type: "step", Text: step}); err != nil {
		return err
	}
	var last time.Time
	report := func(done, total int) error {
		now := time.Now()
		if done <= 1 || done == total || now.Sub(last) >= 250*time.Millisecond {
			last = now
			return emit(setupEvent{Type: "count", Value: done, Total: total})
		}
		return nil
	}
	if exporting {
		err = exportTextureArchive(ctx, root, *archive, selected, report)
	} else {
		err = importTextureArchive(ctx, root, *archive, report)
	}
	if err != nil {
		return err
	}
	return emit(setupEvent{Type: "textures-transferred", Path: *archive})
}

func textureImagePath(name string) bool {
	folder, base := path.Split(name)
	for _, allowed := range textureImageFolders {
		if folder == allowed.path+"/" {
			return strings.HasSuffix(base, allowed.extension) && validSetupHash(strings.TrimSuffix(base, allowed.extension))
		}
	}
	return false
}

func scanTextureImages(ctx context.Context, root *os.Root, selected map[string]bool, listing bool) ([]string, []setupTextureGroup, error) {
	var names []string
	groups := []setupTextureGroup{}
	for _, folder := range textureImageFolders {
		if len(selected) > 0 && !selected[folder.id] {
			continue
		}
		entries, err := fs.ReadDir(root.FS(), folder.path)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, nil, err
		}
		for _, entry := range entries {
			if err := ctx.Err(); err != nil {
				return nil, nil, err
			}
			name := folder.path + "/" + entry.Name()
			if !entry.Type().IsRegular() || !textureImagePath(name) {
				continue
			}
			if listing {
				groups = append(groups, setupTextureGroup{ID: folder.id, Label: folder.label, Prepared: true})
				break
			}
			names = append(names, name)
		}
	}
	return names, groups, nil
}

func exportTextureArchive(ctx context.Context, root *os.Root, archive string, selected map[string]bool, report func(int, int) error) error {
	names, _, err := scanTextureImages(ctx, root, selected, false)
	if err != nil {
		return err
	}
	if len(names) == 0 {
		return errors.New("This texture cache has no images to export. Build textures first or choose another cache.")
	}
	if _, err := os.Lstat(archive); !errors.Is(err, os.ErrNotExist) {
		if err != nil {
			return err
		}
		return fmt.Errorf("texture archive already exists: %s", archive)
	}
	file, err := os.CreateTemp(filepath.Dir(archive), ".texture-export-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	writer := zip.NewWriter(file)
	err = report(0, len(names))
	for i, name := range names {
		if err != nil {
			break
		}
		if err = addTextureImage(ctx, root, writer, name); err == nil {
			err = report(i+1, len(names))
		}
	}
	if err := errors.Join(err, writer.Close(), file.Close(), ctx.Err()); err != nil {
		return err
	}
	return publishTextureArchive(file.Name(), archive)
}

func addTextureImage(ctx context.Context, root *os.Root, writer *zip.Writer, name string) error {
	source, err := root.Open(filepath.FromSlash(name))
	if err != nil {
		return err
	}
	defer source.Close()
	info, err := source.Stat()
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() || info.Size() <= 0 || info.Size() > maxTextureImageSize {
		return fmt.Errorf("invalid cached texture %q", name)
	}
	target, err := writer.CreateHeader(&zip.FileHeader{Name: textureArchivePrefix + name, Method: zip.Store})
	if err != nil {
		return err
	}
	size, err := io.Copy(target, io.LimitReader(textureRead{ctx, source}, info.Size()+1))
	if err != nil {
		return err
	}
	if size != info.Size() {
		return fmt.Errorf("cached texture changed during export: %q", name)
	}
	return nil
}

func importTextureArchive(ctx context.Context, root *os.Root, archive string, report func(int, int) error) error {
	reader, err := zip.OpenReader(archive)
	if err != nil {
		return err
	}
	defer reader.Close()
	total := len(reader.File)
	if total == 0 {
		return errors.New("The texture archive contains no images.")
	}
	seen := make(map[string]bool, total)
	var pending []*zip.File
	for _, entry := range reader.File {
		if err := ctx.Err(); err != nil {
			return err
		}
		name, ok := strings.CutPrefix(entry.Name, textureArchivePrefix)
		if !ok || !textureImagePath(name) || seen[name] || !entry.Mode().IsRegular() ||
			entry.UncompressedSize64 == 0 || entry.UncompressedSize64 > maxTextureImageSize {
			return fmt.Errorf("invalid texture archive entry %q", entry.Name)
		}
		seen[name] = true
		info, err := root.Lstat(filepath.FromSlash(name))
		switch {
		case errors.Is(err, os.ErrNotExist):
			pending = append(pending, entry)
		case err != nil:
			return err
		case !info.Mode().IsRegular():
			return fmt.Errorf("cache entry %q is not a regular file", name)
		}
	}
	done := total - len(pending)
	if err := report(done, total); err != nil {
		return err
	}
	for _, entry := range pending {
		name := filepath.FromSlash(strings.TrimPrefix(entry.Name, textureArchivePrefix))
		if err := importTextureImage(ctx, root, name, entry); err != nil {
			return fmt.Errorf("import %s: %w", name, err)
		}
		done++
		if err := report(done, total); err != nil {
			return err
		}
	}
	return ctx.Err()
}

func importTextureImage(ctx context.Context, root *os.Root, name string, entry *zip.File) error {
	input, err := entry.Open()
	if err != nil {
		return err
	}
	defer input.Close()
	file, err := os.CreateTemp(root.Name(), ".texture-import-*.tmp")
	if err != nil {
		return err
	}
	temp := filepath.Base(file.Name())
	defer root.Remove(temp)
	defer file.Close()
	size, err := io.Copy(file, io.LimitReader(textureRead{ctx, input}, int64(entry.UncompressedSize64)+1))
	if err != nil {
		return err
	}
	if uint64(size) != entry.UncompressedSize64 {
		return errors.New("incorrect texture image size")
	}
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		return err
	}
	if err := checkTextureImage(ctx, file, name, size); err != nil {
		return err
	}
	if err := errors.Join(file.Close(), ctx.Err()); err != nil {
		return err
	}
	if err := root.MkdirAll(filepath.Dir(name), 0755); err != nil {
		return err
	}
	return root.Link(temp, name)
}

func checkTextureImage(ctx context.Context, file *os.File, name string, size int64) error {
	if strings.HasSuffix(name, ".png") {
		reader := textureRead{ctx, file}
		config, err := png.DecodeConfig(reader)
		if err != nil {
			return err
		}
		if uint64(config.Width)*uint64(config.Height) > 64<<20 {
			return errors.New("texture image is too large")
		}
		if _, err := file.Seek(0, io.SeekStart); err != nil {
			return err
		}
		_, err = png.Decode(reader)
		return err
	}
	var header [20]byte
	if _, err := io.ReadFull(file, header[:]); err != nil {
		return err
	}
	chunk := string(header[12:16])
	if string(header[:4]) != "RIFF" || string(header[8:12]) != "WEBP" ||
		int64(binary.LittleEndian.Uint32(header[4:8]))+8 != size ||
		int64(binary.LittleEndian.Uint32(header[16:20])) > size-20 ||
		(chunk != "VP8 " && chunk != "VP8L" && chunk != "VP8X") {
		return errors.New("invalid WebP image")
	}
	return nil
}

type textureRead struct {
	ctx context.Context
	io.Reader
}

func (r textureRead) Read(data []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.Reader.Read(data)
}
