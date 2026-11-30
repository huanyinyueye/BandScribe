param(
    [Parameter(Mandatory)][string]$Out,
    [string]$Downloads = "$Out-downloads"
)
$ErrorActionPreference = "Stop"
$baseUrl = "https://developer.download.nvidia.com/compute/cuda/redist"
$packages = [ordered]@{
    "cuda_cccl/windows-x86_64/cuda_cccl-windows-x86_64-13.1.115-archive.zip" = "23dd0b6cde26c5a3c9a86e9e29f4067449e32e0e6e220c2a9ffbaeee32277db3"
    "cuda_crt/windows-x86_64/cuda_crt-windows-x86_64-13.1.115-archive.zip" = "70ceb7b7c5ef29fab700000fd0b127b7ffd4c8a78eac413ed2c39eb94437580c"
    "cuda_cudart/windows-x86_64/cuda_cudart-windows-x86_64-13.1.80-archive.zip" = "e6f76dba2be1850a08168e90d868b12368aacb6c7d71871efb019f2d9648e877"
    "cuda_nvcc/windows-x86_64/cuda_nvcc-windows-x86_64-13.1.115-archive.zip" = "cd3865bed3035f8773e4a6b6a83e78c57d704fdd136707e2d4813dda9b39e416"
    "libcublas/windows-x86_64/libcublas-windows-x86_64-13.2.1.1-archive.zip" = "b00be5cda504da494a5f6b72a24f53254f97d4d47e8933ecc3993ad58b6b2ad2"
    "libcufft/windows-x86_64/libcufft-windows-x86_64-12.1.0.78-archive.zip" = "b0a3df65c6ce60dc1aa695f47159a26d5172ac7411045abaeea2fbe948a42746"
    "libnvvm/windows-x86_64/libnvvm-windows-x86_64-13.1.115-archive.zip" = "79467dd741bb2e13b63370446d0049e6a382b0955b001ab65f2fb37a6a0ff9b7"
    "visual_studio_integration/windows-x86_64/visual_studio_integration-windows-x86_64-13.1.115-archive.zip" = "aaf8f686350bd3e739412dd96052ed5b61ad969792bc4015228224a5c86a3ea7"
}

New-Item -ItemType Directory -Force -Path $Out, $Downloads | Out-Null
$downloadsRoot = (Resolve-Path -LiteralPath $Downloads).Path
$verified = @($packages.GetEnumerator() | ForEach-Object -ThrottleLimit 8 -Parallel {
    $ErrorActionPreference = "Stop"
    $archive = Join-Path $using:downloadsRoot ([IO.Path]::GetFileName($_.Key))
    if (!(Test-Path -LiteralPath $archive -PathType Leaf) -or (Get-FileHash -LiteralPath $archive).Hash -ne $_.Value) {
        curl.exe --fail --silent --show-error --location --retry 3 --output "$archive.part" "$using:baseUrl/$($_.Key)"
        if ($LASTEXITCODE -ne 0) { throw "CUDA download failed for $($_.Key) ($LASTEXITCODE)" }
        if ((Get-FileHash -LiteralPath "$archive.part").Hash -ne $_.Value) {
            throw "CUDA archive SHA-256 mismatch for $($_.Key)"
        }
        Move-Item -LiteralPath "$archive.part" -Destination $archive -Force
    }
    $archive
})
if ($verified.Count -ne $packages.Count) { throw "CUDA download did not verify all archives" }

foreach ($path in $packages.Keys) {
    $archive = Join-Path $downloadsRoot ([IO.Path]::GetFileName($path))
    $destination = $Out
    if ($path.StartsWith("visual_studio_integration/")) {
        $destination = Join-Path $Out "extras"
        New-Item -ItemType Directory -Force -Path $destination | Out-Null
    }
    tar.exe -xf $archive -C $destination --strip-components 1
    if ($LASTEXITCODE -ne 0) { throw "CUDA extraction failed for $path ($LASTEXITCODE)" }
}

& (Join-Path $Out "bin\nvcc.exe") --version
if ($LASTEXITCODE -ne 0) { throw "nvcc failed ($LASTEXITCODE)" }
