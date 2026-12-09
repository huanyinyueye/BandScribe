# Makes the release files from a staged BandScribe folder (package_app.ps1):
#   BandScribe-<version>-windows-x64-<flavor>-setup.exe  the installer (Inno Setup)
#   BandScribe-<version>-windows-x64-<flavor>.7z         the portable folder, with Uninstall.cmd
#   SHA256SUMS.txt                                       their hashes, for the release page
param(
    [ValidateSet("gpu", "cpu")][string]$Flavor = "gpu",
    [string]$Out = "$PSScriptRoot\..\.cache\pkg",
    [string]$SevenZip = "C:\Program Files\7-Zip\7z.exe",
    [string]$Iscc
)
$ErrorActionPreference = "Stop"
$Root = (Resolve-Path -LiteralPath "$PSScriptRoot\..").Path
$Out = [IO.Path]::GetFullPath((Join-Path $Out $Flavor))
$Stage = Join-Path $Out "BandScribe"
if (-not (Test-Path -LiteralPath "$Stage\BandScribe.exe")) { throw "Stage $Stage first (package_app.ps1)" }
if (!$Iscc) {
    $Iscc = @("$env:LOCALAPPDATA\Programs\Inno Setup 6\ISCC.exe", "${env:ProgramFiles(x86)}\Inno Setup 6\ISCC.exe") |
        Where-Object { Test-Path -LiteralPath $_ } | Select-Object -First 1
    if (!$Iscc) { throw "Inno Setup 6 (ISCC.exe) not found: winget install JRSoftware.InnoSetup" }
}
$source = Get-Content -Raw -LiteralPath "$Root\internal\pipeline\runtime_windows.go"
if ($source -notmatch 'const Version = "([^"]+)"') { throw "No Version in internal/pipeline/runtime_windows.go" }
$version = $Matches[1]
$name = "BandScribe-$version-windows-x64-$Flavor"
$limit = if ($Flavor -eq "cpu") { 100000000 } else { 300000000 }
Get-ChildItem -LiteralPath $Out -File | Where-Object { $_.Name -like "BandScribe-*" -or $_.Name -eq "SHA256SUMS.txt" } |
    Remove-Item

$timer = [Diagnostics.Stopwatch]::StartNew()
$partial = Join-Path $Out "BandScribe.partial.7z"
# The archive holds the BandScribe folder itself, so it extracts to one folder.
& $SevenZip a -t7z -mx=9 -mmt=on $partial $Stage | Out-Null
if ($LASTEXITCODE -ne 0) { throw "7-Zip failed ($LASTEXITCODE)" }
$archiveBytes = (Get-Item -LiteralPath $partial).Length
if ($archiveBytes -ge $limit) { throw "Archive is $archiveBytes bytes (limit for ${Flavor}: $limit)" }
Move-Item -LiteralPath $partial -Destination (Join-Path $Out "$name.7z") -Force
Write-Host ("Compressed the portable archive in {0:F1}s" -f $timer.Elapsed.TotalSeconds)

$timer.Restart()
& $Iscc /Q "/DAppVersion=$version" "/DFlavor=$Flavor" "/DStage=$Stage" "/DOutDir=$Out" "$PSScriptRoot\installer\BandScribe.iss"
if ($LASTEXITCODE -ne 0) { throw "Inno Setup failed ($LASTEXITCODE)" }
$installerBytes = (Get-Item -LiteralPath (Join-Path $Out "$name-setup.exe")).Length
if ($installerBytes -ge $limit) { throw "Installer is $installerBytes bytes (limit for ${Flavor}: $limit)" }
Write-Host ("Built the installer in {0:F1}s" -f $timer.Elapsed.TotalSeconds)

& "$PSScriptRoot\release_checksums.ps1" -Dir $Out
[ordered]@{
    flavor = $Flavor
    version = $version
    staged_bytes = (Get-ChildItem -LiteralPath $Stage -Recurse -File | Measure-Object Length -Sum).Sum
    archive_7z_bytes = $archiveBytes
    archive_7z_mb = [math]::Round($archiveBytes / 1000000, 1)
    installer_bytes = $installerBytes
    installer_mb = [math]::Round($installerBytes / 1000000, 1)
} | ConvertTo-Json | Tee-Object (Join-Path $Out "size.json")
