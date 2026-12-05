#!/bin/sh
set -eu
root=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
cd "$root"
runner_env=./project-local/installer/runner.env
if [ ! -f "$runner_env" ]; then
    runner_env=./build/installer/runner.env
fi
if [ -f "$runner_env" ]; then
    set -a
    . "$runner_env"
    set +a
fi
exec python3 scripts/build_installer.py "$@"
