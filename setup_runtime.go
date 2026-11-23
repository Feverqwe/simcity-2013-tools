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
	"net"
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
const edgePaddingSciPy = "1.15.3"
const edgePaddingMarker = "scipy-" + edgePaddingSciPy + ".ready"

//go:embed ui-hd/build.py ui-hd/install-world.py ui-hd/refpack.py ui-hd/texture_cache.py ui-hd/ui-manifest.json ui-hd/world.py
var hdSource embed.FS

type setupRuntime struct {
	dependencies, scripts, temp, python string
	emit                                func(any) error
	waitForRetry                        func() error
	reserve                             func() []setupSpaceRequest
	httpClient                          *http.Client
}

var setupDownloadClient = &http.Client{Timeout: 2 * time.Hour}

func (r *setupRuntime) checkSpace(extra ...setupSpaceRequest) error {
	if r.reserve != nil {
		extra = append(extra, r.reserve()...)
	}
	return checkSetupSpace(extra...)
}

func (r *setupRuntime) pythonSpace(needsInterface bool) []setupSpaceRequest {
	folder := filepath.Join(r.dependencies, "python-3.12.10")
	var requests []setupSpaceRequest
	if !regularFile(filepath.Join(folder, "python.exe")) {
		requests = append(requests, setupSpaceRequest{r.dependencies, "Python download and extraction", 128 * setupMiB})
	}
	if !regularFile(filepath.Join(folder, "pillow-12.0.0.ready")) {
		requests = append(requests,
			setupSpaceRequest{folder, "image processing tools", 32 * setupMiB},
			setupSpaceRequest{r.temp, "temporary image processing downloads", 32 * setupMiB})
	}
	if needsInterface && !regularFile(filepath.Join(folder, edgePaddingMarker)) {
		requests = append(requests,
			setupSpaceRequest{folder, "interface edge padding tools", 256 * setupMiB},
			setupSpaceRequest{r.temp, "temporary edge padding downloads and extraction", 256 * setupMiB},
			setupSpaceRequest{filepath.Join(r.dependencies, "pip-cache"), "edge padding download cache", 80 * setupMiB})
	}
	return requests
}

type retrySetupDownload struct{ error }

func (r *setupRuntime) resource(ctx context.Context, label string, attempt func() error) error {
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		r.step(label)
		err := attempt()
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err == nil {
			return nil
		}
		var retryable retrySetupDownload
		err = fmt.Errorf("%s: %w", label, err)
		if r.waitForRetry == nil || !errors.As(err, &retryable) {
			return err
		}
		if err := r.emit(setupEvent{Type: "retry-resource", Text: err.Error()}); err != nil {
			return err
		}
		if err := r.waitForRetry(); err != nil {
			return err
		}
	}
}

func (r *setupRuntime) download(ctx context.Context, label, file, url, digest string, limit int64) error {
	if existing, _ := setupHash(file); existing == digest {
		return nil
	}
	return r.resource(ctx, label, func() error {
		if err := r.checkSpace(setupSpaceRequest{filepath.Dir(file), label, uint64(limit)}); err != nil {
			return err
		}
		client := r.httpClient
		if client == nil {
			client = setupDownloadClient
		}
		return downloadSetupFile(ctx, client, file, url, digest, limit)
	})
}

func (r *setupRuntime) step(text string) {
	_ = r.emit(setupEvent{Type: "step", Text: text})
}

