package main

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
)

const uiReceiptName = ".simcity-2013-ui.sha256"
const uiPackage = "000_Codex_UI_IllustrationJaNai.package"
const worldBackup = ".before-world-hd.bak"
const worldReceiptName = ".simcity-2013-world.json"

var worldPackages = map[string]string{
	"rw4": "000_Codex_World_RW4.package", "l8": "000_Codex_World_L8.package",
	"decals": "000_Codex_World_Decals.package", "raster": "000_Codex_World_Raster.package",
	"cubemaps": "000_Codex_World_Cubemaps.package",
}

var worldSets = append([]string{"conflicts"}, slices.Sorted(maps.Keys(worldPackages))...)

type worldReceipt struct {
	Overlays map[string]string         `json:"overlays"`
	Archives map[string]archiveReceipt `json:"archives"`
}

type archiveReceipt struct {
	Original string `json:"original"`
	Patched  string `json:"patched"`
}

type setupHD struct {
	game, cacheOption    string
	data, cache, scratch string
	unlockCache          func()
	inputKey, inputs     string
	archives             []sourceArchive
	builds               []setupBuild
	generatedWorld       string
	generatedUI          bool
	runtime              setupRuntime
}

func (h *setupHD) openCache() error {
	if h.unlockCache != nil {
		return nil
	}
	cache, err := setupCachePath(h.cacheOption, h.game)
	if err != nil {
		return setupFieldError{"cache", err}
	}
	unlock, err := lockSetupPath(filepath.Join(cache, ".setup.lock"))
	if err != nil {
		return err
	}
	h.cache, h.unlockCache = cache, unlock
	return nil
}

func (h *setupHD) closeCache() {
	if h.unlockCache != nil {
		h.unlockCache()
	}
}

func (h *setupHD) lockPreparedBuild(build string) error {
	if h.unlockCache != nil {
		return nil
	}
	cache, err := setupCacheLocation(h.cacheOption)
	if err != nil {
		return err
	}
	cache, err = filepath.EvalSymlinks(cache)
	if err == nil && insideGame(cache, build) {
		return h.openCache()
	}
	return nil
}

func setupHash(path string) (string, error) {
	input, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer input.Close()
	digest := sha256.New()
	if _, err := io.Copy(digest, input); err != nil {
		return "", err
	}
	return fmt.Sprintf("%x", digest.Sum(nil)), nil
}

func writeSetupFile(path string, write func(io.Writer) error) error {
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return err
	}
	output, err := os.CreateTemp(filepath.Dir(path), ".setup-")
	if err != nil {
		return err
	}
	defer os.Remove(output.Name())
	if err := errors.Join(write(output), output.Close()); err != nil {
		return err
	}
	return os.Rename(output.Name(), path)
}

func copySetupFile(source, target string) error {
	input, err := os.Open(source)
	if err != nil {
		return err
	}
	defer input.Close()
	return writeSetupFile(target, func(output io.Writer) error {
		_, err := io.Copy(output, input)
		return err
	})
}

func regularFile(path string) bool {
	info, err := os.Lstat(path)
	return err == nil && info.Mode().IsRegular()
}

func detectComponents(data string) map[string]bool {
	_, uiReceiptErr := os.Lstat(filepath.Join(data, uiReceiptName))
	options := map[string]bool{"cleanup": false, "ui": !errors.Is(uiReceiptErr, os.ErrNotExist)}
	offlinePackageName, _, offlineReceiptErr := readOfflineReceipt(filepath.Join(data, offlineReceiptName))
	options[offlineOption] = !errors.Is(offlineReceiptErr, os.ErrNotExist) ||
		regularFile(filepath.Join(data, offlineMod)) || regularFile(filepath.Join(data, offlineWithIntroMod)) ||
		offlineNativePresent(data)
	for _, part := range cleanupParts {
		options[part.id] = part.installed(data)
		if part.id == "cleanup-intro" && offlinePackageName == offlineWithIntroMod {
			options[part.id] = true
		}
		options["cleanup"] = options["cleanup"] || options[part.id]
	}
	receipt, err := readWorldReceipt(filepath.Join(data, worldReceiptName))
	options["world"] = !errors.Is(err, os.ErrNotExist)
	for name := range worldPackages {
		options["world-"+name] = err == nil && receipt.Overlays[name] != ""
	}
	options["world-conflicts"] = err == nil && len(receipt.Archives) != 0
	return options
}

type sourceArchive struct {
	name, path, hash string
	size             uint64
}

