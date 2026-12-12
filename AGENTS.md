# BandScribe repo rules

`CLAUDE.md` is linked to this file (hard link now; a symlink once Windows Developer Mode is on). Edit `AGENTS.md` in place.

## Inference runtime: audio.cpp first

- New or replacement models (separation, transcription, beats, anything on the hot path) run through audio.cpp by default: add or patch the model in audio.cpp and call `audiocpp_cli` from Go.
- audio.cpp changes live as patches in `native/audiocpp/` against the pinned commit; `native/audiocpp/build.ps1` rebuilds the CLI and stages `.cache/audiocpp-runtime/`. Never depend on a checkout in `%TEMP%`.
- Use ONNX Runtime when the pinned audio.cpp version cannot reproduce a model. Torch is available to developer conversion and comparison tools.
- Accept a port only after comparing it with the torch version on a whole song (Neo-Aspect): per-stem SI-SDR for separation, note F1 against `out/reference/neo.json` for transcription (guitar 30–90 s must stay ≥ 0.655), beat and bar positions for beat tracking. Record the numbers in `docs/e2e/<date>-<slug>/result.md`.
- Weights are never bundled: they download from Hugging Face (or the registry URL) on first launch and are converted locally without torch.
- Pitched transcription uses MuScriptor medium as primary with Dettato (`transcriber.onnx`, ONNX Runtime DirectML/CPU) as second opinion (no pitched secondary-only notes added), guitar ±1 semitone pitch voting + power-chord octave filtering, and bass 50 ms monophonic harmonic filtering; drums remain MuScriptor + ADTOF; Basic Pitch (`nmp.onnx`) is retained in the registry only for `internal/techdetect` pitch-contour bend/vibrato detection.

## Where the engines plug in

- `internal/audiocpp` finds the runtime (`BANDSCRIBE_AUDIOCPP`, `audiocpp/`, then `.cache/audiocpp-runtime/`), lists devices and runs the CLI. The CLI prints full results on stdout: always send stdout to a file during manual runs.
- `internal/pipeline` dispatches inference from the model IDs in `bandscribe/models/defaults.yaml`. `internal/models` verifies the downloads and prepares weights for first use. Static model structure and conversion plans live under `bandscribe/models/`.
- `scripts/package_app.ps1 -Flavor gpu|cpu` stages the Go desktop and CLI, WebView assets, FFmpeg and the native inference runtimes. Limits: GPU 7z < 300 MB, CPU 7z < 100 MB. Never bundle cuBLAS: the GPU CLI delay-loads it and `internal/audiocpp/cublas_windows.go` downloads NVIDIA's archive on first GPU use. FFmpeg is the small static build from `native/ffmpeg/build.ps1` (WSL); add a codec, muxer or filter there before using it from Go. Verify each flavor from a fresh extraction with an empty model cache and a system-only PATH.

## Layout

- `desktop/` the native MyGo shell (home, song card, queue, models, settings). `internal/gui` the local HTTP API both the shell and the WebView call.
- `gui/src/` the WebView pages, by feature: `app/` (browser shell, home, queue, model setup), `review/` (score review and its editors), `scoreio/` (score import, reference scores, MusicXML), `export/` (PDF, MIDI, backing tracks, contributions), `shared/` (API clients, icons, display helpers). Put new code in the folder of the feature it serves.
- `tools/` developer-only code that is never packaged: `tools/models/` (torch → ONNX conversion, Python), `tools/benchmarks/` (scoring against Guitar Pro references), `tools/gp-tables/` (regenerates the Go GP tables from alphaTab). `scripts/` holds only the build and package scripts.

## Verify

- Go: `go build ./...`.
- GUI: `npm run build` in `gui/`.
