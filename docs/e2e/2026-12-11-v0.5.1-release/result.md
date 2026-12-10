# v0.5.1 release

Release: https://github.com/huanyinyueye/BandScribe/releases/tag/v0.5.1 (tag at 762df77).

## CI fixes needed to build the GPU package
- The runner had no small FFmpeg (`.cache\ffmpeg-min`), so packaging failed since the GPU/CPU split. A Linux job now cross-builds it with `native/ffmpeg/build.sh` (cached by the script's hash) and hands it to the Windows job.
- `build.sh` wrote to a relative output dir after `cd`: it now resolves the dir first.
- `apt-get install mingw-w64` took almost an hour on the runner's mirror; only the x86-64 toolchain is installed now.
- With the CUDA runtime restored from cache there is no toolkit, so `package_app.ps1` takes the CUDA license from the staged runtime.
- Run 48605145073 succeeded: GPU setup 185 MB, 7z 183 MB, provenance attested. SignPath is not set up, so the installer is unsigned.

## Assets
- GPU setup + 7z from CI; CPU setup + 7z packaged on this machine from 91d6ea7 (no code differences to the tag, only CI and packaging scripts changed after it). One combined `SHA256SUMS.txt`.

## Checked from the published release
- Downloaded the GPU setup with `gh release download`; its SHA-256 matches `SHA256SUMS.txt`; `gh attestation verify -R huanyinyueye/BandScribe` passes.
- Silent install with `/TASKS=noshare`: Installed apps entry shows 0.5.1; the app starts; `/api/shared` reports `declined`, `ask: false`. The bundled FFmpeg is the new `8524289-bandscribe` build.
- `bandscribe-cli uninstall --yes` and `unins000.exe /VERYSILENT` removed everything except the old locked `a.sock`.

## Not verified
- No transcription on the GPU package (CUDA inference not exercised from the release build).
- The CPU assets were not re-downloaded from the release (they are the local files whose hashes are in `SHA256SUMS.txt`).
- Installer wizard screens.
