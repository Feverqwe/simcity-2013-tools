# AGENTS.md

Public usage lives in the [project README](README.md) and the [manual HD builder guide](ui-hd/README.md). Keep those guides focused on supported workflows and recovery. Record durable engineering findings and verification scenarios in [engineering memory](docs/agent-memory.md).

| Task | Start here |
| --- | --- |
| Cleanup, package generation or removal | [main.go](main.go), [dbpf.go](dbpf.go) |
| Setup component selection, installation or texture transfer | [setup.go](setup.go), [setup_hd.go](setup_hd.go), [setup_texture_archive.go](setup_texture_archive.go) |
| Graphical setup and portable Windows packaging | [installer build guide](installer/README.md), [Qt frontend contract](installer/qt/README.md) |
| Intro, black screen or menu loading | [intro.go](intro.go), [launch history](docs/agent-memory.md#cleanup-and-launch) |
| 4K interface scale | [preferences.go](preferences.go) |
| HD UI, model weights or texture seams | [build.py](ui-hd/build.py), [UI manifest](ui-hd/ui-manifest.json), [HD UI findings](docs/agent-memory.md#hd-ui) |
| World texture formats or archive precedence | [world.py](ui-hd/world.py), [HD World findings](docs/agent-memory.md#hd-world) |
| Interrupted World install or uninstall | [install-world.py](ui-hd/install-world.py), [regression catalog](docs/agent-memory.md#regression-catalog) |

## Repository and releases

- Check `git status --short --branch` and `git remote -v` before editing. Preserve unrelated changes. Commit, push or tag only as requested.
- Check the live releases and tags before release work. A `v*` tag triggers the [Windows release workflow](.github/workflows/release.yml). Keep game assets, model weights, caches, captures and machine-specific data out of Git and release archives.

## Verification

- Run `git diff --check`. Verify changed documentation links and command examples. For Go changes, run `go vet ./...` and exercise the affected command or build. Check the separate `installer` module on Windows when its Go code changes. For Python changes, exercise `build.py` or `install-world.py` as applicable, and exercise both when shared code changes.
- Choose scenarios from the [regression catalog](docs/agent-memory.md#regression-catalog). Use clean archive copies for World builds and disposable game copies for installer checks. For archive and builder checks on the Windows runner, use the [WSL guide](skills/simcity-2013-wsl/SKILL.md).
- Use Windows for EA app startup, Windows-specific installer checks and in-game rendering. Launch the game only with explicit user authorization and close it before changing packages. Keep the UI scale or the world camera position, zoom and time of day consistent across captures. Check flashing effects over a full cycle.
- Report which archive, installer and gameplay checks ran. For repeatable comparisons, save the revision, local changes, commands and relevant SHA-256 values. Reuse results when inputs and dependencies still match.

## Local files and builds

- Use the ignored `build/` for local outputs and the runner's project build directory for remote outputs. Use separate output directories per checkout and per concurrent run. Reuse read-only inputs and caches, lock shared paths before writing, and give transfers unique names.
- After checks, remove task-owned transfers, unpacked fixtures and duplicates. Preserve active runs, baselines, caches and files needed for installation or rollback.
