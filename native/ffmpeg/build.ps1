# Builds the small static ffmpeg.exe in WSL (see build.sh) into .cache/ffmpeg-min.
#   pwsh native/ffmpeg/build.ps1 [-Distro Ubuntu]
param([string]$Distro = "Ubuntu")
$ErrorActionPreference = "Stop"
$root = (Resolve-Path "$PSScriptRoot\..\..").Path
function ConvertTo-WslPath($path) {
    $full = [IO.Path]::GetFullPath($path)
    "/mnt/" + $full.Substring(0, 1).ToLowerInvariant() + $full.Substring(2).Replace('\', '/')
}
$script = ConvertTo-WslPath "$PSScriptRoot\build.sh"
$out = ConvertTo-WslPath "$root\.cache\ffmpeg-min"
wsl.exe -d $Distro -- bash -lc "bash '$script' ~/bandscribe-ffmpeg '$out'"
if ($LASTEXITCODE -ne 0) { throw "FFmpeg build failed ($LASTEXITCODE)" }
Write-Host "FFmpeg staged in $root\.cache\ffmpeg-min"