func (h *setupHD) resolveInputs(ctx context.Context) error {
	if h.inputKey != "" {
		return nil
	}
	h.runtime.step("Checking the original game archives…")
	entries, err := os.ReadDir(h.data)
	if err != nil {
		return err
	}
	installed, err := readWorldReceipt(filepath.Join(h.data, worldReceiptName))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	files, err := hdSource.ReadDir("ui-hd")
	if err != nil {
		return err
	}
	digest := sha256.New()
	for _, entry := range files {
		content, err := hdSource.ReadFile("ui-hd/" + entry.Name())
		if err != nil {
			return err
		}
		hash := fmt.Sprintf("%x", sha256.Sum256(content))
		// Preserve package keys across staging changes and changes limited to Interface output.
		switch hash {
		case "e00abb61558d744bf0cf67e4f9b740efafc7d031fbba37ae26d834c7736ee3d2", "7464b75be94ea4fcd218e8ba43f4e9fc3ccf7889545028c299ec2acb88cdf5de":
			hash = "f72012d4da653957e62992fa5484252908a90a42ce42e05ee187ca6e80763ade"
		case "48ece4fb03e16967541f705abb33e67a80ddbf76c26537803080233f78e224a3", "543b86fe0b1f3906e6466b014d666d561e1fd9dd76d1dbbd349c5df13d646b47":
			hash = "f72012d4da653957e62992fa5484252908a90a42ce42e05ee187ca6e80763ade"
		case "e8973e8c5da7cf973c01ee8cb6c55470189b3a985064b4d94577801dec42d0fb", "dab582d528b05e720767db55d57582444b51b2391cc2f5cf7be618bb48f45372":
			hash = "1e692bba6ceff73bc2243dca8486fcf65924eb983032abd2ea923f3c7b0c6547"
		case "129db3efa8e3424dabf53150522952a998a2f107aeb48938d0c2a22dbd8f3b4e", "833b295f55552a4810cf1abc4b9b99e75f9674b3e9dacc3bca569c595163d9b1":
			hash = "ffec6b7dfda1fe5a0319441cec0a8a9df4dae198c0d5a314b6078af3b971676c"
		case "80db4e5fe044210cacbacd27b3f7d34f32f3bf369ec86719ebf188a241775a0a", "cd8201df1376e19bb3ba63b7215436f32b5456dd657abfb27c0c15c273759280":
			hash = "2f407f2c11d6a2481811cf91709b42b9be98ee1d799ec7110ea3dffe6c4e0b5d"
		case "1025a17abcd0bf4b9ea69352652275dd877fec296c2ca5572ead494909391eee":
			hash = "56c6e4521313c5e59a7066e6a5f909e1a61d3415cd906a20783d74639de463fd"
		case "60e9e8a4602204a9f8736c7a9229e88e4048e002be147ac6b7308d191515822f", "0b7a357b6e0c45db619fcd0e994322634caa2ccd9909a6cd824461683a8d2206":
			hash = "56c6e4521313c5e59a7066e6a5f909e1a61d3415cd906a20783d74639de463fd"
		case "f7047bc5a52b47898178dd4986fed52dfc855393e20cb287e418ce5e6cab1f3a":
			hash = "bf2250611f571d898d46b5496f4f6c67e870238d39652dc313882e2975e017cf"
		}
		fmt.Fprintf(digest, "%s %s\n", entry.Name(), hash)
	}
	for _, entry := range entries {
		if err := ctx.Err(); err != nil {
			return err
		}
		name := entry.Name()
		if !strings.HasPrefix(name, "SimCity") || !strings.HasSuffix(name, ".package") || strings.HasPrefix(name, "SimCity_Audio_") {
			continue
		}
		original := filepath.Join(h.data, name)
		archive, owned := installed.Archives[name]
		if owned && regularFile(original+worldBackup) {
			original += worldBackup
		}
		info, err := os.Stat(original)
		if err != nil {
			return err
		}
		hash, err := setupHash(original)
		if err != nil {
			return err
		}
		if owned && hash != archive.Original {
			return fmt.Errorf("unexpected archive SHA-256: %s. Restore the original game archive or its backup and retry", original)
		}
		h.archives = append(h.archives, sourceArchive{name, original, hash, uint64(info.Size())})
		fmt.Fprintf(digest, "%s %s\n", name, hash)
	}
	h.inputKey = fmt.Sprintf("%x", digest.Sum(nil))
	return nil
}

