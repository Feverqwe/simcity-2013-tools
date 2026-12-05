---
name: simcity-2013-wsl
description: Run SimCity 2013 archive diagnostics, HD texture builds, and installer checks in WSL on the project's Windows runner.
---

# SimCity 2013 WSL runner

Use the configured `runner` CLI from the repository root. Check available distributions with `runner wsl-list`. When several are registered, select one with `--distro` or set the project's distribution in the runner profile.

Sync source files with `runner sync wsl`. Use `runner sync wsl --dry-run` to preview the files. The default selection follows Git ignores. If you need ignored files for a check, review the selection with `--source`, `--all`, and `--dry-run` before transferring.

Commands start in the WSL project workspace on the mounted `R:` volume. Use `--cwd` for a subdirectory within that workspace. For pipelines or multiple steps, use `-c` or pass a local Bash script via `--script`.

```sh
runner wsl printf '%s\n' 'WSL ready'
runner wsl --script - <<'BASH'
set -eu
pwd
python3 --version
BASH
```

The helper returns the remote exit status. For World builds, reuse the runner's model and texture cache. Follow the [project verification guide](../../AGENTS.md#verification) for archive, installer and gameplay checks. For the portable installer build, use the [Windows runner instructions](../../installer/README.md#build-on-a-windows-runner).
