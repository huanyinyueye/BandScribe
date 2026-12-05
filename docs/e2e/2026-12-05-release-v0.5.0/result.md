# v0.5.0 release verification

2026-12-05, Windows. Built from commit 9519b16 (version set to 0.5.0) in a clean worktree, so other sessions' uncommitted changes in the main checkout are not in the package. This record is the only later change.

- `go build ./...` and `go vet` (desktop, stereo, pipeline) succeeded in a clean worktree at e7fa5d1, and `npm run build` succeeded at 9519b16.
- `scripts/package_app.ps1`:
  - GPU (`.cache/audiocpp-runtime-gpu`, cuBLAS delay-loaded): 314 files, 282,940,649 bytes staged, 7z archive 181,935,452 bytes. SHA-256 `7600F240A0C7ED594835DD59B03B18527C87EF9BE1E9C3374B89468A263E31CE`.
  - CPU (`.cache/audiocpp-runtime-cpu`): 313 files, 107,492,293 bytes staged, 7z archive 28,371,767 bytes. SHA-256 `008C0DDC50445CF48DF55BB5C396D1E658270CA7DD3380A17D4E0EA9B2416CB0`.
- The 7-Zip integrity test passed for both archives. Each was extracted into a fresh folder (`.cache/release-v0.5.0-check/<flavor>/`), and `BandScribe.exe` was started with a system-only PATH, an empty model cache (`BANDSCRIBE_MODEL_CACHE`) and an empty projects folder (`BANDSCRIBE_PROJECTS`).
  - Each build was still running with its window open after 8 seconds.
  - `/api/doctor` reports version 0.5.0 and `overall: ok` for both. GPU lists CUDA0 and CPU; the CPU build lists only CPU.
  - The packaged `bandscribe-cli.exe` printed its usage.
- Not run from the packages: a model download, a transcription, or the review page. The new features were run end to end in e2e builds; see `../2026-12-04-dual-guitar/result.md` and `../2026-12-05-part-settings/result.md`.