func (h *setupHD) stageInputs(ctx context.Context, reservations []setupSpaceRequest) error {
	h.inputs = filepath.Join(h.scratch, "game")
	sourceDir := filepath.Join(h.inputs, "SimCityData")
	if err := os.MkdirAll(sourceDir, 0700); err != nil {
		return err
	}
	var copies []sourceArchive
	var copyBytes uint64
	for _, archive := range h.archives {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := os.Link(archive.path, filepath.Join(sourceDir, archive.name)); err != nil {
			copies = append(copies, archive)
			copyBytes += archive.size
		}
	}
	if err := checkSetupSpace(append(reservations, setupSpaceRequest{sourceDir, "temporary original archives", copyBytes})...); err != nil {
		return err
	}
	for _, archive := range copies {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := copySetupFile(archive.path, filepath.Join(sourceDir, archive.name)); err != nil {
			return err
		}
	}
	for _, archive := range h.archives {
		if err := ctx.Err(); err != nil {
			return err
		}
		target := filepath.Join(sourceDir, archive.name)
		if err := checkSetupState(target, archive.hash); err != nil {
			return fmt.Errorf("game archive changed while staging it: %s: %w", archive.path, err)
		}
	}
	return nil
}

var errSetupBuildNeeded = errors.New("texture build required")

type setupBuild struct {
	component, target          string
	sets                       []string
	packageBytes, textureBytes uint64
	invalidWorldBuild          error
}

func (b setupBuild) imageFolder() string {
	if b.component == "ui" {
		return interfaceTextureFolder
	}
	return worldTextureFolder
}

func cachedWorldReceipt(target string) (worldReceipt, error) {
	if _, err := os.Lstat(target); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return worldReceipt{}, nil
		}
		return worldReceipt{}, err
	}
	path := filepath.Join(target, "install.json")
	info, err := os.Lstat(path)
	if err != nil {
		return worldReceipt{}, err
	}
	if !info.Mode().IsRegular() {
		return worldReceipt{}, &os.PathError{Op: "validate", Path: path, Err: errors.New("expected a regular file")}
	}
	return readWorldReceipt(path)
}

func worldCacheRecovery(target string, err error) error {
	return fmt.Errorf("%w. Move only the cached World build at \"%s\" aside and retry Setup with the same cache to reuse its images", err, target)
}

