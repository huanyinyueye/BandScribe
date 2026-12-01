param(
    [string]$Out = "$PSScriptRoot\..\.cache\pkg",
    [string]$Cuda = "C:\Program Files\NVIDIA GPU Computing Toolkit\CUDA\v13.1",
    [string]$SevenZip = "C:\Program Files\7-Zip\7z.exe",
    [string]$Runtime = "$PSScriptRoot\..\.cache\audiocpp-runtime"
)
$ErrorActionPreference = "Stop"
$timer = [Diagnostics.Stopwatch]::StartNew()
$Root = (Resolve-Path -LiteralPath "$PSScriptRoot\..").Path
$Out = [IO.Path]::GetFullPath($Out)
$Stage = Join-Path $Out "BandScribe"
$Runtime = [IO.Path]::GetFullPath($Runtime)
$CudaLicense = Join-Path $Runtime "NVIDIA-CUDA-LICENSE.txt"
if (-not (Test-Path -LiteralPath $CudaLicense -PathType Leaf)) {
    $CudaLicense = Join-Path $Cuda "LICENSE"
}
$Models = Join-Path $Root "bandscribe\models"
$AlphaTab = Join-Path $Root "gui\node_modules\@coderline\alphatab"
$PDFJS = Join-Path $Root "gui\node_modules\pdfjs-dist"
$FFmpegBuild = "ffmpeg-n8.1.3-1004-g8524289d26-win64-lgpl-shared-8.1"
$FFmpegURL = "https://github.com/FFmpeg-Builds/FFmpeg-Builds/releases/download/autobuild-2026-11-28-13-45/$FFmpegBuild.zip"
$FFmpegHash = "2e38ba854a985c50a7aa75ddff5a7390fb5eadb541854a5e70636eccfdbfdcd3"
$AudioCPPCommit = "04a37f2e80ff2dbcdd84cc67848a970bd02a73e0"

foreach ($path in @($SevenZip, "$Runtime\audiocpp_cli.exe", "$Root\gui\dist\index.html", $CudaLicense)) {
    if (-not (Test-Path -LiteralPath $path -PathType Leaf)) { throw "Missing $path" }
}

New-Item -ItemType Directory -Force -Path $Out | Out-Null
$FFmpegZip = Join-Path $Out "$FFmpegBuild.zip"
if (-not (Test-Path -LiteralPath $FFmpegZip -PathType Leaf) -or
    (Get-FileHash -LiteralPath $FFmpegZip -Algorithm SHA256).Hash -ne $FFmpegHash) {
    $download = "$FFmpegZip.part"
    curl.exe --fail --silent --show-error --location --retry 3 --output $download $FFmpegURL
    if ($LASTEXITCODE -ne 0) { throw "FFmpeg download failed ($LASTEXITCODE)" }
    if ((Get-FileHash -LiteralPath $download -Algorithm SHA256).Hash -ne $FFmpegHash) {
        throw "FFmpeg archive SHA-256 mismatch at $download"
    }
    Move-Item -LiteralPath $download -Destination $FFmpegZip -Force
}
if (Test-Path -LiteralPath $Stage) {
    $resolvedStage = (Resolve-Path -LiteralPath $Stage).ProviderPath
    if ($resolvedStage -ne $Stage -or (Get-Item -LiteralPath $Stage).Attributes.HasFlag([IO.FileAttributes]::ReparsePoint)) {
        throw "Refusing to clear $resolvedStage"
    }
    Remove-Item -LiteralPath $Stage -Recurse -Force
}

