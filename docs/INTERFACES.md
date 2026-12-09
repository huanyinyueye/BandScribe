# BandScribe interfaces

## Pipeline and exports

From an extracted package:

```powershell
.\bandscribe-cli.exe transcribe song.flac --out out/song --profile balanced
.\bandscribe-cli.exe transcribe --help
```

In Go, open the runtime with `pipeline.Open(ctx, root)`, obtain settings with
`Runtime.Config(profile)`, then call `Runtime.Run(ctx, input, output, config,
progress)`. The callback receives a stage name, a fraction from 0 to 1, and a
message. Cancel the context to stop a job. Call `Runtime.Close()` after the
jobs finish.

Settings and available model IDs come from `bandscribe/models/defaults.yaml`
and `bandscribe/models/registry.yaml`. Models run through audio.cpp or
ONNX Runtime. The model cache defaults to `%LOCALAPPDATA%\BandScribe\models`.
`BANDSCRIBE_MODEL_CACHE` overrides it.

The output directory contains:

```text
manifest.json
analysis.json
stems/<stem>.wav
stems/stems.json
notes/raw_<model>_<family>.json
notes/mix_<model>.json
notes/consensus_<family>.json
notes/final_<family>.json
notes/attribution.json
score.json
qa.json
exports/<title>.gp  .gp5  .mid  .musicxml
```

- `manifest.json` records audio metadata, configuration, model sources and
  hashes, timings, warnings, export verification, and the terminal status.
- `analysis.json` records beats, downbeats, tempo, meter, bars, key, and sections.
- Note JSON uses seconds for `onset` and `offset`. It also records pitch,
  velocity, confidence, sources, instrument, string, fret, and flags.
- `score.json` stores positions and durations as quarter-note fractions such
  as `"3/2"`. Load it with `score.Load`. Each package in `internal/export`
  writes one of the four formats. `cmd/bandscribe-export` exposes the
  exporters for an existing `score.json`.
- `internal/qa` computes the QA report before export. Attribution records
  the reasons notes were filtered or promoted. `other` only contributes
  notes that the mix and stem activity support for an instrument.
- Cached stems are keyed by audio and separation settings. Use `--no-cache`
  to recompute them.

## Go desktop server

`BandScribe.exe` serves `gui/dist` and the API on an ephemeral loopback port
inside the MyGo/WebView2 process. Closing the window stops the server and
cancels queued and running jobs. `POST /api/shutdown` returns HTTP 403.

Projects default to `%LOCALAPPDATA%\BandScribe\projects`. Everything the
app writes for a user lives in `%LOCALAPPDATA%\BandScribe` (`internal/appdata`); data
older releases left in `%APPDATA%` and `~/.cache/bandscribe` moves there on start. `BANDSCRIBE_PROJECTS`
overrides that directory. Endpoint shapes are defined in `gui/src/shared/api.ts`.

`POST /api/projects/{project}/run` queues a job on a single worker and saves the
resolved settings when the job starts. A `null` setting keeps the profile
default. `GET /api/jobs/{job}?version=<version>&wait=<seconds>` waits up to 25
seconds for a version change. `GET /api/ws/jobs/{job}` sends the same job
object on connect and on updates, then closes after sending a terminal status.
`POST /api/jobs/{job}/cancel` cancels a queued or running job. Job IDs and queue
state live in memory. Projects, exports and review edits persist on disk.
`vram_gb` is zero when a job has no VRAM measurement. `GET /api/doctor`
reports runtime status, available audio.cpp devices and free disk space.

Alignment and guitar corrections live separately from the generated score.
Writes carry a score hash and a revision. A stale write returns HTTP 409.
Corrected `.gp` files live under `corrections/<score hash>/`. Imported
reference scores are read-only and stay separate from the correction store.

## Score limits

- Guitar is one combined track.
- Score layout uses one voice per track and shortens overlapping sustain.
- MusicXML uses a single staff with string and fret as technical marks.
- `.gp5` skips tracks with more than seven strings and gives staff tracks a
  synthetic tuning.
- The key and sections are heuristic. Sections are named “Section N”.
