---
name: simcity-2013-wsl
description: Run SimCity 2013 archive diagnostics, HD texture builds, and installer checks in WSL on the project's Windows runner.
---

# SimCity 2013 WSL runner

Run the helper from the repository root with Python 3.8+ and OpenSSH. Set `SC2013_WSL_RUNNER` to the Windows SSH target or configured alias. The connection uses key-based authentication and requires a known host key. Set `SC2013_WSL_SSH_KEY` to select a key and `SC2013_WSL_DISTRO` to override `Ubuntu-24.04`.

Pass a single command as literal arguments after `--`. For pipelines or multiple steps, pass a local Bash script via `--script`. Commands start in the WSL user's home directory unless you pass `--cwd` with an existing WSL path.

```sh
python3 skills/simcity-2013-wsl/scripts/wsl_runner.py -- printf '%s\n' 'WSL ready'
python3 skills/simcity-2013-wsl/scripts/wsl_runner.py --script /dev/stdin <<'BASH'
set -eu
pwd
python3 --version
BASH
```

The helper returns the remote exit status. For World builds, reuse the runner's model and texture cache. Follow the [project verification guide](../../AGENTS.md#verification) for archive, installer and gameplay checks. For the portable installer build, use the [Windows runner instructions](../../installer/README.md#build-on-a-windows-runner).
