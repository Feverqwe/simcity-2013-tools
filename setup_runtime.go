package main

import (
	"archive/zip"
	"bufio"
	"context"
	"crypto/sha256"
	"embed"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

const pythonURL = "https://api.nuget.org/v3-flatcontainer/python/3.12.10/python.3.12.10.nupkg"
const pythonSHA = "0eb85c2dfccccf1b17352de4c397f69194035b7d37149eacc16f1147d93de3b8"
const modelURL = "https://github.com/the-database/MangaJaNai/releases/download/3.0.0/IllustrationJaNai_V3detail.zip"
const modelSHA = "27749962bc934779f867730cdb10617e3d7475313f920a7a966c56b75dbdbeda"
const modelZIP = "IllustrationJaNai_V3detail.zip"

//go:embed ui-hd/build.py ui-hd/install-world.py ui-hd/refpack.py ui-hd/texture_cache.py ui-hd/ui-manifest.json ui-hd/world.py
var hdSource embed.FS

type setupRuntime struct {
	dependencies, scripts, python string
	emit                          func(any) error
}

func (r *setupRuntime) step(text string) {
	_ = r.emit(setupEvent{Type: "step", Text: text})
}

func (r *setupRuntime) prepare(ctx context.Context) error {
	if r.python != "" {
		return nil
	}
	if err := os.MkdirAll(r.dependencies, 0755); err != nil {
		return err
	}
	folder := filepath.Join(r.dependencies, "python-3.12.10")
	executable := filepath.Join(folder, "python.exe")
	if _, err := os.Stat(executable); errors.Is(err, os.ErrNotExist) {
		r.step("Downloading Python for UHD setup…")
		archive := filepath.Join(r.dependencies, "python-3.12.10.zip")
		if err := downloadSetupFile(ctx, archive, pythonURL, pythonSHA, 32<<20); err != nil {
			return err
		}
		if err := extractSetupPython(ctx, archive, folder); err != nil {
			return err
		}
	} else if err != nil {
		return err
	}
	r.python = executable
	marker := filepath.Join(folder, "pillow-12.0.0.ready")
	if _, err := os.Stat(marker); errors.Is(err, os.ErrNotExist) {
		r.step("Installing the UHD image tools…")
		if err := r.pip(ctx, "https://pypi.org/simple", "Pillow==12.0.0"); err != nil {
			return err
		}
		if err := os.WriteFile(marker, nil, 0600); err != nil {
			return err
		}
	} else if err != nil {
		return err
	}

	if err := os.Mkdir(r.scripts, 0700); err != nil {
		return err
	}
	files, err := hdSource.ReadDir("ui-hd")
	if err != nil {
		return err
	}
	for _, entry := range files {
		data, err := hdSource.ReadFile("ui-hd/" + entry.Name())
		if err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(r.scripts, entry.Name()), data, 0600); err != nil {
			return err
		}
	}
	return nil
}

func (r *setupRuntime) pip(ctx context.Context, index string, packages ...string) error {
	args := []string{"-m", "pip", "--isolated", "--disable-pip-version-check", "install",
		"--no-input", "--only-binary=:all:", "--cache-dir", filepath.Join(r.dependencies, "pip-cache"),
		"--index-url", index}
	return r.command(ctx, append(args, packages...)...)
}

func (r *setupRuntime) command(ctx context.Context, args ...string) error {
	command := exec.CommandContext(ctx, r.python, append([]string{"-I", "-X", "utf8", "-u"}, args...)...)
	backgroundProcess(command)
	command.Dir = filepath.Dir(r.python)
	command.Stdout, command.Stderr = os.Stderr, os.Stderr
	err := command.Run()
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return err
}

func (r *setupRuntime) script(ctx context.Context, name string, args ...string) error {
	// Isolated mode ignores PYTHONPATH. Put only the bundled scripts on sys.path.
	const boot = "import os, runpy, sys; sys.argv = sys.argv[1:]; sys.path.insert(0, os.path.dirname(sys.argv[0])); runpy.run_path(sys.argv[0], run_name='__main__')"
	command := exec.CommandContext(ctx, r.python, append([]string{"-I", "-X", "utf8", "-B", "-u", "-c", boot, filepath.Join(r.scripts, name)}, args...)...)
	backgroundProcess(command)
	var diagnostic setupOutputTail
	command.Stderr = io.MultiWriter(os.Stderr, &diagnostic)
	output, err := command.StdoutPipe()
	if err != nil {
		return err
	}
	if err := command.Start(); err != nil {
		return err
	}
	scanner := bufio.NewScanner(output)
	for scanner.Scan() {
		message := scanner.Text()
		fmt.Fprintln(os.Stderr, message)
		var count, total int
		if _, err := fmt.Sscanf(message, "%d/%d resources", &count, &total); err == nil {
			_ = r.emit(setupEvent{Type: "count", Value: count, Total: total})
		} else if _, err := fmt.Sscanf(message, "%d resources", &count); err == nil {
			_ = r.emit(setupEvent{Type: "count", Value: count})
		}
	}
	err = command.Wait()
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err != nil {
		if details := strings.TrimSpace(string(diagnostic)); details != "" {
			err = fmt.Errorf("%w: %s", err, details)
		}
	}
	return errors.Join(err, scanner.Err())
}