func (h *setupHD) checkWorldCacheRecovery(target string) error {
	// Automatic recovery must not write through aliases below the selected cache.
	parent := filepath.Dir(target)
	resolved, err := filepath.EvalSymlinks(parent)
	if err != nil {
		return err
	}
	data, err := filepath.EvalSymlinks(h.data)
	if err != nil {
		return err
	}
	if resolved != parent || insideGame(data, target) || insideGame(target, data) {
		return fmt.Errorf("unsafe World cache location: %s", target)
	}
	info, err := os.Lstat(target)
	if err == nil && !info.IsDir() {
		return fmt.Errorf("expected a World build directory: %s", target)
	}
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

func (h *setupHD) buildRoot(ctx context.Context) (string, error) {
	if err := h.openCache(); err != nil {
		return "", err
	}
	if err := h.resolveInputs(ctx); err != nil {
		return "", err
	}
	return filepath.Join(h.cache, "Packages", h.inputKey), nil
}

func (h *setupHD) findWorldBuild(ctx context.Context, wanted map[string]bool, plan func(worldReceipt) (worldBuildPlan, error)) (worldBuildPlan, error) {
	check := func(target string) (candidate worldBuildPlan, problem, err error) {
		manifest, problem := cachedWorldReceipt(target)
		if problem != nil || len(manifest.Archives)+len(manifest.Overlays) == 0 {
			return worldBuildPlan{}, problem, nil
		}
		candidate, err = plan(manifest)
		if err != nil {
			return worldBuildPlan{}, nil, err
		}
		if problem := candidate.checkSources(target); problem != nil {
			return worldBuildPlan{}, problem, nil
		}
		return candidate, nil, nil
	}
	if h.generatedWorld != "" {
		candidate, problem, err := check(h.generatedWorld)
		if problem != nil {
			return worldBuildPlan{}, worldCacheRecovery(h.generatedWorld, problem)
		}
		if err == nil && candidate.folder == "" {
			err = fmt.Errorf("generated World build is missing: %s", h.generatedWorld)
		}
		return candidate, err
	}
	root, err := h.buildRoot(ctx)
	if err != nil {
		return worldBuildPlan{}, err
	}
	full := filepath.Join(root, "world")
	candidate, problem, err := check(full)
	if err != nil || candidate.folder != "" {
		return candidate, err
	}
	sets := slices.Sorted(maps.Keys(wanted))
	build := setupBuild{component: "world", sets: sets, target: full, invalidWorldBuild: problem}
	if len(sets) < len(worldSets) {
		build.target = filepath.Join(root, "world-"+strings.Join(sets, "-"))
		candidate, build.invalidWorldBuild, err = check(build.target)
		if err != nil {
			return worldBuildPlan{}, err
		}
		if build.invalidWorldBuild == nil {
			if candidate.folder != "" {
				if problem != nil {
					h.runtime.step(fmt.Sprintf("%v. Setup will use the World build at %q.", problem, build.target))
				}
				return candidate, nil
			}
			if problem != nil {
				if err := h.checkWorldCacheRecovery(build.target); err != nil {
					return worldBuildPlan{}, worldCacheRecovery(full, errors.Join(problem, err))
				}
			}
		}
	}
	if problem := build.invalidWorldBuild; problem != nil {
		var pathErr *os.PathError
		if errors.As(problem, &pathErr) {
			return worldBuildPlan{}, worldCacheRecovery(build.target, problem)
		}
		if err := h.checkWorldCacheRecovery(build.target); err != nil {
			return worldBuildPlan{}, worldCacheRecovery(build.target, errors.Join(problem, err))
		}
		h.runtime.step(fmt.Sprintf("%v. Setup will rebuild this World package using cached images where available.", problem))
	}
	return worldBuildPlan{}, h.queueBuild(build)
}

func (h *setupHD) queueBuild(build setupBuild) error {
	// Early headroom for the selected outputs. The final staging check uses actual sizes.
	if build.component == "ui" {
		build.packageBytes, build.textureBytes = 512*setupMiB, 1024*setupMiB
	}
	for _, set := range build.sets {
		switch set {
		case "conflicts":
			for _, archive := range h.archives {
				build.packageBytes += archive.size
			}
			build.textureBytes += 256 * setupMiB
		case "rw4":
			build.packageBytes += 3072 * setupMiB
			build.textureBytes += 6144 * setupMiB
		default:
			build.packageBytes += 512 * setupMiB
			build.textureBytes += 1024 * setupMiB
		}
	}
	h.builds = append(h.builds, build)
	return errSetupBuildNeeded
}

func (h *setupHD) generateBuilds(ctx context.Context, known []setupFileChange) error {
	if len(h.builds) == 0 {
		return nil
	}
	gameBytes, err := setupStagingBytes(known)
	if err != nil {
		return err
	}
	h.scratch, err = os.MkdirTemp(h.cache, ".setup-build-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(h.scratch)
	h.runtime.dependencies = filepath.Join(h.cache, "SetupDependencies")
	h.runtime.scripts = filepath.Join(h.scratch, "scripts")
	h.runtime.temp = filepath.Join(h.scratch, "runtime")
	builds := h.builds
	needsInterface := slices.ContainsFunc(builds, func(build setupBuild) bool { return build.component == "ui" })
	reservations := func() []setupSpaceRequest {
		total := gameBytes
		var requests []setupSpaceRequest
		for _, build := range builds {
			total += build.packageBytes
			requests = append(requests,
				setupSpaceRequest{filepath.Dir(build.target), "generated " + build.component + " packages", build.packageBytes},
				setupSpaceRequest{filepath.Join(h.cache, build.imageFolder()), build.component + " texture cache", build.textureBytes / 3})
		}
		return append(requests, setupSpaceRequest{h.data, "staged game files", total})
	}
	h.runtime.reserve = reservations
	h.runtime.step("Checking available disk space…")
	if err := h.stageInputs(ctx, append(reservations(), h.runtime.pythonSpace(needsInterface)...)); err != nil {
		return err
	}
	if err := h.runtime.prepare(ctx, needsInterface); err != nil {
		return err
	}
	for len(builds) > 0 {
		build := builds[0]
		if err := checkSetupSpace(reservations()...); err != nil {
			return err
		}
		if build.invalidWorldBuild != nil {
			if err := h.moveInvalidWorldBuild(build.target); err != nil {
				return worldCacheRecovery(build.target, errors.Join(build.invalidWorldBuild, err))
			}
		}
		h.runtime.step("Preparing " + build.component + " textures from the cache…")
		err := h.runBuild(ctx, build, "--cached-only")
		var commandError *exec.ExitError
		if errors.As(err, &commandError) && commandError.ExitCode() == 3 {
			cacheSpace := setupSpaceRequest{filepath.Join(h.cache, upscaledTextureFolder), "upscaled image cache", build.textureBytes}
			if build.component == "ui" {
				cacheSpace.size *= 2 // Interface PNGs can generate separate native RGB and alpha results.
			}
			device, err := h.runtime.prepareInference(ctx, cacheSpace)
			if err != nil {
				return err
			}
			if err := h.runtime.checkSpace(cacheSpace); err != nil {
				return err
			}
			h.runtime.step("Upscaling " + build.component + " textures…")
			err = h.runBuild(ctx, build, "--device", device)
			if err != nil {
				return err
			}
		} else if err != nil {
			return err
		}
		size, err := setupBuildSize(build.target)
		if err != nil {
			return err
		}
		gameBytes += size
		if build.component == "world" {
			h.generatedWorld = build.target
		} else {
			h.generatedUI = true
		}
		builds = builds[1:]
	}
	return nil
}

func (h *setupHD) moveInvalidWorldBuild(target string) error {
	if err := h.checkWorldCacheRecovery(target); err != nil {
		return err
	}
	backup, err := os.MkdirTemp(filepath.Dir(target), ".invalid-world-")
	if err != nil {
		return err
	}
	saved := filepath.Join(backup, filepath.Base(target))
	if err := os.Rename(target, saved); err != nil {
		_ = os.Remove(backup)
		return err
	}
	h.runtime.step(fmt.Sprintf("Moved the invalid World build to \"%s\". Setup can retry with the same image cache.", saved))
	return nil
}

func (h *setupHD) runBuild(ctx context.Context, build setupBuild, options ...string) error {
	args := []string{build.component, "--game", h.inputs, "--cache", h.cache, "--output", build.target,
		"--weights", filepath.Join(h.runtime.dependencies, modelZIP)}
	parent := filepath.Dir(build.target)
	if err := os.MkdirAll(parent, 0755); err != nil {
		return err
	}
	workFlag, prefix := "--ui-work-dir", ".ui-build-"
	if build.component == "world" {
		workFlag, prefix = "--world-work-dir", ".world-build-"
	}
	// Stage on each destination volume and remove only this attempt's work after Python exits.
	packageWork, err := os.MkdirTemp(parent, prefix)
	if err != nil {
		return err
	}
	defer removeSetupBuildWork(packageWork)
	args = append(args, workFlag, packageWork)
	imageWorkName := ".image-build-" + rand.Text()
	for _, folder := range []string{build.imageFolder(), upscaledTextureFolder} {
		// Python creates the directory only if it has an image to write.
		imageWork := filepath.Join(h.cache, folder, imageWorkName)
		defer removeSetupBuildWork(imageWork)
		args = append(args, "--image-work-dir", imageWork)
	}
	if len(build.sets) > 0 {
		args = append(args, "--sets")
		args = append(args, build.sets...)
	}
	return h.runtime.buildTextures(ctx, append(args, options...)...)
}

func removeSetupBuildWork(path string) {
	if err := os.RemoveAll(path); err != nil {
		fmt.Fprintf(os.Stderr, "Removing build workspace: %v\n", err)
	}
}

func setupBuildSize(path string) (uint64, error) {
	var size uint64
	err := filepath.WalkDir(path, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.Type().IsRegular() {
			info, err := entry.Info()
			if err != nil {
				return err
			}
			size += uint64(info.Size())
		}
		return nil
	})
	return size, err
}

func readWorldReceipt(path string) (manifest worldReceipt, err error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return manifest, err
	}
	defer func() {
		if err != nil {
			err = fmt.Errorf("invalid World manifest \"%s\": %w", path, err)
		}
	}()
	if err := json.Unmarshal(data, &manifest); err != nil {
		return manifest, err
	}
	if len(manifest.Archives)+len(manifest.Overlays) == 0 {
		return manifest, errors.New("no World sets")
	}
	for name, hash := range manifest.Archives {
		if !validSetupHash(hash.Original) || !validSetupHash(hash.Patched) || hash.Original == hash.Patched {
			return manifest, fmt.Errorf("invalid World archive checksums for %s", name)
		}
		if !worldArchiveName(name) {
			return manifest, fmt.Errorf("unexpected World archive name %q", name)
		}
	}
	for name, hash := range manifest.Overlays {
		if !validSetupHash(hash) {
			return manifest, fmt.Errorf("invalid World overlay checksum for %s", name)
		}
		if worldPackages[name] == "" {
			return manifest, fmt.Errorf("unknown World set %q", name)
		}
	}
	return manifest, nil
}

