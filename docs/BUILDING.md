# Building BandScribe

The Windows desktop and CLI use Go and native inference libraries. Model
weights download and prepare on first use. Keep weights out of Git and the
distribution archive.

## Windows development

Install Go 1.27.3 or newer, Node.js and npm, Visual Studio 2022 C++ build tools,
CMake, CUDA Toolkit 13.1, and Microsoft Edge WebView2. From the repository root:

```powershell
Push-Location gui
npm ci
npm run build
Pop-Location
powershell -ExecutionPolicy Bypass -File .\native\bsdsp\build.ps1
powershell -ExecutionPolicy Bypass -File .\native\bsinfer\build.ps1
powershell -ExecutionPolicy Bypass -File .\native\audiocpp\build.ps1
go run ./desktop
```

The audio.cpp build applies the patches in `native/audiocpp/` to the pinned
source revision and stages the runtime in `.cache/audiocpp-runtime/`.
Pass `-Cuda` for a different toolkit path. For local builds, `-CudaArch 89`
limits the build to RTX 40 series GPUs. Use the script defaults for release builds.

`BANDSCRIBE_FFMPEG` can point to a local `ffmpeg.exe` for decoding MP3 during
development. The packaged runtime finds FFmpeg beside the app under `ffmpeg/`.
Run the CLI from the repository with `go run ./cmd/bandscribe transcribe song.wav`.
Build the standalone score exporter with
`go build -o .\bin\bandscribe-export.exe ./cmd/bandscribe-export`.

## Package

After building the GUI and native runtimes, run:

```powershell
powershell -ExecutionPolicy Bypass -File .\scripts\package_app.ps1
```

The script requires 7-Zip. It stages the desktop, CLI, GUI, FFmpeg, native
libraries, model structures and conversion plans under `.cache/pkg/BandScribe/`.
It creates `BandScribe.7z` and reports byte counts in `size.json`.
Pass `-Runtime` when packaging a runtime built into a custom directory.

## Verify

```powershell
go build ./...
go test ./...
Push-Location gui
npm run build
Pop-Location
```

Record a complete run from a fresh extraction in
`docs/e2e/<date>-<slug>/result.md`. Set `BANDSCRIBE_MODEL_CACHE` to a new
directory and use a system-only `PATH`. Import a song, transcribe it, open the
score in the desktop viewer, and verify `.gp`, `.gp5`, `.mid`, and `.musicxml`.

## Developer comparisons

The last commit with the Python reference pipeline is `ec62244`. Use a
separate checkout of that revision to reproduce the Python baselines and the
old Python-dependent benchmarks. The current tree keeps standalone model
conversion and score comparison tools under `scripts/` and `benchmarks/`.
