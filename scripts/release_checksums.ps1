# Writes SHA256SUMS.txt for the release files in -Dir, in the format sha256sum -c reads.
# Run it again after signing: a signature changes the file.
param([Parameter(Mandatory)][string]$Dir)
$ErrorActionPreference = "Stop"
$lines = Get-ChildItem -LiteralPath $Dir -File |
    Where-Object { $_.Name -like "BandScribe-*.7z" -or $_.Name -like "BandScribe-*-setup.exe" } |
    Sort-Object Name |
    ForEach-Object { "{0}  {1}" -f (Get-FileHash -Algorithm SHA256 -LiteralPath $_.FullName).Hash.ToLowerInvariant(), $_.Name }
if (!$lines) { throw "No release files in $Dir" }
[IO.File]::WriteAllText((Join-Path $Dir "SHA256SUMS.txt"), (($lines -join "`n") + "`n"))
$lines | Write-Host