func readPreparedWorldReceipt(build string) (worldReceipt, error) {
	manifest, err := readWorldReceipt(filepath.Join(build, "install.json"))
	if err != nil {
		return manifest, preparedWorldBuildError(err)
	}
	return manifest, nil
}

func preparedWorldBuildError(err error) error {
	return setupFieldError{"world-build", fmt.Errorf("%w. Select a valid prepared World build or clear the prepared build path to let Setup build World with the existing image cache", err)}
}

func validSetupHash(hash string) bool {
	_, err := hex.DecodeString(hash)
	return len(hash) == 2*sha256.Size && err == nil && hash == strings.ToLower(hash)
}

func (m worldReceipt) sets() []string {
	names := slices.Sorted(maps.Keys(m.Overlays))
	if len(m.Archives) > 0 {
		names = append(names, "conflicts")
	}
	return names
}

func (m worldReceipt) selectSets(selected map[string]bool, keep bool) worldReceipt {
	result := worldReceipt{Overlays: map[string]string{}, Archives: map[string]archiveReceipt{}}
	for name, hash := range m.Overlays {
		if selected[name] == keep {
			result.Overlays[name] = hash
		}
	}
	if selected["conflicts"] == keep {
		maps.Copy(result.Archives, m.Archives)
	}
	return result
}