type setupOutputTail []byte

func (tail *setupOutputTail) Write(data []byte) (int, error) {
	const limit = 4096
	*tail = append(*tail, data...)
	if len(*tail) > limit {
		*tail = append((*tail)[:0], (*tail)[len(*tail)-limit:]...)
	}
	return len(data), nil
}

func (r *setupRuntime) prepareInference(ctx context.Context, device string) (string, error) {
	if device == "auto" {
		device = "cpu"
		if _, err := os.Stat(filepath.Join(os.Getenv("SystemRoot"), "System32", "nvcuda.dll")); err == nil {
			device = "cuda"
		}
	}
	index, build := "https://download.pytorch.org/whl/cpu", "cpu"
	if device == "cuda" {
		index, build = "https://download.pytorch.org/whl/cu128", "cu128"
	}
	check := "import torch; import safetensors, spandrel; assert torch.__version__.endswith('+" + build + "')"
	if device == "cuda" {
		check += "; torch.cuda.init()"
	}
	if err := r.command(ctx, "-c", check); err != nil {
		r.step("Installing upscale tools for " + strings.ToUpper(device) + "…")
		if err := r.pip(ctx, index, "torch==2.11.0+"+build, "torchvision==0.26.0+"+build); err != nil {
			return "", err
		}
		if err := r.pip(ctx, "https://pypi.org/simple", "safetensors==0.5.3", "spandrel==0.4.2", "numpy==2.2.6"); err != nil {
			return "", err
		}
		if err := r.command(ctx, "-c", check); err != nil {
			return "", fmt.Errorf("start the %s upscaler: %w", device, err)
		}
	}
	weights := filepath.Join(r.dependencies, modelZIP)
	if hash, _ := setupHash(weights); hash != modelSHA {
		r.step("Downloading the IllustrationJaNai model…")
		if err := downloadSetupFile(ctx, weights, modelURL, modelSHA, 350<<20); err != nil {
			return "", err
		}
	}
	return device, nil
}

func downloadSetupFile(ctx context.Context, file, url, want string, limit int64) error {
	if existing, _ := setupHash(file); existing == want {
		return nil
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	client := http.Client{Timeout: 2 * time.Hour}
	response, err := client.Do(request)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK || response.ContentLength > limit {
		return fmt.Errorf("download %s: HTTP %s or unexpected file size", filepath.Base(file), response.Status)
	}
	return writeSetupFile(file, func(output io.Writer) error {
		digest := sha256.New()
		count, err := io.Copy(io.MultiWriter(output, digest), io.LimitReader(response.Body, limit+1))
		if err != nil {
			return err
		}
		if count > limit || fmt.Sprintf("%x", digest.Sum(nil)) != want {
			return fmt.Errorf("unexpected SHA-256 for %s", filepath.Base(file))
		}
		return nil
	})
}

func extractSetupPython(ctx context.Context, archive, folder string) error {
	reader, err := zip.OpenReader(archive)
	if err != nil {
		return err
	}
	defer reader.Close()
	stage, err := os.MkdirTemp(filepath.Dir(folder), ".python-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stage)
	for _, entry := range reader.File {
		if err := ctx.Err(); err != nil {
			return err
		}
		relative, ok := strings.CutPrefix(entry.Name, "tools/")
		if !ok || !entry.Mode().IsRegular() {
			continue
		}
		local, err := filepath.Localize(relative)
		if err != nil {
			return err
		}
		input, err := entry.Open()
		if err != nil {
			return err
		}
		err = writeSetupFile(filepath.Join(stage, local), func(w io.Writer) error {
			_, err := io.Copy(w, input)
			return err
		})
		_ = input.Close()
		if err != nil {
			return err
		}
	}
	if _, err := os.Stat(filepath.Join(stage, "python.exe")); err != nil {
		return fmt.Errorf("Python executable is missing from the archive: %w", err)
	}
	return os.Rename(stage, folder)
}
