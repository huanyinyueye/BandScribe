# v0.4.0 release verification

2026-12-02, Windows. Release built from commit 4a121ff (version set to 0.4.0). This record is the only later change.

- `go build ./...` and `npm run build` succeeded in the main checkout. gitleaks found no leaks in the 32 commits pushed to `origin/master`.
- `scripts/package_app.ps1` built the Windows CUDA package: 317 files, 947,986,749 bytes staged, 7z archive 625,780,106 bytes (under the 1 GB limit). SHA-256 `5843D31320701F19A4F7732AAE5010E755AFAEF54BB20247E1C90C6897DD046C`.
- 7-Zip integrity test passed. Extracted into a fresh directory (`.cache/release-v0.4.0-check/`) and started `BandScribe.exe` with a system-only PATH, an empty model cache and an empty projects folder: it was still running with its window after 8 seconds, and the settings page shows BandScribe 0.4.0, runtime 0.4.0 and the CUDA device (`fresh-settings.png`). The packaged `bandscribe-cli.exe` printed its usage.
- Not run from the package: a model download, a transcription, or the review. The features in this release were run end to end in the e2e build; see `../2026-12-02-style-a/result.md`.