type worldBuildPlan struct {
	folder  string
	receipt worldReceipt
	files   []setupFileChange
}

func (p *worldBuildPlan) checkSources(build string) error {
	for i := range p.files {
		change := &p.files[i]
		if change.reuse {
			continue // The original backup comes from the game, not the build.
		}
		change.source = filepath.Join(build, change.Name)
		hash, err := setupFileState(change.source)
		if err != nil {
			return err
		}
		if hash == "" {
			return fmt.Errorf("missing World build package: %s", change.source)
		}
		if hash != change.After {
			return fmt.Errorf("unexpected SHA-256 for World build package: %s", change.source)
		}
	}
	p.folder = build
	return nil
}

// Reuse live checks across candidates. The transaction rechecks before applying changes.
type worldFileStates map[string]string

func (states worldFileStates) read(path string) (string, error) {
	if hash, ok := states[path]; ok {
		return hash, nil
	}
	hash, err := setupFileState(path)
	if err == nil {
		states[path] = hash
	}
	return hash, err
}

func (h *setupHD) planWorld(ctx context.Context, wanted map[string]bool, prepared string) ([]setupFileChange, error) {
	receipt := filepath.Join(h.data, worldReceiptName)
	before, err := setupFileState(receipt)
	if err != nil {
		return nil, err
	}
	old, err := readWorldReceipt(receipt)
	if err != nil && (before != "" || !errors.Is(err, os.ErrNotExist)) {
		return nil, fmt.Errorf("%w. Restore the Setup installation record from a backup before retrying", err)
	}
	desired := old.selectSets(wanted, true)
	removed := old.selectSets(wanted, false)
	states := make(worldFileStates)
	removeFiles, err := states.planWorldFiles(h.data, removed, false)
	if err != nil {
		return nil, err
	}
	repairs, err := states.planWorldFiles(h.data, desired, true)
	if err != nil {
		return nil, err
	}
	var build worldBuildPlan
	if len(wanted) > 0 && (prepared != "" || len(desired.sets()) != len(wanted) || len(repairs) > 0) {
		if err := checkWorldInstallTargets(h.data, wanted, old); err != nil {
			return nil, err
		}
		plan := func(manifest worldReceipt) (worldBuildPlan, error) {
			incoming := manifest.selectSets(wanted, true)
			if len(incoming.sets()) == 0 {
				return worldBuildPlan{}, errors.New("The build has none of the selected world texture sets.")
			}
			for name, hash := range incoming.Overlays {
				if previous, ok := old.Overlays[name]; ok && previous != hash {
					return worldBuildPlan{}, errors.New("Remove the installed world texture set before replacing it with a different build.")
				}
			}
			if len(old.Archives) > 0 && len(incoming.Archives) > 0 && !maps.Equal(old.Archives, incoming.Archives) {
				return worldBuildPlan{}, errors.New("Remove the installed shared world textures before replacing them with a different build.")
			}
			files, err := states.planWorldFiles(h.data, incoming, true)
			return worldBuildPlan{receipt: incoming, files: files}, err
		}
		if prepared == "" {
			build, err = h.findWorldBuild(ctx, wanted, plan)
			if err != nil {
				return nil, err
			}
		} else {
			if err := h.lockPreparedBuild(prepared); err != nil {
				return nil, err
			}
			manifest, err := readPreparedWorldReceipt(prepared)
			if err != nil {
				return nil, err
			}
			build, err = plan(manifest)
			if err != nil {
				return nil, err
			}
			if err := build.checkSources(prepared); err != nil {
				return nil, preparedWorldBuildError(err)
			}
		}
		// A build may omit a selected set when it contains no supported resources.
		// Keep any already-installed selected set that the new build omits.
		maps.Copy(desired.Overlays, build.receipt.Overlays)
		maps.Copy(desired.Archives, build.receipt.Archives)
	}

	changes := append(removeFiles, build.files...)
	if len(removed.sets()) == 0 && build.folder == "" {
		return changes, nil
	}
	if len(desired.sets()) == 0 {
		if before != "" {
			changes = append(changes, setupRemoval(worldReceiptName, before))
		}
		return changes, nil
	}
	content, err := json.MarshalIndent(desired, "", "  ")
	if err != nil {
		return nil, err
	}
	record := setupBytesChange(worldReceiptName, before, append(content, '\n'))
	if record.Before != record.After {
		changes = append(changes, record)
	}
	return changes, nil
}

