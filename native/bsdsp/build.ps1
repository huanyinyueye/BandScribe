# Builds bin/bsdsp.dll and bin/soxr.dll (MSVC + CMake).
# libsoxr is fetched at the commit python-soxr 1.1.0 pins, so resampling matches the soxr wheel.
param([string]$Config = "Release")
$ErrorActionPreference = "Stop"

$root = (Resolve-Path "$PSScriptRoot\..\..").Path
$soxrCommit = "a66f3eeeeb62a32403ff143b756eed92b1ec6b62"
$soxrSrc = Join-Path $root ".cache\libsoxr-$soxrCommit"
if (!(Test-Path "$soxrSrc\CMakeLists.txt")) {
    git init -q $soxrSrc
    git -C $soxrSrc fetch -q --depth 1 https://github.com/dofuuz/soxr.git $soxrCommit
    if ($LASTEXITCODE) { throw "fetching libsoxr failed" }
    git -C $soxrSrc checkout -q FETCH_HEAD
}

$build = Join-Path $root ".cache\bsdsp-build"
cmake -S $PSScriptRoot -B $build "-DSOXR_SOURCE_DIR=$soxrSrc" "-DCMAKE_POLICY_VERSION_MINIMUM=3.5"
if ($LASTEXITCODE) { throw "cmake configure failed" }
cmake --build $build --config $Config --parallel
if ($LASTEXITCODE) { throw "cmake build failed" }

$bin = Join-Path $root "bin"
New-Item -ItemType Directory -Force $bin | Out-Null
foreach ($dll in "bsdsp.dll", "soxr.dll") {
    $src = Get-ChildItem -Recurse -Filter $dll $build | Where-Object { $_.DirectoryName -like "*$Config" } |
        Sort-Object LastWriteTime -Descending | Select-Object -First 1
    if (!$src) { throw "$dll was not built" }
    $dst = Join-Path $bin $dll
    Copy-Item -LiteralPath $src.FullName -Destination $dst -Force
    (Get-Item -LiteralPath $dst).LastWriteTime = Get-Date
}
Copy-Item -LiteralPath (Join-Path $soxrSrc "LICENCE") -Destination (Join-Path $bin "soxr-LICENCE.txt") -Force
