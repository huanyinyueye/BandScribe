# Builds the audio.cpp CLI that BandScribe uses for separation (BS-RoFormer SW, HTDemucs)
# and transcription (MuScriptor), then stages a self-contained runtime folder.
#   pwsh native/audiocpp/build.ps1 [-Src <dir>] [-Out <dir>] [-CudaArch 89]
param(
    [string]$Src = "$env:LOCALAPPDATA\bandscribe\audiocpp-src",
    [string]$Out = "$PSScriptRoot\..\..\.cache\audiocpp-runtime",
    [string]$CudaArch,
    [string]$Cuda = "C:\Program Files\NVIDIA GPU Computing Toolkit\CUDA\v13.1"
)
$ErrorActionPreference = "Stop"
$commit = "04a37f2e80ff2dbcdd84cc67848a970bd02a73e0"
$releaseArch = "75;86;89;120"
if (!$CudaArch) { $CudaArch = $releaseArch }
$patches = "bs-roformer-multistem.patch", "bs-roformer-ff-width.patch", "htdemucs-shift.patch" |
    ForEach-Object { Join-Path $PSScriptRoot $_ }
$patchHashes = (Get-FileHash -LiteralPath $patches).Hash -join ";"

if (-not (Test-Path -LiteralPath $Src)) {
    git init --quiet $Src
    if ($LASTEXITCODE -ne 0) { throw "audio.cpp init failed ($LASTEXITCODE)" }
    git -C $Src remote add origin https://github.com/0xShug0/audio.cpp.git
    if ($LASTEXITCODE -ne 0) { throw "audio.cpp remote setup failed ($LASTEXITCODE)" }
}
if (-not (Test-Path -LiteralPath (Join-Path $Src ".git"))) {
    throw "Expected an audio.cpp checkout at $Src"
}
git -C $Src rev-parse --verify --quiet "$commit^{commit}" | Out-Null
if ($LASTEXITCODE -ne 0) {
    git -C $Src fetch --quiet --depth 1 origin $commit
    if ($LASTEXITCODE -ne 0) { throw "audio.cpp fetch failed ($LASTEXITCODE)" }
}

function Get-SourceState {
    $diff = git -C $Src diff --no-color --no-ext-diff --no-textconv --binary HEAD --
    if ($LASTEXITCODE -ne 0) { throw "audio.cpp diff failed ($LASTEXITCODE)" }
    (@($commit, $patchHashes) + $diff) -join "`n"
}

$gitDir = git -C $Src rev-parse --absolute-git-dir
if ($LASTEXITCODE -ne 0) { throw "audio.cpp Git directory lookup failed ($LASTEXITCODE)" }
$stamp = Join-Path $gitDir "bandscribe-source.txt"
$headCommit = git -C $Src rev-parse --verify --quiet HEAD
if ($headCommit -ne $commit -or -not (Test-Path -LiteralPath $stamp -PathType Leaf) -or
    (Get-Content -Raw -LiteralPath $stamp) -cne (Get-SourceState)) {
    git -C $Src checkout --quiet --force --detach $commit
    if ($LASTEXITCODE -ne 0) { throw "audio.cpp checkout failed ($LASTEXITCODE)" }
    foreach ($patch in $patches) {
        git -C $Src apply $patch
        if ($LASTEXITCODE -ne 0) { throw "audio.cpp patch $patch failed ($LASTEXITCODE)" }
    }
    Set-Content -LiteralPath $stamp -Encoding UTF8 -NoNewline -Value (Get-SourceState)
}

$buildName = "bandscribe-cuda"
if ($CudaArch -cne $releaseArch) { $buildName += "-$($CudaArch -replace '[^a-zA-Z0-9-]', '_')" }
$generator = "Visual Studio 17 2022"
$settings = @(
    "AUDIOCPP_MODEL_SET=custom", "AUDIOCPP_MODELS=muscriptor;roformer;demucs",
    "ENGINE_ENABLE_CUDA=ON", "CMAKE_CUDA_ARCHITECTURES=$CudaArch"
)
if ($CudaArch -ceq $releaseArch) {
    $settings += "ENGINE_ENABLE_NATIVE_CPU=OFF", "GGML_AVX2=ON", "GGML_AVX512=OFF"
}
$Cuda = (Resolve-Path -LiteralPath $Cuda).ProviderPath
$toolset = @()
if ($Cuda -ne "C:\Program Files\NVIDIA GPU Computing Toolkit\CUDA\v13.1") {
    $sha256 = [Security.Cryptography.SHA256]::Create()
    try {
        $pathHash = $sha256.ComputeHash([Text.Encoding]::UTF8.GetBytes($Cuda.ToUpperInvariant()))
    } finally {
        $sha256.Dispose()
    }
    $buildName += "-$([BitConverter]::ToString($pathHash, 0, 6).Replace('-', ''))"
    $settings += "CUDAToolkit_ROOT=$($Cuda.Replace('\', '/'))"
    $toolset = @("-T", "cuda=$Cuda")
}
$build = Join-Path $Src "build\$buildName"
$cache = Join-Path $build "CMakeCache.txt"
$configured = if ((Test-Path -LiteralPath $cache -PathType Leaf) -and
    (Test-Path -LiteralPath (Join-Path $build "audiocpp_cli.vcxproj") -PathType Leaf)) {
    (Get-Content -Raw -LiteralPath $cache) -replace '(?m)^([A-Z0-9_]+):[^=\r\n]+=', '$1=' -split '\r?\n'
}
if ((@($settings) + @("CMAKE_GENERATOR=$generator", "CMAKE_GENERATOR_PLATFORM=x64")) |
    Where-Object { $_ -cnotin $configured }) {
    $options = $settings | ForEach-Object { "-D$_" }
    cmake -S $Src -B $build -G $generator -A x64 @toolset @options
    if ($LASTEXITCODE -ne 0) { throw "audio.cpp configure failed ($LASTEXITCODE)" }
}
cmake --build $build --config Release --target audiocpp_cli --parallel
if ($LASTEXITCODE -ne 0) { throw "audio.cpp build failed ($LASTEXITCODE)" }

New-Item -ItemType Directory -Force "$Out\model_specs" | Out-Null
Copy-Item "$build\bin\Release\audiocpp_cli.exe" $Out
Copy-Item "$Cuda\bin\x64\cublas64_13.dll", "$Cuda\bin\x64\cublasLt64_13.dll", `
    "$Cuda\bin\x64\cudart64_13.dll" $Out
Copy-Item "$Src\model_specs\bs_roformer.json", "$Src\model_specs\muscriptor.json", `
    "$Src\model_specs\htdemucs_6stems.json" "$Out\model_specs"
Write-Host "audio.cpp runtime staged in $Out"
