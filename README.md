# BandScribe

Local, quality-first transcription of band music (J-Rock, Metal, Prog): MP3 / WAV / FLAC in,
full score and per-instrument parts out (Guitar Pro 8 `.gp`, `.gp5`, MIDI, MusicXML).

- Spec: `BANDSCRIBE_SPEC.md`
- Progress and end-to-end results: `docs/plans/2026-11-29-codex-goal.md`
- Measurements: `BENCHMARKS.md`
- Programmatic interfaces and the output directory layout: `docs/INTERFACES.md`
- Windows development and native build instructions: `docs/BUILDING.md`

**Personal, non-commercial use only.** The default pipeline uses weights under CC BY-NC 4.0
(MuScriptor) and CC BY-NC-SA 4.0 (ADTOF); output must not be used commercially. Per-model
licences are listed on the About page and in `bandscribe/models/registry.yaml`.

## Install on Windows 11 x64

Extract `BandScribe.7z` into a directory and run `BandScribe.exe`. The package
includes the native runtimes and FFmpeg. The desktop window uses Microsoft
Edge WebView2. Models download and prepare on first use.

MuScriptor weights are gated on Hugging Face. Accept the licence on
`huggingface.co/MuScriptor/muscriptor-medium` and provide a read token via
`HF_TOKEN` or the Hugging Face token file (`%USERPROFILE%\.cache\huggingface\token`
by default). Without access the pipeline reports a warning and uses Basic Pitch
and ADTOF.

## Use

Open `BandScribe.exe`, import a song, and run transcription. Open the result
in the desktop score viewer or download the score from the project.

From the extracted package in PowerShell:

    .\bandscribe-cli.exe transcribe song.flac --out out/song
    .\bandscribe-cli.exe transcribe song.mp3 --profile balanced --guitar-tuning guitar_drop_d
    .\bandscribe-cli.exe transcribe --help

The result is in `out/song/exports/` (`.gp` is the main file; open it in Guitar Pro 8).
Notes the pipeline is unsure about carry a `?` above the beat. `manifest.json` lists every
model with its version and sha256, peak VRAM, timings and warnings.

The installed app and CLI run without Python. See `docs/BUILDING.md` for
development and verification commands.
