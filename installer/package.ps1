[CmdletBinding()]
param(
    [Parameter(Mandatory)]
    [string]$Output,
    [string]$QtRoot = $env:QT_ROOT_DIR,
    [string]$Generator = 'MinGW Makefiles',
    [Parameter(Mandatory)]
    [string]$Backend
)

$ErrorActionPreference = 'Stop'
function Invoke-Checked([string]$Program, [string[]]$Arguments) {
    & $Program @Arguments
    if ($LASTEXITCODE -ne 0) { throw "$Program failed with exit code $LASTEXITCODE" }
}

$outputFile = $ExecutionContext.SessionState.Path.GetUnresolvedProviderPathFromPSPath($Output)
if ([IO.Path]::GetExtension($outputFile) -ine '.exe' -or (Test-Path -LiteralPath $outputFile)) {
    throw 'Choose a new .exe output file.'
}
if (-not $QtRoot) { throw 'Pass -QtRoot or set QT_ROOT_DIR to the Qt installation prefix.' }
$QtRoot = (Resolve-Path -LiteralPath $QtRoot).Path
$deploy = Join-Path $QtRoot 'bin/windeployqt.exe'
if (-not (Test-Path -LiteralPath $deploy -PathType Leaf)) { throw "windeployqt.exe is missing from $QtRoot/bin." }
$Backend = (Resolve-Path -LiteralPath $Backend).Path

$temp = Join-Path ([IO.Path]::GetTempPath()) ("simcity-2013-setup-" + [Guid]::NewGuid().ToString('N'))
try {
    $stage = Join-Path $temp 'SimCity2013-Setup'
    $build = Join-Path $temp 'build'
    New-Item -ItemType Directory -Path $stage | Out-Null

    Copy-Item -LiteralPath $Backend -Destination (Join-Path $stage 'app.exe')
    Invoke-Checked cmake @('-S', (Join-Path $PSScriptRoot 'qt'), '-B', $build, '-G', $Generator,
        "-DCMAKE_PREFIX_PATH=$QtRoot", '-DCMAKE_BUILD_TYPE=Release')
    Invoke-Checked cmake @('--build', $build, '--config', 'Release', '--parallel')
    Invoke-Checked cmake @('--install', $build, '--config', 'Release', '--prefix', $stage)
    Invoke-Checked $deploy @('--release', '--no-translations',
        '--skip-plugin-types', 'generic,networkinformation,tls',
        '--exclude-plugins', 'qgif,qico',
        '--no-system-d3d-compiler', '--no-system-dxc-compiler', '--no-opengl-sw',
        (Join-Path $stage 'qt/Setup-UI.exe'))
    foreach ($plugin in @('platforms/qwindows.dll', 'imageformats/qjpeg.dll')) {
        if (-not (Test-Path -LiteralPath (Join-Path $stage "qt/$plugin") -PathType Leaf)) {
            throw "The Qt plugin $plugin was not deployed."
        }
    }
    Copy-Item -LiteralPath (Join-Path $PSScriptRoot '../assets/banner.jpg') -Destination $stage
    foreach ($file in @('setup.json', 'setup.png', 'THIRD-PARTY.txt')) {
        Copy-Item -LiteralPath (Join-Path $PSScriptRoot $file) -Destination $stage
    }
    $bootstrap = Join-Path $temp 'bootstrap'
    New-Item -ItemType Directory -Path $bootstrap | Out-Null
    Get-ChildItem -LiteralPath $PSScriptRoot -Filter '*.go' -File | Copy-Item -Destination $bootstrap
    foreach ($file in @('go.mod', 'go.sum')) {
        Copy-Item -LiteralPath (Join-Path $PSScriptRoot $file) -Destination $bootstrap
    }

    $sevenZip = Get-Command 7z.exe -ErrorAction SilentlyContinue
    $extractor = if ($sevenZip) { $sevenZip.Source } else { Join-Path $env:ProgramFiles '7-Zip/7z.exe' }
    $runtimeTar = Join-Path $temp 'runtime.tar'
    Invoke-Checked tar.exe @('-cf', $runtimeTar, '-C', $stage, '.')
    Invoke-Checked $extractor @('a', '-txz', '-mx=9', '-md=32m', '-mmt=1',
        (Join-Path $bootstrap 'runtime.tar.xz'), $runtimeTar)

    New-Item -ItemType Directory -Force -Path ([IO.Path]::GetDirectoryName($outputFile)) | Out-Null
    Push-Location $bootstrap
    try {
        $env:GOOS = 'windows'
        $env:GOARCH = 'amd64'
        $env:CGO_ENABLED = '0'
        Copy-Item -LiteralPath (Join-Path $PSScriptRoot 'setup.ico') -Destination .
        Set-Content -LiteralPath 'setup-icon.rc' -Encoding Ascii -Value '1 ICON "setup.ico"'
        Invoke-Checked windres.exe @('--target=pe-x86-64', '-i', 'setup-icon.rc', '-O', 'coff',
            '-o', 'setup-icon_windows_amd64.syso')
        Invoke-Checked go @('build', '-trimpath', '-tags', 'bundled', '-ldflags', '-H windowsgui -s -w', '-o', $outputFile, '.')
    } finally { Pop-Location }
} finally {
    if (Test-Path -LiteralPath $temp) { Remove-Item -LiteralPath $temp -Recurse -Force }
}