func checkWorldInstallTargets(data string, wanted map[string]bool, owned worldReceipt) error {
	for _, set := range slices.Sorted(maps.Keys(worldPackages)) {
		if !wanted[set] || owned.Overlays[set] != "" {
			continue
		}
		path := filepath.Join(data, worldPackages[set])
		if err := checkUnownedPackage(path); err != nil {
			return err
		}
	}
	if wanted["conflicts"] {
		entries, err := os.ReadDir(data)
		if err != nil {
			return err
		}
		for _, entry := range entries {
			name, isBackup := strings.CutSuffix(entry.Name(), worldBackup)
			if isBackup && worldArchiveName(name) && owned.Archives[name].Original == "" {
				return fmt.Errorf("Setup found an archive backup it does not own: %s. Restore the game archives and move this backup out of the game folder, or select a different game folder", filepath.Join(data, entry.Name()))
			}
		}
	}
	return nil
}

func checkUnownedPackage(path string) error {
	_, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	return fmt.Errorf("Setup found a package it does not own: %s. Move the package out of the game folder or select a different game folder", path)
}

func (states worldFileStates) planWorldFiles(data string, manifest worldReceipt, install bool) ([]setupFileChange, error) {
	var changes []setupFileChange
	for _, name := range slices.Sorted(maps.Keys(manifest.Archives)) {
		hashes := manifest.Archives[name]
		target := filepath.Join(data, name)
		backupName := name + worldBackup
		backup := filepath.Join(data, backupName)
		current, err := states.read(target)
		if err != nil {
			return nil, err
		}
		saved, err := states.read(backup)
		if err != nil {
			return nil, err
		}
		if current != hashes.Original && current != hashes.Patched && (install || current != "" || saved != hashes.Original) {
			return nil, fmt.Errorf("unexpected archive SHA-256: %s. Restore the original game archives with Repair in the EA app and retry", target)
		}
		if saved != "" && saved != hashes.Original {
			return nil, fmt.Errorf("Setup could not verify the original archive backup: %s. Restore a verified copy of this backup, or use Repair in the EA app and then move the damaged backup out of the game folder before retrying", backup)
		}
		if saved == "" && current == hashes.Patched {
			return nil, fmt.Errorf("Setup could not find the original archive backup: %s. Restore the backup or use Repair in the EA app and retry", backup)
		}
		if install && current == hashes.Original {
			if saved == "" {
				changes = append(changes, setupSourceChange(backupName, "", hashes.Original, target, true))
			}
			changes = append(changes, setupSourceChange(name, current, hashes.Patched, "", false))
		}
		if !install && saved != "" {
			if current != hashes.Original {
				changes = append(changes, setupSourceChange(name, current, hashes.Original, backup, true))
			}
			changes = append(changes, setupRemoval(backupName, saved))
		}
	}
	for _, set := range slices.Sorted(maps.Keys(manifest.Overlays)) {
		name := worldPackages[set]
		want := manifest.Overlays[set]
		path := filepath.Join(data, name)
		have, err := states.read(path)
		if err != nil {
			return nil, err
		}
		switch {
		case have != "" && have != want:
			return nil, fmt.Errorf("unexpected overlay SHA-256: %s. Restore the verified package, or move the changed package out of the game folder before retrying", path)
		case have != "" && !install:
			changes = append(changes, setupRemoval(name, have))
		case have == "" && install:
			changes = append(changes, setupSourceChange(name, "", want, "", false))
		}
	}
	return changes, nil
}

