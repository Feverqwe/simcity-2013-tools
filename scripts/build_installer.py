#!/usr/bin/env python3
"""Build and verify the portable SimCity 2013 installer on a Windows runner."""
import argparse
from base64 import b64encode
from hashlib import sha256
import json
import os
from pathlib import Path, PureWindowsPath
import shutil
import subprocess
import sys
import tarfile
from tempfile import TemporaryDirectory
from uuid import uuid4

ROOT = Path(__file__).resolve().parents[1]
BUILD = ROOT / 'build' / 'installer'
SETUP_NAME = 'SimCity2013-Setup.exe'


def windows_path(value):
    if not value:
        return None
    path = PureWindowsPath(value)
    if path.drive.upper() != 'R:' or not path.is_absolute() or any(char in value for char in '\r\n\0'):
        raise ValueError(f'Expected an absolute path on the runner’s R: volume: {value}')
    return path.as_posix()


def ps_config(config):
    payload = b64encode(json.dumps(config).encode('utf-8')).decode('ascii')
    return ("$config = [Text.Encoding]::UTF8.GetString("
            f"[Convert]::FromBase64String('{payload}')) | ConvertFrom-Json\n")


def source_paths():
    output = subprocess.check_output(
        ['git', 'ls-files', '-z', '--cached', '--others', '--exclude-standard'],
        cwd=ROOT,
    )
    installer_files = {
        'package.ps1', 'setup.json', 'setup.ico', 'setup.png', 'go.mod', 'go.sum', 'THIRD-PARTY.txt',
        'qt/CMakeLists.txt', 'qt/main.cpp',
    }
    hd_files = {'build.py', 'refpack.py', 'texture_cache.py', 'ui-manifest.json', 'world.py'}
    for raw in sorted(set(output.split(b'\0')) - {b''}):
        path = Path(os.fsdecode(raw))
        backend = path.parent == Path('.') and (path.suffix == '.go' or path.name == 'go.mod')
        launcher = path.parts[0] == 'installer' and (
            Path(*path.parts[1:]).as_posix() in installer_files
            or path.parent == Path('installer') and path.suffix == '.go'
        )
        builder = path.parent == Path('ui-hd') and path.name in hd_files
        if backend or launcher or builder or path in (Path('assets/banner.jpg'), Path('offline-native/renderer.bin')):
            source = ROOT / path
            if not source.is_symlink() and source.is_file():
                yield path


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--host', '--runner', help='override the runner profile SSH target')
    parser.add_argument('--key', help='override the runner profile SSH identity file')
    parser.add_argument('--project', help='override the runner workspace name')
    parser.add_argument('--qt-root', default=os.environ.get('SC2013_WINDOWS_QT_ROOT'), help='Windows Qt kit directory')
    parser.add_argument('--mingw-bin', default=os.environ.get('SC2013_WINDOWS_MINGW_BIN'), help='Windows MinGW bin directory')
    parser.add_argument('--cmake-bin', default=os.environ.get('SC2013_WINDOWS_CMAKE_BIN'), help='Windows CMake bin directory')
    parser.add_argument('--module-cache', default=os.environ.get('SC2013_WINDOWS_MODULE_CACHE'), help='shared Windows Go module cache')
    parser.add_argument('--ccache-bin', default=os.environ.get('SC2013_WINDOWS_CCACHE_BIN'), help='Windows ccache bin directory')
    args = parser.parse_args()
    if not shutil.which('runner'):
        parser.error('the runner CLI must be available on PATH')
    try:
        config = {
            'qtRoot': windows_path(args.qt_root), 'mingwBin': windows_path(args.mingw_bin),
            'cmakeBin': windows_path(args.cmake_bin), 'moduleCache': windows_path(args.module_cache),
            'ccacheBin': windows_path(args.ccache_bin), 'id': uuid4().hex,
        }
    except ValueError as error:
        parser.error(str(error))

    connection = []
    for option, value in (('--host', args.host), ('--key', args.key), ('--project', args.project)):
        if value:
            connection.extend((option, value))

    def run_ps(script, *, check=True, stdout=None):
        return subprocess.run(
            ['runner', 'win', *connection, '--script', '-'],
            cwd=ROOT, input=script.encode('utf-8'), check=check, stdout=stdout,
        )

    BUILD.mkdir(parents=True, exist_ok=True)
    with TemporaryDirectory(dir=BUILD, prefix='transfer-') as temp:
        staging = Path(temp) / 'upload'
        archive = staging / 'build' / 'installer' / config['id'] / 'source.tgz'
        archive.parent.mkdir(parents=True)
        with tarfile.open(archive, 'w:gz') as stream:
            for path in source_paths():
                stream.add(ROOT / path, arcname=path.as_posix())
        config['sourceHash'] = sha256(archive.read_bytes()).hexdigest()
        prefix = ps_config(config)
        remote_run = f"build/installer/{config['id']}"
        build_finished = False
        try:
            subprocess.run(
                ['runner', 'sync', *connection, '--source', str(staging), '--all'],
                cwd=ROOT, check=True,
            )
            try:
                run_ps(prefix + Path(__file__).with_suffix('.ps1').read_text(encoding='utf-8'))
            except subprocess.CalledProcessError as error:
                # The Windows dispatcher reports a script error as 1. SSH can
                # disconnect while the remote process is still using the files.
                build_finished = error.returncode == 1
                raise
            build_finished = True
            download = Path(temp) / SETUP_NAME
            with download.open('wb') as output:
                run_ps(prefix + '''
$run = Join-Path (Get-Location).Path ('build/installer/' + $config.id)
$stream = [Console]::OpenStandardOutput()
$header = [IO.File]::ReadAllBytes((Join-Path $run 'setup.sha256'))
$stream.Write($header, 0, $header.Length)
$artifact = [IO.File]::OpenRead((Join-Path $run 'SimCity2013-Setup.exe'))
try { $artifact.CopyTo($stream) } finally { $artifact.Dispose() }
$stream.Flush()
''', stdout=output)
            verified = Path(temp) / 'verified.exe'
            with download.open('rb') as payload, verified.open('wb') as output:
                expected = payload.read(64).decode('ascii')
                shutil.copyfileobj(payload, output)
            if sha256(verified.read_bytes()).hexdigest() != expected:
                raise ValueError('Downloaded setup SHA-256 does not match the verified build')
            verified.replace(BUILD / SETUP_NAME)
            print(BUILD / SETUP_NAME, flush=True)
        finally:
            if build_finished:
                cleanup = run_ps(prefix + '''
$run = Join-Path (Get-Location).Path ('build/installer/' + $config.id)
Remove-Item -LiteralPath $run -Recurse -Force
''', check=False)
                if cleanup.returncode:
                    print(f'Could not remove runner build directory: {remote_run}', file=sys.stderr)
            else:
                print(f'Check runner build directory after an interrupted transfer or build: {remote_run}', file=sys.stderr)


if __name__ == '__main__':
    main()
