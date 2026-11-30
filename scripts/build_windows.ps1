param(
    [string]$Cuda = "C:\Program Files\NVIDIA GPU Computing Toolkit\CUDA\v13.1",
    [string]$Out = "$PSScriptRoot\..\.cache\pkg",
    [switch]$InstallGui,
    [string]$PrebuiltRuntime
)
$ErrorActionPreference = "Stop"
$buildTimer = [Diagnostics.Stopwatch]::StartNew()
$root = (Resolve-Path -LiteralPath "$PSScriptRoot\..").Path
$runtime = $PrebuiltRuntime

$jobs = @(
    Start-ThreadJob -Name "WebView" -ArgumentList "$root\gui", ([bool]$InstallGui) -ScriptBlock {
        param($gui, $install)
        $ErrorActionPreference = "Stop"
        Set-Location -LiteralPath $gui
        if ($install -or -not (Test-Path -LiteralPath "node_modules\@coderline\alphatab\package.json")) {
            npm ci
            if ($LASTEXITCODE -ne 0) { throw "npm ci failed ($LASTEXITCODE)" }
        }
        npm run build
        if ($LASTEXITCODE -ne 0) { throw "WebView build failed ($LASTEXITCODE)" }
    }
    Start-ThreadJob -Name "bsdsp" -ArgumentList $root -ScriptBlock {
        param($root)
        $ErrorActionPreference = "Stop"
        & "$root\native\bsdsp\build.ps1"
    }
    Start-ThreadJob -Name "ONNX Runtime bridge" -ArgumentList $root -ScriptBlock {
        param($root)
        $ErrorActionPreference = "Stop"
        & "$root\native\bsinfer\build.ps1"
    }
)
if (!$runtime) {
    $runtime = Join-Path $root ".cache\audiocpp-release-runtime"
    $jobs += Start-ThreadJob -Name "audio.cpp" -ArgumentList $root, $Cuda, $runtime -ScriptBlock {
        param($root, $cuda, $runtime)
        $ErrorActionPreference = "Stop"
        & "$root\native\audiocpp\build.ps1" -Cuda $cuda -Out $runtime
        Copy-Item -LiteralPath "$cuda\LICENSE" -Destination "$runtime\NVIDIA-CUDA-LICENSE.txt"
    }
}

try {
    Receive-Job -Job $jobs -Wait -ErrorAction Continue
    foreach ($job in $jobs) {
        $seconds = ($job.PSEndTime - $job.PSBeginTime).TotalSeconds
        Write-Host ("{0} {1} in {2:F1}s" -f $job.Name, $job.State, $seconds)
    }
    $failed = $jobs | Where-Object State -ne "Completed"
    if ($failed) { throw "Windows build failed: $($failed.Name -join ', ')" }
} finally {
    $jobs | Remove-Job -Force
}

$timer = [Diagnostics.Stopwatch]::StartNew()
& "$PSScriptRoot\package_app.ps1" -Cuda $Cuda -Runtime $runtime -Out $Out
Write-Host ("Packaged in {0:F1}s" -f $timer.Elapsed.TotalSeconds)
Write-Host ("Windows CUDA build and package in {0:F1}s" -f $buildTimer.Elapsed.TotalSeconds)
