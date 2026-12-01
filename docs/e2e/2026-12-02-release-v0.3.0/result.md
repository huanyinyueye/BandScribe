# v0.3.0 release verification

2026-12-02, Windows. Release built from commit 6325d5f. The release record is the only subsequent source change.

- `go build ./...` and `npm run build` succeeded in the main checkout.
- Built Windows CUDA package with the existing audio.cpp release runtime. Native bsinfer and bsdsp were rebuilt; existing running processes locked the checkout copies, so the freshly built DLLs were inserted into the package after packaging.
- 7-Zip integrity test passed; archive is 625,681,705 bytes, SHA-256 D6B1BABD3E4F85FC7DF992462C83C26F7B3D0CDD11BF228348E9CEA5D7542C64.
- Extracted the archive into a fresh directory, used a system-only PATH and an empty model directory, and started BandScribe.exe; it remained running for five seconds.
- With the extracted CLI and a copied existing score, ran summary, applied a tempo edit (revision 1), exported GP with built-in readback validation, and rendered a PNG. Outputs and command logs are in `.cache/release-v0.3.0-check/`.
- Did not run a fresh model download or full audio transcription, interact with the desktop UI, or open the exported file in Guitar Pro or MuseScore during this release verification. Earlier integrated-feature checks and limitations are recorded in `../2026-12-02-parity-integration/result.md`.
