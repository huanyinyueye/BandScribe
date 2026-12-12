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
Pop-Location
```

Run `npm ci` again when the lockfile changes. Build the native runtimes when
setting up the checkout or changing native code:

```powershell
powershell -ExecutionPolicy Bypass -File .\native\bsdsp\build.ps1
powershell -ExecutionPolicy Bypass -File .\native\bsinfer\build.ps1
powershell -ExecutionPolicy Bypass -File .\native\audiocpp\build.ps1 -CudaArch native
```

For Go and UI changes, rebuild the WebView assets as needed and launch the app:

```powershell
npm --prefix gui run build
go run ./desktop
```

The audio.cpp build applies the patches in `native/audiocpp/` to the pinned
source revision and stages the CLI runtime in `.cache/audiocpp-runtime/`.
`-CudaArch native` builds for the installed GPU, using its own CMake build
directory. The next build reuses the patched sources and CMake output. Pass
`-Cuda` for a different toolkit path. The defaults build for all release GPU
architectures with an AVX2 CPU baseline.

`BANDSCRIBE_FFMPEG` can point to a local `ffmpeg.exe` for decoding MP3 during
development. The packaged runtime finds FFmpeg beside the app under `ffmpeg/`.
Run the CLI from the repository with `go run ./cmd/bandscribe transcribe song.wav`.
Build the standalone score exporter with
`go build -o .\bin\bandscribe-export.exe ./cmd/bandscribe-export`.

## Package

Use PowerShell 7 to build and package the Windows release locally:

```powershell
pwsh -File .\scripts\build_windows.ps1
```

It builds the WebView, bsdsp, bsinfer and audio.cpp on the same machine in
parallel. Add `-InstallGui` after a change to the npm lockfile. The release
audio.cpp runtime is staged in `.cache/audiocpp-release-runtime/`.

To package existing GUI and native binaries, run:

```powershell
powershell -ExecutionPolicy Bypass -File .\scripts\package_app.ps1
```

The script requires 7-Zip and Inno Setup 6.5+ (`winget install JRSoftware.InnoSetup`).
It stages the desktop, CLI, GUI, FFmpeg, native libraries, model structures and
conversion plans under `.cache/pkg/<flavor>/BandScribe/`, then
`scripts/package_archive.ps1` writes, next to it:

- `BandScribe-<version>-windows-x64-<flavor>-setup.exe`, the per-user installer
  (`scripts/installer/BandScribe.iss`: no administrator prompt, Start menu entry,
  privacy page, optional opt-out of data contribution, an uninstaller that asks
  whether to remove `%LOCALAPPDATA%\BandScribe` too);
- `BandScribe-<version>-windows-x64-<flavor>.7z`, the portable folder with `Uninstall.cmd`;
- `SHA256SUMS.txt` (`scripts/release_checksums.ps1`; rerun it after signing) and `size.json`.

The version comes from `internal/pipeline/runtime_windows.go`. Everything the app
writes for a user is under `%LOCALAPPDATA%\BandScribe` (`internal/appdata`).
Pass `-Runtime` when packaging a runtime built into a custom directory,
including `.cache/audiocpp-release-runtime/` for a release rebuild.

The Windows icon artwork is `desktop/icon.svg`. When updating it, export a
256 px `desktop/icon.png` and a multi-size `desktop/BandScribe.ico`. Rebuild
the checked-in Go resource object from the repository root:

```powershell
go run github.com/akavel/rsrc@v0.10.2 -arch amd64 -ico desktop/BandScribe.ico -o desktop/icon_windows_amd64.syso
```

## GitHub Releases

Run **Build Windows CUDA** manually from the repository's default branch. It
builds the GPU installer and 7z, attests their build provenance (`gh attestation
verify <file> --repo OWNER/BandScribe`), writes `SHA256SUMS.txt` and uploads the
three as a workflow artifact. When the pinned CUDA toolkit, audio.cpp build
script and patches are unchanged, Actions reuses the staged audio.cpp runtime.
On a cache miss with inputs matching the v0.2.0 runtime, Actions verifies the
published archive's SHA-256 and extracts the runtime. Other cache misses
download the pinned CUDA archives and rebuild audio.cpp. Select `rebuild_cuda`
to compile audio.cpp from source for any inputs. Model weights download on
first use.

Publish the files from that artifact, so the release carries the attested
build. Use a new tag that matches the app version:

```powershell
$tag = 'v0.5.0'
gh release create $tag BandScribe-*-setup.exe BandScribe-*.7z SHA256SUMS.txt --repo OWNER/BandScribe --target (git rev-parse HEAD) --generate-notes
```

The app checks `releases/latest` of `huanyinyueye/BandScribe` (`internal/update`) and
offers the release page when its tag is above `Version`, so the tag must match
the constant exactly (`v` + `Version`) or every user keeps seeing an update.
Drafts and prereleases are not offered.

A CPU package built locally (`package_app.ps1 -Flavor cpu`) can be added to the
same release; append its lines to `SHA256SUMS.txt` (it has no provenance attestation).

### Code signing (SignPath Foundation)

The workflow signs the installer once the repository has the variable
`SIGNPATH_ORGANIZATION_ID` and the secret `SIGNPATH_API_TOKEN`; until then it
publishes it unsigned. To set it up:

1. Apply at <https://signpath.org/apply> with this repository. The README's
   "Code signing policy" section and `docs/PRIVACY.md` are what SignPath checks;
   once approved, change that section to "Free code signing provided by
   SignPath.io, certificate by SignPath Foundation".
2. In SignPath, link the predefined trusted build system *GitHub.com* to a project
   with the slug `BandScribe`, a signing policy `release-signing` (manual approval)
   and an artifact configuration `installer`:

   ```xml
   <?xml version="1.0" encoding="utf-8"?>
   <artifact-configuration xmlns="http://signpath.io/artifact-configuration/v1">
     <pe-file product-name="BandScribe" product-version="${version}">
       <authenticode-sign/>
     </pe-file>
   </artifact-configuration>
   ```

   The installer's version resource carries `ProductName=BandScribe` and the app
   version (`VersionInfo*` in `BandScribe.iss`). The program files inside are not
   signed yet: SignPath requires the same metadata on every signed binary, and the
   Go executables have no version resource.
3. Add the variable and the secret under the repository's Settings → Secrets and
   variables → Actions, and install the SignPath GitHub App on the repository.

## macOS port

The macOS arm64 package needs:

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
Push-Location gui
npm run build
Pop-Location
```

When changing the packaged runtime, record a complete run from a fresh extraction in
`docs/e2e/<date>-<slug>/result.md`. Set `BANDSCRIBE_MODEL_CACHE` to a new
directory and use a system-only `PATH`. Import a song, transcribe it, open the
score in the desktop viewer, and verify `.gp`, `.gp5`, `.mid`, and `.musicxml`.

## Developer comparisons

The last commit with the Python reference pipeline is `ec62244`. Use a
separate checkout of that revision to reproduce the Python baselines and the
old Python-dependent benchmarks. The migration comparison scripts are at
`91a194b`. The model conversion and Guitar Pro scoring tools under `scripts/`
and `tools/benchmarks/` run on demand.
