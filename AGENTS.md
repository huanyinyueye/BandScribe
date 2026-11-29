# BandScribe repo rules

`CLAUDE.md` is linked to this file (hard link now; a symlink once Windows Developer Mode is on). Edit `AGENTS.md` in place.

## Inference runtime: audio.cpp first

- New or replacement models (separation, transcription, beats, anything on the hot path) run through audio.cpp by default: add or patch the model in audio.cpp and call `audiocpp_cli` from Go.
- audio.cpp changes live as patches in `native/audiocpp/` against the pinned commit; `native/audiocpp/build.ps1` rebuilds the CLI and stages `.cache/audiocpp-runtime/`. Never depend on a checkout in `%TEMP%`.
- Use ONNX Runtime when the pinned audio.cpp version cannot reproduce a model. Torch is available to developer conversion and comparison tools.
- Accept a port only after comparing it with the torch version on a whole song (Neo-Aspect): per-stem SI-SDR for separation, note F1 against `out/reference/neo.json` for transcription (guitar 30–90 s must stay ≥ 0.655), beat and bar positions for beat tracking. Record the numbers in `docs/e2e/<date>-<slug>/result.md`.
- Weights are never bundled: they download from Hugging Face (or the registry URL) on first launch and are converted locally without torch.
- The MuScriptor + Basic Pitch cross-model consensus stays as is when backends change.

## Where the engines plug in

- `internal/audiocpp` finds the runtime (`BANDSCRIBE_AUDIOCPP`, `audiocpp/`, then `.cache/audiocpp-runtime/`), lists devices and runs the CLI. The CLI prints full results on stdout: always send stdout to a file during manual runs.
- `internal/pipeline` dispatches inference from the model IDs in `bandscribe/models/defaults.yaml`. `internal/models` verifies the downloads and prepares weights for first use. Static model structure and conversion plans live under `bandscribe/models/`.
- `scripts/package_app.ps1` stages the Go desktop and CLI, WebView assets, FFmpeg and the native inference runtimes. Keep the 7z archive under 1 GB. Verify it from a fresh extraction with an empty model cache and a system-only PATH.

## Verify

- Go: `go build ./...` and `go test ./...`.
- GUI: `npm run build` in `gui/`.
