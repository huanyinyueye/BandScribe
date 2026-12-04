# Stages and compresses a Windows release.
#   gpu: CUDA audio.cpp (native/audiocpp/build.ps1 -Flavor gpu); cuBLAS downloads on first GPU use.
#   cpu: CPU-only audio.cpp (native/audiocpp/build.ps1 -Flavor cpu).
# Both need gui/dist (npm run build) and the small FFmpeg (native/ffmpeg/build.ps1).
param(
    [ValidateSet("gpu", "cpu")][string]$Flavor = "gpu",
    [string]$Out = "$PSScriptRoot\..\.cache\pkg",
    [string]$Cuda = "C:\Program Files\NVIDIA GPU Computing Toolkit\CUDA\v13.1",
    [string]$SevenZip = "C:\Program Files\7-Zip\7z.exe",
    [string]$Runtime,
    [string]$FFmpeg = "$PSScriptRoot\..\.cache\ffmpeg-min"
)
$ErrorActionPreference = "Stop"
$timer = [Diagnostics.Stopwatch]::StartNew()
$Root = (Resolve-Path -LiteralPath "$PSScriptRoot\..").Path
if (!$Runtime) {
    $Runtime = "$Root\.cache\audiocpp-runtime" + $(if ($Flavor -eq "cpu") { "-cpu" } else { "" })
}
$limit = if ($Flavor -eq "cpu") { 100000000 } else { 300000000 }
$Out = [IO.Path]::GetFullPath((Join-Path $Out $Flavor))
$Stage = Join-Path $Out "BandScribe"
$Runtime = [IO.Path]::GetFullPath($Runtime)
$FFmpeg = [IO.Path]::GetFullPath($FFmpeg)
$Models = Join-Path $Root "bandscribe\models"
$AlphaTab = Join-Path $Root "gui\node_modules\@coderline\alphatab"
$PDFJS = Join-Path $Root "gui\node_modules\pdfjs-dist"
$AudioCPPCommit = "04a37f2e80ff2dbcdd84cc67848a970bd02a73e0"

$required = @($SevenZip, "$Runtime\audiocpp_cli.exe", "$Root\gui\dist\index.html", "$FFmpeg\ffmpeg.exe")
if ($Flavor -eq "gpu") { $required += "$Cuda\LICENSE" }
foreach ($path in $required) {
    if (-not (Test-Path -LiteralPath $path -PathType Leaf)) { throw "Missing $path" }
}
# The CPU build must not depend on CUDA; the GPU build must start without cuBLAS (delay-loaded).
$dumpbin = Get-ChildItem "${env:ProgramFiles}\Microsoft Visual Studio\2022\*\VC\Tools\MSVC\*\bin\Hostx64\x64\dumpbin.exe" |
    Select-Object -Last 1
if ($dumpbin) {
    $imports = & $dumpbin.FullName /nologo /dependents "$Runtime\audiocpp_cli.exe" | Out-String
    $section = ($imports -split "Image has the following delay load dependencies:")[0]
    if ($section -match "(?i)cublas|cudart") { throw "$Runtime\audiocpp_cli.exe loads CUDA libraries at startup" }
}

New-Item -ItemType Directory -Force -Path $Out | Out-Null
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
Copy-Item -LiteralPath "$Runtime\audiocpp_cli.exe" -Destination "$Stage\audiocpp"
foreach ($name in "bs_roformer.json", "muscriptor.json", "htdemucs_6stems.json") {
    Copy-Item -LiteralPath "$Runtime\model_specs\$name" -Destination "$Stage\audiocpp\model_specs"
}
foreach ($name in "msvcp140.dll", "msvcp140_1.dll", "vcomp140.dll", "vcruntime140.dll", "vcruntime140_1.dll") {
    Copy-Item -LiteralPath "$env:SystemRoot\System32\$name" -Destination $Stage
}
foreach ($name in "msvcp140.dll", "vcomp140.dll", "vcruntime140.dll", "vcruntime140_1.dll") {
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
if ($Flavor -eq "gpu") {
    Copy-Item -LiteralPath "$Cuda\LICENSE" -Destination "$Stage\licenses\NVIDIA-CUDA-LICENSE.txt"
}
curl.exe --fail --silent --show-error --location --output "$Stage\licenses\audio.cpp-LICENSE.txt" `
    "https://raw.githubusercontent.com/0xShug0/audio.cpp/$AudioCPPCommit/LICENSE"
if ($LASTEXITCODE -ne 0) { throw "audio.cpp license download failed ($LASTEXITCODE)" }

Copy-Item -LiteralPath "$FFmpeg\ffmpeg.exe" -Destination "$Stage\ffmpeg"
Copy-Item -LiteralPath "$FFmpeg\LICENSE.md" -Destination "$Stage\licenses\FFmpeg-LICENSE.md"
Copy-Item -LiteralPath "$FFmpeg\COPYING.LGPLv2.1" -Destination "$Stage\licenses\FFmpeg-COPYING.LGPLv2.1.txt"
Copy-Item -LiteralPath "$FFmpeg\lame-COPYING" -Destination "$Stage\licenses\LAME-COPYING.txt"
& "$Stage\ffmpeg\ffmpeg.exe" -hide_banner -buildconf | Set-Content -Encoding ascii "$Stage\licenses\FFmpeg-build.txt"
if ($LASTEXITCODE -ne 0) { throw "Staged FFmpeg could not run ($LASTEXITCODE)" }
$FFmpegCommit = (Get-Content -LiteralPath "$FFmpeg\ffmpeg-commit.txt").Trim()
Add-Content -Encoding ascii "$Stage\licenses\FFmpeg-build.txt" @(
    "", "FFmpeg source: https://github.com/FFmpeg/FFmpeg/tree/$FFmpegCommit",
    "LAME source: https://sourceforge.net/projects/lame/files/lame/3.100/",
    "Build script: native/ffmpeg/build.sh in the BandScribe repository"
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

$archive = Join-Path $Out "BandScribe-windows-x64-$Flavor.7z"
$partial = Join-Path $Out "BandScribe.partial.7z"
if (Test-Path -LiteralPath $partial) { Remove-Item -LiteralPath $partial }
$timer.Restart()
& $SevenZip a -t7z -mx=9 -mmt=on $partial "$Stage\*" | Out-Null
if ($LASTEXITCODE -ne 0) { throw "7-Zip failed ($LASTEXITCODE)" }
Write-Host ("Compressed release archive in {0:F1}s" -f $timer.Elapsed.TotalSeconds)
$archiveBytes = (Get-Item -LiteralPath $partial).Length
if ($archiveBytes -ge $limit) { throw "Archive is $archiveBytes bytes (limit for ${Flavor}: $limit)" }
Move-Item -LiteralPath $partial -Destination $archive -Force
[ordered]@{
    flavor = $Flavor
    staged_bytes = (Get-ChildItem -LiteralPath $Stage -Recurse -File | Measure-Object Length -Sum).Sum
    archive_7z_bytes = $archiveBytes
    archive_7z_mb = [math]::Round($archiveBytes / 1000000, 1)
} | ConvertTo-Json | Tee-Object (Join-Path $Out "size.json")
