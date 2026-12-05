$ErrorActionPreference = 'Stop'
function Assert-Native([string]$Operation) {
    if ($LASTEXITCODE -ne 0) { throw "$Operation failed with exit code $LASTEXITCODE." }
}

$root = (Get-Location).Path
$runnerBuild = Join-Path $root 'build'
$work = Join-Path $runnerBuild 'installer'
$run = Join-Path $work $config.id
$sourceArchive = Join-Path $run 'source.tgz'
$qt = if ($config.qtRoot) { $config.qtRoot } else { $env:QT_ROOT_DIR }
if (!$qt) { throw 'Configure the Qt kit with --qt-root or QT_ROOT_DIR.' }
$toolPaths = @((Join-Path $qt 'bin'), $config.mingwBin, $config.cmakeBin, $config.ccacheBin)
foreach ($directory in ($toolPaths + @($config.moduleCache))) {
    if (!$directory) { continue }
    $current = [IO.Path]::GetFullPath($directory)
    if ($current -notlike 'R:\*') { throw "Expected a path on the runner's R: volume: $directory" }
    while ($current.Length -gt 3) {
        $entry = Get-Item -LiteralPath $current -Force -ErrorAction SilentlyContinue
        if ($entry -and ($entry.Attributes -band [IO.FileAttributes]::ReparsePoint)) {
            throw "Runner path contains a reparse point: $current"
        }
        $current = Split-Path -Path $current -Parent
    }
}
$env:Path = (($toolPaths | Where-Object { $_ }) + @($env:Path)) -join ';'
$env:GOCACHE = Join-Path $runnerBuild 'go-cache'
$env:GOMODCACHE = if ($config.moduleCache) { $config.moduleCache } else { Join-Path $runnerBuild 'go-mod-cache' }
if ($config.ccacheBin) {
    $env:CMAKE_CXX_COMPILER_LAUNCHER = 'ccache'
    $env:CCACHE_COMPILERCHECK = 'content'
    $env:CCACHE_DIR = Join-Path $runnerBuild 'qt-ccache'
}
$env:CGO_ENABLED = '0'
$env:GOOS = 'windows'
$env:GOARCH = 'amd64'

$lock = [IO.File]::Open((Join-Path $runnerBuild 'installer.lock'), 'OpenOrCreate', 'ReadWrite', 'None')
try {
    $temp = Join-Path $run 'tmp'
    [IO.Directory]::CreateDirectory($temp) | Out-Null
    $env:TEMP = $temp
    $env:TMP = $temp
    $env:TMPDIR = $temp
    $env:GOTMPDIR = $temp
    if ((Get-FileHash -Algorithm SHA256 -LiteralPath $sourceArchive).Hash -ine $config.sourceHash) {
        throw 'The transferred source archive checksum did not match.'
    }
    $source = Join-Path $run 'source'
    [IO.Directory]::CreateDirectory($source) | Out-Null
    tar.exe -xf $sourceArchive -C $source
    Assert-Native 'Source extraction'
    Set-Location -LiteralPath $source
    go vet ./...
    Assert-Native 'Backend source check'
    Push-Location installer
    try {
        go vet ./...
        Assert-Native 'Installer launcher source check'
    } finally { Pop-Location }

    $backend = Join-Path $run 'app.exe'
    go build -trimpath -o $backend .
    Assert-Native 'Backend build'
    $name = 'SimCity2013-Setup.exe'
    $setup = Join-Path $run $name
    ./installer/package.ps1 -QtRoot $qt -Backend $backend -Output $setup

    $unpacked = Join-Path $run 'unpacked'
    $extract = Start-Process -FilePath $setup -Wait -PassThru -ArgumentList @('--extract-to', ('"{0}"' -f $unpacked))
    if ($extract.ExitCode -ne 0 -or
        (Get-FileHash -LiteralPath (Join-Path $unpacked 'app.exe')).Hash -cne (Get-FileHash -LiteralPath $backend).Hash -or
        !(Test-Path -LiteralPath (Join-Path $unpacked 'qt/platforms/qwindows.dll') -PathType Leaf)) {
        throw 'The packaged installer did not contain the verified backend and Qt runtime.'
    }
    if (!(Test-Path -LiteralPath (Join-Path $unpacked 'qt/imageformats/qjpeg.dll') -PathType Leaf) -or
        (Get-FileHash -LiteralPath (Join-Path $unpacked 'banner.jpg')).Hash -cne (Get-FileHash -LiteralPath 'assets/banner.jpg').Hash) {
        throw 'The packaged installer did not contain the verified banner and JPEG plugin.'
    }
    $hash = (Get-FileHash -LiteralPath $setup).Hash.ToLowerInvariant()
    $target = Join-Path $work $name
    $staged = Join-Path $run 'publish.exe'
    Copy-Item -LiteralPath $setup -Destination $staged
    if (Test-Path -LiteralPath $target) {
        [IO.File]::Replace($staged, $target, (Join-Path $run 'previous.exe'))
    } else {
        [IO.File]::Move($staged, $target)
    }
    if ((Get-FileHash -LiteralPath $target).Hash -ine $hash) { throw 'Published installer checksum did not match.' }
    [IO.File]::WriteAllText((Join-Path $run 'setup.sha256'), $hash)
    Write-Output $target
    Write-Output "SHA256 $hash"
} finally {
    Set-Location -LiteralPath $root
    $lock.Dispose()
}
