# Packaged install: native first run from a fresh extraction

Date: 2026-12-01. Source: branch `native-review-workflows` rebased on `origin/master` (`1ccfaef`).

## Package

- `scripts/package_app.ps1` with the staged `.cache/audiocpp-runtime` and the current `gui/dist`.
- `BandScribe.7z`: 624,323,340 bytes (limit 1 GB), staged 943,259,422 bytes.
- SHA-256 `3dcb946ce445ccd4411a3904f4db6e57143d402f162ebbab5dcb002614ec6e11`.

## Run

Extracted to an empty folder and launched the packaged `BandScribe.exe` through the native UI Automation harness
(`first-run` stage of `.cache/e2e-native-review/native-e2e.ps1`, pointed at the packaged executable), with:

- `PATH` limited to the Windows system folders (no CUDA, FFmpeg, Go, Node or Python on PATH),
- `CUDA_VISIBLE_DEVICES=-1`, no Hugging Face token, empty `BANDSCRIBE_MODEL_CACHE`.

Steps: native home → pick `first.mp3` → 開始轉譜 → wait for `done`.

## Result

- Pass. The run defaulted to the `lightweight` profile and downloaded the four basic models
  (Beat This!, HTDemucs 6s, Basic Pitch, ADTOF; 264 MB on disk) into the empty cache.
- Exports `.gp`, `.gp5`, `.mid`, `.musicxml` were all non-empty; alphaTab read back 574 note heads matching the score.
- The model page showed all four as downloaded with the real cache path. WebView2 never started during the native flow.

![Exports](03-exports.png)
![Models](04-models.png)

## Not verified

- A machine without WebView2 installed, a physical machine with no GPU, and Guitar Pro 8 opening the files.
