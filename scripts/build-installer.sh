#!/bin/sh
set -eu
root=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
cd "$root"
if [ -f build/installer/runner.env ]; then
    set -a
    . ./build/installer/runner.env
    set +a
fi
exec python3 scripts/build_installer.py "$@"
