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

## GitHub Releases

Pushing a `v*` tag runs `.github/workflows/release.yml`. The Windows x64 job
installs CUDA 13.1.1, builds the GUI, bsdsp, bsinfer and audio.cpp, and runs
`scripts/package_app.ps1` to build the Go binaries and stage the native runtime.
The publish job attaches `BandScribe-windows-x64.7z` to the release for that
tag. The archive includes model configurations and conversion descriptions.
The application downloads the weights on first use.

The macOS arm64 job publishes `BandScribe-macos-arm64.dmg` when its package
step runs successfully. The current job reports the port as pending. Windows
can publish its archive independently. The macOS package needs:

- A Darwin desktop entry point and a WKWebView host in place of the Windows
  WebView2 entry point, along with Darwin GUI server and CLI pipeline files.
- Darwin builds of bsdsp and libsoxr and Go bindings for their `.dylib` files.
  The bsinfer bridge needs a macOS ONNX Runtime provider and bindings in
  place of DirectML and Windows DLL loading.
- A pinned Darwin audio.cpp build for BS-RoFormer, HTDemucs and MuScriptor,
  platform-specific executable discovery, and a redistributable FFmpeg build.
- `scripts/package_app_macos.sh`, which accepts the output DMG path as its
  first argument. It must stage the desktop, CLI, compiled GUI, native
  libraries, model specifications and licenses in a relocatable `.app`
  bundle, then create the DMG with `hdiutil`. Model weights download on first
  use. Signed and notarized distribution needs Apple signing credentials.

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