func verifyInterface(path string) error {
	manifest, err := hdSource.ReadFile("ui-hd/ui-manifest.json")
	if err != nil {
		return err
	}
	var rows []struct {
		Kind, Group, Instance uint32
	}
	if err := json.Unmarshal(manifest, &rows); err != nil {
		return err
	}
	expected := make(map[resourceID]bool)
	for _, row := range rows {
		expected[resourceID{row.Kind, row.Group, row.Instance}] = true
	}
	var unexpected bool
	_, err = readPackageRecords(path, func(id resourceID) bool {
		if !expected[id] {
			unexpected = true
		}
		delete(expected, id)
		return false
	}, true)
	if err != nil {
		return fmt.Errorf("invalid interface texture package \"%s\": %w", path, err)
	}
	if unexpected || len(expected) != 0 {
		return fmt.Errorf("incomplete interface texture package: %s", path)
	}
	return nil
}

func (h *setupHD) planUI(ctx context.Context, enabled, present bool, prepared string) ([]setupFileChange, error) {
	target := filepath.Join(h.data, uiPackage)
	receipt := filepath.Join(h.data, uiReceiptName)
	if !enabled && !present {
		return nil, nil
	}
	if !present {
		if err := checkUnownedPackage(target); err != nil {
			return nil, err
		}
	}
	current, err := setupFileState(target)
	if err != nil {
		return nil, err
	}
	beforeReceipt, err := setupFileState(receipt)
	if err != nil {
		return nil, err
	}
	if present {
		content, err := os.ReadFile(receipt)
		if err != nil {
			return nil, err
		}
		expected := strings.TrimSpace(string(content))
		if !validSetupHash(expected) {
			return nil, fmt.Errorf("invalid Setup interface receipt: %s. Restore the installation record from a backup before retrying", receipt)
		}
		if current != "" && expected != current {
			return nil, fmt.Errorf("the installed interface package differs from its receipt: %s. Restore the verified package, or move the changed package out of the game folder before retrying", target)
		}
	}
	if enabled && current != "" && prepared == "" {
		return nil, nil
	}
	if !enabled {
		changes := []setupFileChange{setupRemoval(uiReceiptName, beforeReceipt)}
		if current != "" {
			changes = append(changes, setupRemoval(uiPackage, current))
		}
		return changes, nil
	}

	source := filepath.Join(prepared, uiPackage)
	var expected string
	if prepared == "" {
		root, err := h.buildRoot(ctx)
		if err != nil {
			return nil, err
		}
		root = filepath.Join(root, "interface-alpha-weighted")
		source = filepath.Join(root, uiPackage)
		expected, err = setupFileState(source)
		if err != nil {
			return nil, err
		}
		if expected == "" {
			if h.generatedUI {
				return nil, fmt.Errorf("generated interface texture package is missing: %s", source)
			}
			return nil, h.queueBuild(setupBuild{component: "ui", target: source})
		}
		if err := verifyInterface(source); err != nil {
			var pathErr *os.PathError
			if h.generatedUI || errors.As(err, &pathErr) {
				return nil, err
			}
			// The builder replaces the file atomically. Keep the old entry if preparation pauses.
			parent, resolveErr := filepath.EvalSymlinks(root)
			if resolveErr != nil {
				return nil, errors.Join(err, resolveErr)
			}
			if parent != root || insideGame(h.game, source) {
				return nil, fmt.Errorf("%w. Unsafe Interface cache location: %s", err, source)
			}
			h.runtime.step(fmt.Sprintf("%v. Setup will rebuild this Interface package using cached images where available.", err))
			return nil, h.queueBuild(setupBuild{component: "ui", target: source})
		}
	} else {
		if err := h.lockPreparedBuild(prepared); err != nil {
			return nil, err
		}
		expected, err = setupFileState(source)
		if err != nil {
			return nil, setupFieldError{"ui-build", err}
		}
		if err := verifyInterface(source); err != nil {
			return nil, setupFieldError{"ui-build", err}
		}
	}
	if current != "" && current != expected {
		return nil, fmt.Errorf("The prepared interface package at \"%s\" differs from the installed package at \"%s\". Remove the installed interface component before replacing it.", source, target)
	}
	var changes []setupFileChange
	if current == "" {
		changes = append(changes, setupSourceChange(uiPackage, "", expected, source, false))
	}
	record := setupBytesChange(uiReceiptName, beforeReceipt, []byte(expected+"\n"))
	if record.Before != record.After {
		changes = append(changes, record)
	}
	return changes, nil
}