New-Item -ItemType Directory -Force -Path @(
    "$Stage\audiocpp\model_specs", "$Stage\ffmpeg", "$Stage\gui", "$Stage\licenses",
    "$Stage\models\audiocpp", "$Stage\models\onnx"
) | Out-Null
Copy-Item -Recurse -LiteralPath "$Root\gui\dist" -Destination "$Stage\gui"
Copy-Item -LiteralPath @("$Models\defaults.yaml", "$Models\registry.yaml") -Destination "$Stage\models"
foreach ($name in "bs_roformer_sw", "htdemucs_6s", "mvsep_mega53") {
    Copy-Item -LiteralPath @("$Models\audiocpp\$name.json", "$Models\audiocpp\$name.copy.json") -Destination "$Stage\models\audiocpp"
}
Copy-Item -LiteralPath "$Models\audiocpp\htdemucs_6s.manifest.json" -Destination "$Stage\models\audiocpp"
foreach ($name in "beat_this_final0", "subroformer_masks", "scnet_xl") {
    Copy-Item -LiteralPath @("$Models\onnx\$name.onnx", "$Models\onnx\$name.copy.json") -Destination "$Stage\models\onnx"
}
Copy-Item -LiteralPath "$Models\onnx\subroformer_filters.copy.json" -Destination "$Stage\models\onnx"
foreach ($name in "bsdsp.dll", "soxr.dll", "bsinfer.dll", "onnxruntime.dll", "onnxruntime_providers_shared.dll", "DirectML.dll") {
    Copy-Item -LiteralPath "$Root\bin\$name" -Destination $Stage
}
foreach ($name in "audiocpp_cli.exe", "cublas64_13.dll", "cublasLt64_13.dll", "cudart64_13.dll") {
    Copy-Item -LiteralPath "$Runtime\$name" -Destination "$Stage\audiocpp"
}
foreach ($name in "bs_roformer.json", "muscriptor.json", "htdemucs_6stems.json") {
    Copy-Item -LiteralPath "$Runtime\model_specs\$name" -Destination "$Stage\audiocpp\model_specs"
}
foreach ($name in "msvcp140.dll", "vcomp140.dll", "vcruntime140.dll", "vcruntime140_1.dll") {
    Copy-Item -LiteralPath "$env:SystemRoot\System32\$name" -Destination $Stage
    Copy-Item -LiteralPath "$env:SystemRoot\System32\$name" -Destination "$Stage\audiocpp"
}
Copy-Item -LiteralPath "$Root\LICENSE" -Destination "$Stage\LICENSE"
Copy-Item -LiteralPath "$Root\docs\QUICKSTART.md" -Destination "$Stage\QUICKSTART.txt"
$AlphaTabVersion = (Get-Content -Raw -LiteralPath "$AlphaTab\package.json" | ConvertFrom-Json).version
Copy-Item -LiteralPath "$AlphaTab\LICENSE" -Destination "$Stage\licenses\alphaTab-LICENSE.txt"
Copy-Item -LiteralPath "$AlphaTab\LICENSE.header" -Destination "$Stage\licenses\alphaTab-LICENSE.header.txt"
Copy-Item -LiteralPath "$PDFJS\LICENSE" -Destination "$Stage\licenses\PDF.js-LICENSE.txt"
Copy-Item -Recurse -LiteralPath "$Root\internal\export\gp" -Destination "$Stage\licenses\gp-source"
Set-Content -Encoding ascii -LiteralPath "$Stage\licenses\alphaTab-source.txt" -Value @(
    "alphaTab ${AlphaTabVersion}: https://github.com/CoderLine/alphaTab/tree/v$AlphaTabVersion",
    "BandScribe's Go Guitar Pro exporter: gp-source/"
)
foreach ($name in "soxr-LICENCE.txt", "onnxruntime-LICENSE.txt", "onnxruntime-ThirdPartyNotices.txt", "DirectML-LICENSE.txt", "DirectML-ThirdPartyNotices.txt") {
    Copy-Item -LiteralPath "$Root\bin\$name" -Destination "$Stage\licenses"
}
foreach ($name in "pocketfft_LICENSE.md", "librosa_LICENSE.md") {
    Copy-Item -LiteralPath "$Root\native\bsdsp\third_party\$name" -Destination "$Stage\licenses"
}
Copy-Item -LiteralPath $CudaLicense -Destination "$Stage\licenses\NVIDIA-CUDA-LICENSE.txt"
curl.exe --fail --silent --show-error --location --output "$Stage\licenses\audio.cpp-LICENSE.txt" `
    "https://raw.githubusercontent.com/0xShug0/audio.cpp/$AudioCPPCommit/LICENSE"
if ($LASTEXITCODE -ne 0) { throw "audio.cpp license download failed ($LASTEXITCODE)" }

Add-Type -AssemblyName System.IO.Compression.FileSystem
$zip = [IO.Compression.ZipFile]::OpenRead($FFmpegZip)
try {
    foreach ($entry in $zip.Entries) {
        if ($entry.FullName -eq "$FFmpegBuild/LICENSE.txt") {
            [IO.Compression.ZipFileExtensions]::ExtractToFile($entry, "$Stage\licenses\FFmpeg-LICENSE.txt")
        } elseif ($entry.FullName -match '^.+/bin/(ffmpeg\.exe|[a-z]+-\d+\.dll)$') {
            [IO.Compression.ZipFileExtensions]::ExtractToFile($entry, (Join-Path "$Stage\ffmpeg" $entry.Name))
        }
    }
} finally {
    $zip.Dispose()
}
& "$Stage\ffmpeg\ffmpeg.exe" -version | Set-Content -Encoding ascii "$Stage\licenses\FFmpeg-build.txt"
if ($LASTEXITCODE -ne 0) { throw "Staged FFmpeg could not run ($LASTEXITCODE)" }
Add-Content -Encoding ascii "$Stage\licenses\FFmpeg-build.txt" @(
    "", "Build archive: $FFmpegURL",
    "FFmpeg source: https://github.com/FFmpeg/FFmpeg/tree/8524289d26",
    "Build scripts: https://github.com/FFmpeg-Builds/FFmpeg-Builds"
)
Write-Host ("Staged runtime files in {0:F1}s" -f $timer.Elapsed.TotalSeconds)

$timer.Restart()
Push-Location $Root
try {
    go build -trimpath -ldflags "-s -w -H=windowsgui" -o "$Stage\BandScribe.exe" ./desktop
    if ($LASTEXITCODE -ne 0) { throw "Desktop build failed ($LASTEXITCODE)" }
    go build -trimpath -ldflags "-s -w" -o "$Stage\bandscribe-cli.exe" ./cmd/bandscribe
    if ($LASTEXITCODE -ne 0) { throw "CLI build failed ($LASTEXITCODE)" }
} finally {
    Pop-Location
}
Write-Host ("Built Go executables in {0:F1}s" -f $timer.Elapsed.TotalSeconds)

$archive = Join-Path $Out "BandScribe.7z"
$partial = Join-Path $Out "BandScribe.partial.7z"
if (Test-Path -LiteralPath $partial) { Remove-Item -LiteralPath $partial }
$timer.Restart()
& $SevenZip a -t7z -mx=1 -mmt=on $partial "$Stage\*" | Out-Null
if ($LASTEXITCODE -ne 0) { throw "7-Zip failed ($LASTEXITCODE)" }
Write-Host ("Compressed release archive in {0:F1}s" -f $timer.Elapsed.TotalSeconds)
$archiveBytes = (Get-Item -LiteralPath $partial).Length
if ($archiveBytes -ge 1000000000) { throw "Archive is $archiveBytes bytes (limit: 1 GB)" }
Move-Item -LiteralPath $partial -Destination $archive -Force
[ordered]@{
    staged_bytes = (Get-ChildItem -LiteralPath $Stage -Recurse -File | Measure-Object Length -Sum).Sum
    archive_7z_bytes = $archiveBytes
    archive_7z_mb = [math]::Round($archiveBytes / 1000000, 1)
} | ConvertTo-Json | Tee-Object (Join-Path $Out "size.json")
