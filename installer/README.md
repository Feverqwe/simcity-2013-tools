# SimCity 2013 Tools Setup

Build the portable Windows executable for the [graphical setup](../README.md#windows-setup).
It bundles the SimCity 2013 Tools backend and a Qt Widgets frontend adapted from the
[SimCity 4 UHD installer](https://github.com/Feverqwe/simcity4-hd/tree/master/installer).

## Build on Windows x64

Install Go 1.25 or later, 7-Zip and the toolchain listed in the
[Qt frontend build requirements](qt/README.md#build-and-run). Use a Windows x64
Qt kit with its matching MinGW toolchain. Add Go, CMake, the Qt kit's `bin`
directory and MinGW's `bin` directory to `PATH`. Set `$env:QT_ROOT_DIR` to
the Qt kit directory or pass `-QtRoot` to the packaging script.

Run these commands from the repository root in PowerShell.

```powershell
$env:CGO_ENABLED = '0'
$env:GOOS = 'windows'
$env:GOARCH = 'amd64'
go build -trimpath -o build/installer/simcity-2013-tools-windows-amd64.exe .
if ($LASTEXITCODE -ne 0) { throw 'Backend build failed.' }
./installer/package.ps1 -Backend build/installer/simcity-2013-tools-windows-amd64.exe -Output build/installer/SimCity2013-Setup.exe
```

Use a new output filename when rebuilding. To inspect the bundled files,
including the [third-party notices](THIRD-PARTY.txt), extract to a new folder.

```powershell
$result = Start-Process -FilePath build/installer/SimCity2013-Setup.exe -ArgumentList '--extract-to', 'build/installer/unpacked' -Wait -PassThru
if ($result.ExitCode -ne 0) { throw 'Setup extraction failed.' }
```

Setup writes diagnostics to `%LOCALAPPDATA%\SimCity2013Tools\Logs` by default.

The [release workflow](../.github/workflows/release.yml) shows how the
published executable is built. See the [Qt frontend contract](qt/README.md)
for its interface with the backend.

## Build on a Windows runner

Use Python 3 and the configured `runner` CLI with compatible cp2 binaries on
the client and the Windows host. The runner profile selects the host and the
project workspace on `R:`. Set the Qt and toolchain paths in
`project-local/installer/runner.env` or pass them on the command line.
Run `./scripts/build-installer.sh --help` for the available options.

```sh
./scripts/build-installer.sh
```

On success the script updates `build/installer/SimCity2013-Setup.exe` in the
Windows workspace and saves a verified copy to the same path in the local checkout.
