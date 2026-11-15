---
name: simcity-2013-wsl
description: Run SimCity 2013 archive diagnostics, HD texture builds, and installer checks in WSL on the project's Windows runner.
---

# SimCity 2013 WSL runner

Set `SC2013_WSL_RUNNER` to the project's Windows SSH target or configured SSH alias. The helper uses OpenSSH configuration and known hosts. Set `SC2013_WSL_SSH_KEY` to select a key and `SC2013_WSL_DISTRO` to override `Ubuntu-24.04`.

From the checkout, run a command with literal arguments or pass a local Bash script for pipelines and multi-step checks. Set `SC2013_WSL_BUILD` to the existing WSL project build directory for the second example.

```sh
python3 skills/simcity-2013-wsl/scripts/wsl_runner.py -- printf '%s\n' 'WSL ready'
python3 skills/simcity-2013-wsl/scripts/wsl_runner.py --cwd "$SC2013_WSL_BUILD" --script build/check-world.sh
```

The helper streams the script over SSH and returns the remote exit status. For World builds, reuse the runner's model and texture cache and use clean game archives. Follow [the project verification guide](../../AGENTS.md#verification) for installer and gameplay checks.
