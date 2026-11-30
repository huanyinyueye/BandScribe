param(
    [Parameter(Mandatory)][string]$Out,
    [Parameter(Mandatory)][string]$Temp
)
$ErrorActionPreference = "Stop"
$archive = Join-Path $Temp "BandScribe-windows-x64-cuda.7z"
$expectedHash = "5a636ba05d3caa0af45e403f88585ef67d0c04051a69464ad996d8845a02f14a"
New-Item -ItemType Directory -Force -Path $Temp | Out-Null
if (!(Test-Path -LiteralPath $archive -PathType Leaf)) {
    $url = "https://github.com/huanyinyueye/BandScribe/releases/download/v0.2.0/BandScribe-windows-x64-cuda.7z"
    curl.exe --fail --silent --show-error --location --max-time 90 --output "$archive.part" $url
    if ($LASTEXITCODE -ne 0) { throw "Published CUDA package download failed ($LASTEXITCODE)" }
    Move-Item -LiteralPath "$archive.part" -Destination $archive -Force
}
if ((Get-FileHash -LiteralPath $archive).Hash -ne $expectedHash) {
    throw "Published CUDA package SHA-256 mismatch"
}

$staging = Join-Path $Temp "runtime-$([Guid]::NewGuid())"
$members = @(
    "audiocpp/audiocpp_cli.exe", "audiocpp/cublas64_13.dll", "audiocpp/cublasLt64_13.dll",
    "audiocpp/cudart64_13.dll", "audiocpp/model_specs/*.json", "licenses/NVIDIA-CUDA-LICENSE.txt"
)
& "$env:ProgramFiles\7-Zip\7z.exe" x -y "-o$staging" $archive @members | Out-Null
if ($LASTEXITCODE -ne 0) { throw "Published CUDA runtime extraction failed ($LASTEXITCODE)" }

$contents = Get-ChildItem -LiteralPath "$staging\audiocpp"
New-Item -ItemType Directory -Force -Path $Out | Out-Null
Copy-Item -LiteralPath $contents.FullName -Destination $Out -Recurse -Force
Copy-Item -LiteralPath "$staging\licenses\NVIDIA-CUDA-LICENSE.txt" -Destination $Out -Force
Write-Host "Restored the verified v0.2.0 CUDA runtime"