func (r *setupRuntime) prepare(ctx context.Context, needsInterface bool) error {
	if r.python != "" {
		return nil
	}
	if err := os.MkdirAll(r.dependencies, 0755); err != nil {
		return err
	}
	if err := os.MkdirAll(r.temp, 0700); err != nil {
		return err
	}
	folder := filepath.Join(r.dependencies, "python-3.12.10")
	executable := filepath.Join(folder, "python.exe")
	if _, err := os.Stat(executable); errors.Is(err, os.ErrNotExist) {
		archive := filepath.Join(r.dependencies, "python-3.12.10.zip")
		if err := r.download(ctx, "Downloading Python for texture processing", archive, pythonURL, pythonSHA, 32<<20); err != nil {
			return err
		}
		if err := r.extractPython(ctx, archive, folder); err != nil {
			return err
		}
	} else if err != nil {
		return err
	}
	r.python = executable
	if err := r.checkSpace(r.pythonSpace(needsInterface)...); err != nil {
		return err
	}
	if err := r.preparePythonPackage(ctx, "Installing Pillow", "pillow-12.0.0.ready", "Pillow==12.0.0"); err != nil {
		return err
	}
	if needsInterface {
		if err := r.preparePythonPackage(ctx, "Installing interface edge padding tools", edgePaddingMarker, "scipy=="+edgePaddingSciPy, "numpy==2.2.6"); err != nil {
			return err
		}
	}

	if err := os.Mkdir(r.scripts, 0700); err != nil {
		return err
	}
	files, err := hdSource.ReadDir("ui-hd")
	if err != nil {
		return err
	}
	for _, entry := range files {
		if entry.Name() == "install-world.py" {
			continue
		}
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

func (r *setupRuntime) preparePythonPackage(ctx context.Context, label, readyFile string, packages ...string) error {
	marker := filepath.Join(filepath.Dir(r.python), readyFile)
	if _, err := os.Stat(marker); !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err := r.pip(ctx, label, "https://pypi.org/simple", packages...); err != nil {
		return err
	}
	return os.WriteFile(marker, nil, 0600)
}

func (r *setupRuntime) pip(ctx context.Context, label, index string, packages ...string) error {
	args := []string{"-m", "pip", "--isolated", "--disable-pip-version-check", "install",
		"--no-input", "--only-binary=:all:", "--cache-dir", filepath.Join(r.dependencies, "pip-cache"),
		"--index-url", index}
	return r.resource(ctx, label, func() error {
		var diagnostic setupOutputTail
		err := r.command(ctx, &diagnostic, append(args, packages...)...)
		if err == nil {
			return nil
		}
		details := strings.TrimSpace(string(diagnostic))
		if details != "" {
			err = fmt.Errorf("%w: %s", err, details)
		}
		if pipNetworkFailure(details) {
			return retrySetupDownload{err}
		}
		return err
	})
}

func pipNetworkFailure(output string) bool {
	for _, marker := range []string{"ReadTimeoutError", "ConnectTimeoutError", "NewConnectionError",
		"ConnectionResetError", "RemoteDisconnected", "Temporary failure in name resolution", "Max retries exceeded", " too many 5", " 429 Client Error", " 503 Server Error"} {
		if strings.Contains(output, marker) {
			return true
		}
	}
	return false
}

func (r *setupRuntime) command(ctx context.Context, diagnostic io.Writer, args ...string) error {
	command := exec.CommandContext(ctx, r.python, append([]string{"-I", "-X", "utf8", "-u"}, args...)...)
	backgroundProcess(command)
	command.Dir = filepath.Dir(r.python)
	command.Env = append(os.Environ(), "TMP="+r.temp, "TEMP="+r.temp, "TMPDIR="+r.temp)
	command.Stdout, command.Stderr = os.Stderr, os.Stderr
	if diagnostic != nil {
		command.Stderr = io.MultiWriter(os.Stderr, diagnostic)
	}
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

func (r *setupRuntime) prepareInference(ctx context.Context, cacheSpace setupSpaceRequest) (string, error) {
	device := "cpu"
	if _, err := os.Stat(filepath.Join(os.Getenv("SystemRoot"), "System32", "nvcuda.dll")); err == nil {
		device = "cuda"
	}
	index, build := "https://download.pytorch.org/whl/cpu", "cpu"
	if device == "cuda" {
		index, build = "https://download.pytorch.org/whl/cu128", "cu128"
	}
	check := "import torch; import torchvision, safetensors, spandrel; assert torch.__version__.endswith('+" + build + "')"
	if device == "cuda" {
		check += "; torch.cuda.init()"
	}
	weights := filepath.Join(r.dependencies, modelZIP)
	requests := []setupSpaceRequest{cacheSpace}
	modelHash, _ := setupHash(weights)
	if modelHash != modelSHA {
		requests = append(requests, setupSpaceRequest{r.dependencies, "upscale model", 350 * setupMiB})
	}
	if err := r.command(ctx, nil, "-c", check); err != nil {
		wheelBytes, installedBytes := 512*setupMiB, 1536*setupMiB
		if device == "cuda" {
			wheelBytes, installedBytes = 4096*setupMiB, 6144*setupMiB
		}
		tools := []setupSpaceRequest{
			{r.temp, "temporary upscale downloads and extraction", wheelBytes + installedBytes},
			{filepath.Join(r.dependencies, "pip-cache"), "upscale download cache", wheelBytes},
			{filepath.Dir(r.python), "installed upscale tools", installedBytes},
		}
		if err := r.checkSpace(append(tools, requests...)...); err != nil {
			return "", err
		}
		if err := r.pip(ctx, "Installing PyTorch for "+strings.ToUpper(device), index, "torch==2.11.0+"+build); err != nil {
			return "", err
		}
		if err := r.pip(ctx, "Installing TorchVision for "+strings.ToUpper(device), index, "torchvision==0.26.0+"+build); err != nil {
			return "", err
		}
		if err := r.pip(ctx, "Installing model support tools", "https://pypi.org/simple", "safetensors==0.5.3", "spandrel==0.4.2", "numpy==2.2.6"); err != nil {
			return "", err
		}
		if err := r.command(ctx, nil, "-c", check); err != nil {
			return "", fmt.Errorf("start the %s upscaler: %w", device, err)
		}
	}
	if err := r.checkSpace(requests...); err != nil {
		return "", err
	}
	if modelHash != modelSHA {
		if err := r.download(ctx, "Downloading the IllustrationJaNai model", weights, modelURL, modelSHA, 350<<20); err != nil {
			return "", err
		}
	}
	return device, nil
}

func downloadSetupFile(ctx context.Context, client *http.Client, file, url, want string, limit int64) error {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	response, err := client.Do(request)
	if err != nil {
		var network net.Error
		if errors.As(err, &network) {
			return retrySetupDownload{err}
		}
		return err
	}
	defer response.Body.Close()
	status := response.StatusCode
	if status == http.StatusRequestTimeout || status == http.StatusTooManyRequests || status >= 500 {
		return retrySetupDownload{fmt.Errorf("download %s: HTTP %s", filepath.Base(file), response.Status)}
	}
	if status != http.StatusOK || response.ContentLength > limit {
		return fmt.Errorf("download %s: HTTP %s or unexpected file size", filepath.Base(file), response.Status)
	}
	return writeSetupFile(file, func(output io.Writer) error {
		digest := sha256.New()
		count, err := io.Copy(io.MultiWriter(output, digest), io.LimitReader(response.Body, limit+1))
		if err != nil {
			var network net.Error
			if errors.Is(err, io.ErrUnexpectedEOF) || errors.As(err, &network) {
				return retrySetupDownload{err}
			}
			return err
		}
		if count > limit || fmt.Sprintf("%x", digest.Sum(nil)) != want {
			return fmt.Errorf("unexpected SHA-256 for %s", filepath.Base(file))
		}
		return nil
	})
}

func (r *setupRuntime) extractPython(ctx context.Context, archive, folder string) error {
	reader, err := zip.OpenReader(archive)
	if err != nil {
		return err
	}
	defer reader.Close()
	var expanded uint64
	for _, entry := range reader.File {
		if strings.HasPrefix(entry.Name, "tools/") && entry.Mode().IsRegular() {
			expanded += entry.UncompressedSize64
		}
	}
	if err := r.checkSpace(setupSpaceRequest{filepath.Dir(folder), "extracted Python", expanded}); err != nil {
		return err
	}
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
