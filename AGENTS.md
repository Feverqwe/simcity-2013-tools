# AGENTS.md

Agent guide for SimCity 2013 Tools. Public usage lives in [README.md](README.md) and the [HD builder guide](ui-hd/README.md).

| Task | Start here |
| --- | --- |
| Cleanup, package generation, install or rollback | [main.go](main.go), [dbpf.go](dbpf.go) |
| Graphical setup and portable Windows packaging | [installer build guide](installer/README.md) |
| Intro, black screen or menu loading | [intro.go](intro.go), [launch history](docs/agent-memory.md#cleanup-and-launch) |
| 4K interface scale | [preferences.go](preferences.go) |
| HD UI, model weights or texture seams | [build.py](ui-hd/build.py), [UI manifest](ui-hd/ui-manifest.json), [HD UI findings](docs/agent-memory.md#hd-ui) |
| World texture formats or archive precedence | [world.py](ui-hd/world.py), [HD World findings](docs/agent-memory.md#hd-world) |
| Interrupted World install or uninstall | [install-world.py](ui-hd/install-world.py), [regression catalog](docs/agent-memory.md#regression-catalog) |
| Run archive and HD builder checks in WSL | [SimCity 2013 WSL skill](skills/simcity-2013-wsl/SKILL.md) |
| Releases | [release workflow](.github/workflows/release.yml) |

## Repository and releases

- The remote is `Feverqwe/simcity-2013-tools`. A local checkout may still be named `simcity-cleanup`. Check `git remote -v` and `git status --short --branch` before choosing a checkout.
- Preserve unrelated changes. Commit, push or tag only as requested. Check the live release and tags before release work.
- A `v*` tag triggers the Windows release. Keep game assets, model weights, caches, captures and machine-specific data out of Git and release archives.

## Verification

- Run `git diff --check`. For documentation changes, also verify affected links and command examples. For Go changes, run `go vet ./...` and check the affected command or build. For Python changes, exercise the affected CLI and check both entry points if their shared code changes.
- Select scenarios from the [regression catalog](docs/agent-memory.md#regression-catalog) based on observable behavior and risk. Use clean archive copies for World builds and disposable game copies for installer tests.
- Use Windows for EA app startup, Windows-specific installer behavior and in-game rendering. Launch the interactive game only with explicit user authorization. Close it before changing packages. Compare at the same UI scale or, for world effects, the same camera position, zoom and time of day. Check flashing effects over a full cycle.
- Report archive checks, installer checks and gameplay results according to what was exercised. For repeatable comparisons, save the revision, local changes, commands and relevant SHA-256 values with the local report. Reuse results when their inputs and dependencies still match. Record durable findings in [engineering memory](docs/agent-memory.md).

## Local files and builds

- Use the ignored `build/` in the current checkout for local builds, logs, captures and temporary files. Reuse the runner's project build directory. Give each scenario a stable location, with distinct subdirectories when results must coexist.
- Keep writable outputs separate per checkout, reuse shared read-only inputs and caches, lock shared build paths during concurrent work, and give temporary transfers unique names.
- After checks, remove task-owned temporary transfers, unpacked fixtures and duplicate results locally and on the runner. Preserve active runs, baselines, caches and artifacts needed for installation or rollback.
