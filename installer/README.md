# SimCity 2013 Tools Setup

Setup is a separate Go module and Qt Widgets project adapted from the
[SimCity 4 UHD installer](https://github.com/Feverqwe/simcity4-hd/tree/master/installer).
It bundles the existing SimCity 2013 Tools backend and the Qt runtime in one
portable Windows executable. It installs and removes the selected SimCity
Cleanup, UHD interface and UHD world components for the EA app release.
Cleanup requires Cities of Tomorrow. Setup downloads dependencies when needed
and can reuse completed UHD builds and the texture cache next to the executable.

## Build on Windows x64

Install Go, CMake, 7-Zip and a Qt 6 kit for MinGW. Add the kit's `bin`
directory and its matching MinGW tools to PATH. Set `QT_ROOT_DIR` to the Qt
kit directory or pass `-QtRoot` to the packaging script.

Run these commands from the repository root in PowerShell.

```powershell
$env:CGO_ENABLED = '0'
$env:GOOS = 'windows'
$env:GOARCH = 'amd64'
go build -trimpath -o build/installer/simcity-2013-tools-windows-amd64.exe .
./installer/package.ps1 -Backend build/installer/simcity-2013-tools-windows-amd64.exe -Output build/installer/SimCity2013-Setup.exe
```

Use a new output filename when rebuilding. Run the packaged executable with
`--extract-to DIRECTORY` and a new directory to inspect the bundled files.
This includes [third-party notices](THIRD-PARTY.txt). Setup writes diagnostics
to `%LOCALAPPDATA%\SimCity2013Tools\Logs`.

The [release workflow](../.github/workflows/release.yml) shows how the
published executable is built. See the [Qt frontend contract](qt/README.md)
for its interface with the backend.

## Build on a Windows runner

From the repository root, run:

```sh
./scripts/build-installer.sh
```

Set `SC2013_WSL_RUNNER` to the SSH target and `SC2013_WINDOWS_PROJECT` to
the existing project folder on that runner. The command also reads
`build/installer/runner.env` for local settings. Use `--help` to see the
options for the Qt kit and toolchain.

The script verifies the packaged runtime, publishes the EXE in the runner's
project folder and downloads a verified copy to `build/installer`.
