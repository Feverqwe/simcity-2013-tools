#!/usr/bin/env python3
"""Build and verify the portable SimCity 2013 installer on a Windows runner."""
import argparse
from base64 import b64encode
from hashlib import sha256
import json
import os
from pathlib import Path, PureWindowsPath
import re
import subprocess
import tarfile
from tempfile import TemporaryDirectory
from uuid import uuid4

ROOT = Path(__file__).resolve().parents[1]
BUILD = ROOT / 'build' / 'installer'
POWERSHELL = (
    'powershell.exe -NoProfile -NonInteractive -Command '
    '"try { Invoke-Expression ([Console]::In.ReadToEnd()); exit 0 } '
    'catch { Write-Error -ErrorAction Continue $_; exit 1 }"'
)


def windows_path(value):
    if not value:
        return None
    path = PureWindowsPath(value)
    if not path.is_absolute() or any(char in value for char in '\r\n\0'):
        raise ValueError(f'Expected an absolute Windows path: {value}')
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
        'package.ps1', 'setup.json', 'go.mod', 'go.sum', 'THIRD-PARTY.txt',
        'qt/CMakeLists.txt', 'qt/main.cpp',
    }
    hd_files = {'build.py', 'install-world.py', 'refpack.py', 'texture_cache.py', 'ui-manifest.json', 'world.py'}
    for raw in sorted(set(output.split(b'\0')) - {b''}):
        path = Path(os.fsdecode(raw))
        backend = path.parent == Path('.') and (path.suffix == '.go' or path.name == 'go.mod')
        launcher = path.parts[0] == 'installer' and (
            Path(*path.parts[1:]).as_posix() in installer_files
            or path.parent == Path('installer') and path.suffix == '.go'
        )
        builder = path.parent == Path('ui-hd') and path.name in hd_files
        if backend or launcher or builder or path == Path('assets/banner.jpg'):
            source = ROOT / path
            if not source.is_symlink() and source.is_file():
                yield path


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--runner', default=os.environ.get('SC2013_WSL_RUNNER'), help='SSH target or alias')
    parser.add_argument('--key', default=os.environ.get('SC2013_WSL_SSH_KEY'), help='SSH private key path')
    parser.add_argument('--project', default=os.environ.get('SC2013_WINDOWS_PROJECT'), help='existing project directory on the runner')
    parser.add_argument('--qt-root', default=os.environ.get('SC2013_WINDOWS_QT_ROOT'), help='Windows Qt kit directory')
    parser.add_argument('--mingw-bin', default=os.environ.get('SC2013_WINDOWS_MINGW_BIN'), help='Windows MinGW bin directory')
    parser.add_argument('--cmake-bin', default=os.environ.get('SC2013_WINDOWS_CMAKE_BIN'), help='Windows CMake bin directory')
    parser.add_argument('--module-cache', default=os.environ.get('SC2013_WINDOWS_MODULE_CACHE'), help='shared Windows Go module cache')
    parser.add_argument('--ccache-bin', default=os.environ.get('SC2013_WINDOWS_CCACHE_BIN'), help='Windows ccache bin directory')
    args = parser.parse_args()
    if not args.runner or not re.fullmatch(r'[a-zA-Z0-9_@.\-]+', args.runner) or args.runner.startswith('-'):
        parser.error('set SC2013_WSL_RUNNER or pass --runner with the SSH target')
    if not args.project:
        parser.error('set SC2013_WINDOWS_PROJECT or pass --project with the Windows path')
    try:
        config = {
            'project': windows_path(args.project), 'qtRoot': windows_path(args.qt_root),
            'mingwBin': windows_path(args.mingw_bin), 'cmakeBin': windows_path(args.cmake_bin),
            'moduleCache': windows_path(args.module_cache), 'ccacheBin': windows_path(args.ccache_bin),
            'id': uuid4().hex,
        }
    except ValueError as error:
        parser.error(str(error))

    ssh_options = ['-o', 'BatchMode=yes', '-o', 'StrictHostKeyChecking=yes',
                   '-o', 'ConnectTimeout=8', '-o', 'ServerAliveInterval=10', '-o', 'ServerAliveCountMax=3']
    if args.key:
        ssh_options += ['-i', str(Path(args.key).expanduser())]

    def run_ps(script):
        subprocess.run(['ssh', *ssh_options, args.runner, POWERSHELL], input=script.encode('utf-8'), check=True)

    remote_work = f"{config['project']}/build/installer"
    config['archive'] = f"source-{config['id']}.tgz"
    transfer = f"{args.runner}:{remote_work}/{config['archive']}"
    BUILD.mkdir(parents=True, exist_ok=True)
    with TemporaryDirectory(dir=BUILD, prefix='transfer-') as temp:
        archive = Path(temp) / config['archive']
        with tarfile.open(archive, 'w:gz') as stream:
            for path in source_paths():
                stream.add(ROOT / path, arcname=path.as_posix())
        config['sourceHash'] = sha256(archive.read_bytes()).hexdigest()
        prefix = ps_config(config)
        run_ps(prefix + """
$ErrorActionPreference = 'Stop'
if (!(Test-Path -LiteralPath $config.project -PathType Container)) { throw 'Project directory is missing.' }
[IO.Directory]::CreateDirectory((Join-Path $config.project 'build/installer')) | Out-Null
""")
        try:
            subprocess.run(['scp', *ssh_options, str(archive), transfer], check=True)
            run_ps(prefix + (Path(__file__).with_suffix('.ps1')).read_text())
            name = 'SimCity2013-Setup.exe'
            downloaded = Path(temp) / name
            subprocess.run(['scp', *ssh_options, f"{args.runner}:{remote_work}/{config['id']}/{name}",
                            str(downloaded)], check=True)
            checksum = Path(temp) / 'setup.sha256'
            subprocess.run(['scp', *ssh_options, f"{args.runner}:{remote_work}/{config['id']}/setup.sha256",
                            str(checksum)], check=True)
            if sha256(downloaded.read_bytes()).hexdigest() != checksum.read_text().strip().lower():
                raise ValueError('Downloaded setup SHA-256 does not match the verified build')
            downloaded.replace(BUILD / name)
            print(BUILD / name, flush=True)
        finally:
            run_ps(prefix + """
$work = Join-Path $config.project 'build/installer'
Remove-Item -LiteralPath (Join-Path $work $config.archive) -Force -ErrorAction SilentlyContinue
Remove-Item -LiteralPath (Join-Path $work $config.id) -Recurse -Force -ErrorAction SilentlyContinue
""")


if __name__ == '__main__':
    main()
