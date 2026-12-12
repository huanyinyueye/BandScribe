"""Re-run and score the BandScribe band-logic benchmark on fixed stems."""

from __future__ import annotations

import argparse
import hashlib
import json
import os
import shutil
import subprocess
import sys
from bisect import bisect_left
from collections import defaultdict
from itertools import groupby
from pathlib import Path

ROOT = Path(__file__).resolve().parents[2]
WORK = ROOT / ".cache/eval-e"
ARCHIVE = WORK / "base-source"
SONGS = ("neo", "ringing", "singalive", "songiam")
PROFILES = ("balanced", "lightweight")
BASE_RUNS = WORK / "runs/base"


def read(path):
    return json.loads(path.read_text(encoding="utf-8-sig"))


def write(path, value):
    path.write_text(json.dumps(value, indent=2) + "\n", encoding="utf-8")


def build_replay(mode, source, base_dir, *, raw_lightweight=False, trial=None, reuse_beats=False):
    overlay = WORK / f"overlay-{mode}-replay"
    overlay.mkdir(parents=True, exist_ok=True)
    replacements = {}

    def replace(path, changes):
        original = source / path
        text = original.read_text(encoding="utf-8")
        for old, new in changes:
            if text.count(old) != 1:
                raise ValueError(f"Expected one anchor in {path}: {old}")
            text = text.replace(old, new)
        revised = overlay / original.name
        revised.write_text(text, encoding="utf-8")
        replacements[str(original)] = str(revised)

    # Replay still uses the CLI's analysis, activity, power, TAB and export stages.
    base_runs = json.dumps(base_dir.as_posix())
    if reuse_beats:
        replace("internal/pipeline/run_windows.go", [
            ('''	beatSession, err := run.openBeats()
	if err != nil {
		return err
	}
	defer beatSession.close()''', f'''	profile, song := filepath.Base(filepath.Dir(run.out)), filepath.Base(run.out)
        data, err := os.ReadFile(filepath.Join({base_runs}, profile, song, "analysis.json"))
        if err != nil {{
            return err
        }}
        var cachedBeats struct {{
            Beats []float64
            Downbeats []float64
        }}
        if err := json.Unmarshal(data, &cachedBeats); err != nil {{
            return err
        }}'''),
            ('beats, downbeats, beatErr = beatSession.track(mono, mix.Rate)',
             'beats, downbeats = cachedBeats.Beats, cachedBeats.Downbeats'),
            ('''		if activity["drums"].Present {
			drumBeats, _, drumErr = beatSession.track(stems["drums"].Mono(), stems["drums"].Rate)
		}''', ''),
            ('if activity["drums"].Present {\n\t\tvar warning string', 'if false {\n\t\tvar warning string'),
            ('\tbeatSession.close()\n', ''),
        ])
    replace("internal/pipeline/separate_windows.go", [
        ('\tids := []string{cfg.Primary}',
         '\treturn nil, stemMeta{}, fmt.Errorf("stem cache rejected: %s", path)\n\tids := []string{cfg.Primary}'),
    ])
    raw_loader = """
        for _, family := range input.Pitched {
            data, err := os.ReadFile(filepath.Join(cached, "raw_dettato_"+family+".json"))
            if err != nil {
                return input, err
            }
            var notes []transcription.Note
            if err := json.Unmarshal(data, &notes); err != nil {
                return input, err
            }
            input.Raw["dettato"][family] = notes
        }
        return input, nil
    """
    replace("internal/pipeline/transcribe_windows.go", [
        ('"errors"', '"encoding/json"\n\t"errors"\n\t"os"'),
        ('\tbackends := slices.Clone(cfg.PitchedBackends)', f'''
        profile, song := filepath.Base(filepath.Dir(run.out)), filepath.Base(run.out)
        cached := filepath.Join({base_runs}, profile, song, "notes")
        input.Raw[cfg.PitchedBackends[0]] = map[string][]transcription.Note{{}}
        if profile == "lightweight" && {str(raw_lightweight).lower()} {{
            {raw_loader}
        }}
        input.CachedConsensus = make(map[string][]transcription.Note, len(input.Pitched))
        for _, family := range input.Pitched {{
            data, err := os.ReadFile(filepath.Join(cached, "consensus_"+family+".json"))
            if err != nil {{
                return input, err
            }}
            var notes []transcription.Note
            if err := json.Unmarshal(data, &notes); err != nil {{
                return input, err
            }}
            input.CachedConsensus[family] = notes
        }}
        return input, nil
        backends := slices.Clone(cfg.PitchedBackends)'''),
    ])
    trial_filter = ""
    if trial:
        apply_range = trial.startswith("range")
        apply_octave = "octave" in trial
        trial_filter = f'''
        if family == "guitar" {{
            if {str(apply_range).lower()} {{
                tuning, err := tab.Lookup(cfg.GuitarTuning, family)
                if err != nil {{
                    return err
                }}
                minimum := slices.Min(tuning.Strings) + cfg.Capo[family]
                notes = slices.DeleteFunc(notes, func(note transcription.Note) bool {{
                    return note.Pitch < minimum
                }})
            }}
            if _, cached := input.CachedConsensus[family]; !cached && {str(apply_octave).lower()} {{
                kept, dropped := transcription.DropRootOctaves(notes, 0.035)
                if {str("guarded" in trial).lower()} {{
                    for _, note := range dropped {{
                        if note.Confidence >= cfg.LowConfidence {{
                            kept = append(kept, note)
                        }}
                    }}
                    transcription.Sort(kept)
                }}
                notes = kept
            }}
        }}
        '''
    symbolic_changes = [
        ('type Input struct {', 'type Input struct {\n\tCachedConsensus map[string][]transcription.Note `json:"-"`'),
        ('\t\tresult.Consensus[family] =', f'''
        if cached, ok := input.CachedConsensus[family]; ok {{
            notes = cached
        }}
        {trial_filter}
        result.Consensus[family] ='''),
    ]
    if trial:
        # Each trial starts from item 2, even after item 3 is in the Go tree.
        symbolic_changes.append((
            'if family == "guitar" && len(available) == 1 && available[0] != "muscriptor_medium" &&',
            'if false && family == "guitar" && len(available) == 1 && available[0] != "muscriptor_medium" &&',
        ))
    if trial and trial.endswith("drop-low"):
        symbolic_changes.append(('\t\tresult.Notes[family] = notes', '''
        if family == "guitar" && len(available) == 1 && available[0] == "dettato" {
            notes = slices.DeleteFunc(notes, func(note transcription.Note) bool {
                return note.Confidence < cfg.LowConfidence
            })
        }
        result.Notes[family] = notes'''))
    replace("internal/symbolic/symbolic.go", symbolic_changes)
    spec = WORK / f"overlay-{mode}-replay.json"
    write(spec, {"Replace": replacements})
    env = os.environ | {"GOCACHE": str(ROOT / ".cache/go-build")}
    with (WORK / f"build-{mode}-replay.log").open("wb") as log:
        subprocess.run(
            ["go", "build", "-overlay", str(spec), "-o",
             str(WORK / f"bandscribe-cli-{mode}-replay.exe"), "./cmd/bandscribe"],
            cwd=source, env=env, stdout=log, stderr=subprocess.STDOUT, check=True,
        )


def raw_counts(path):
    return {f.name: len(read(f) or []) for f in sorted((path / "notes").glob("raw_*.json"))}


def stage_stems(source, output):
    target = output / "stems"
    target.mkdir(parents=True, exist_ok=True)
    for f in (source / "stems").glob("*"):
        dst = target / f.name
        if dst.exists():
            continue
        if f.suffix.lower() == ".wav":
            os.link(f, dst)
        elif f.name == "stems.json":
            shutil.copyfile(f, dst)


def cli(args):
    profile, song = args.profile, args.song
    base = args.base_dir / profile / song
    manifest = read(base / "manifest.json")
    key = read(base / "stems/stems.json")["key"]
    base_command = read(base.with_suffix(".command.json"))
    command = base_command["command"]
    alternate = command[command.index("--root") + 1] != "."
    workspace = ARCHIVE if args.mode == "base" else ROOT
    root = WORK / "runtime-lightweight-roformer" if alternate else workspace
    song_path = manifest["audio"]["path"]
    if digest(Path(song_path)).hex() != key["audio_sha256"]:
        raise ValueError(f"Stem cache and source audio do not match: {base}")
    tag = args.tag or args.mode
    out = WORK / ("replay" if args.replay else "runs") / tag / profile / song
    if out == base:
        raise ValueError("Choose a new --tag to preserve the base runs")
    stage_stems(base, out)
    if read(out / "stems/stems.json")["key"] != key:
        raise ValueError(f"Output directory contains a different stem cache: {out}")
    env = os.environ | {
        "BANDSCRIBE_AUDIOCPP": str(ROOT / ".cache/audiocpp-runtime"),
        "BANDSCRIBE_MODEL_CACHE": str(ROOT / ".cache/eval-gaps/e2e-models"),
        "BANDSCRIBE_FFMPEG": shutil.which("ffmpeg") or "",
    }
    if alternate:
        env["BANDSCRIBE_BSDSP"] = str(workspace / "bin/bsdsp.dll")
        env["BANDSCRIBE_BSINFER"] = str(workspace / "bin/bsinfer.dll")
    executable = WORK / f"bandscribe-cli-{args.mode}{'-replay' if args.replay else ''}.exe"
    command = [str(executable), "transcribe", song_path, "--out", str(out),
               "--profile", profile, "--instruments", "guitar,bass",
               "--guitar-tuning", "guitar_drop_d", "--guitar-parts", "combined",
               "--root", "." if not alternate else str(root), "--json"]
    write(out.with_suffix(".command.json"), {
        "cwd": str(workspace), "command": command, "stem_cache": str(base),
        "replay": str(base) if args.replay else None,
    })
    with out.with_suffix(".stdout.json").open("wb") as stdout, out.with_suffix(".stderr.log").open("wb") as stderr:
        subprocess.run(command, cwd=workspace, env=env, stdout=stdout, stderr=stderr, check=True)
    manifest = read(out / "manifest.json")
    if not manifest["separation"].get("cached"):
        raise ValueError(f"Stem cache was not used: {out}")
    if manifest["unavailable"]:
        raise ValueError(f"Backend failure in {out}: {manifest['unavailable']}")
    if args.replay:
        for path in (base / "notes").glob("raw_*.json"):
            shutil.copyfile(path, out / "notes" / path.name)
    if raw_counts(base) != raw_counts(out):
        raise ValueError(f"Raw counts differ: {out}")


def score(args):
    sys.path.insert(0, str(Path(__file__).resolve().parent))
    from score_family import load_est_notes, load_ref_family, match_and_score, pool_summaries

    alignment = read(ROOT / "tools/benchmarks/reference_alignment.json")["songs"]
    output = {}
    for profile in PROFILES:
        per_song, guitar, clean = {}, [], []
        for song in SONGS:
            path = Path(args.directory) / profile / song
            if not (path / "score.json").exists():
                continue
            key = read(path / "stems/stems.json")["key"]
            info = alignment[song]
            ref_path = ROOT / info["reference"]
            offset = info["audio_offset_seconds"]
            attribution = read(path / "notes/attribution.json")
            leakage = defaultdict(int)
            for note in attribution["removed"]:
                if note["reason"].startswith("leakage:"):
                    leakage[note["instrument"]] += 1
            row = {"raw_counts": raw_counts(path), "separator": key["primary"], "leakage": leakage}
            if args.compare:
                peer = Path(args.compare) / profile / song
                stems = {f.name: f for f in (path / "stems").glob("*.wav")}
                peer_stems = {f.name: f for f in (peer / "stems").glob("*.wav")}
                row["raw_equal"] = row["raw_counts"] == raw_counts(peer)
                row["raw_bytes_equal"] = row["raw_equal"] and all(
                    digest(path / "notes" / name) == digest(peer / "notes" / name)
                    for name in row["raw_counts"]
                )
                row["same_stems"] = bool(stems) and stems.keys() == peer_stems.keys() and all(
                    os.path.samefile(f, peer_stems[name]) or digest(f) == digest(peer_stems[name])
                    for name, f in stems.items()
                )
                if not row["raw_counts"] or not row["raw_equal"] or not row["same_stems"]:
                    raise ValueError(f"Mismatched inputs: {path} and {peer}")

            def measure(family, start, end):
                ref = load_ref_family(ref_path, family, offset, start, end, dedup=not args.all_reference_notes)
                est, confidence = load_est_notes(path, family, "score", start, end)
                summary, correct = match_and_score(ref, est, confidence, include_drop_curve=False)
                data = (ref, est, confidence, correct)
                if not args.quick:
                    summary.update(exact_drop([data]))
                return summary, data

            row["guitar"], data = measure("guitar", None, None)
            guitar.append(data)
            tracks = read(path / "score.json")["tracks"]
            guitar_notes = [note for track in tracks if track["family"] == "guitar"
                            for note in track["notes"]]
            unplaced = [i for i, note in enumerate(guitar_notes)
                        if "tab-unplaced" in note.get("flags", ())]
            if unplaced:
                row["tab_unplaced"] = {"count": len(unplaced), "correct": int(data[3][unplaced].sum())}
            if info["in_clean_set"]:
                cap = info["max_time"]
                if cap is not None:
                    row["guitar_clean"], data = measure("guitar", 0.0, cap)
                clean.append(data)
            if song == "neo":
                row["guitar_30_90"], _ = measure("guitar", 30.0, 90.0)
            if song == "ringing":
                row["bass"], _ = measure("bass", None, None)
            per_song[song] = row
        output[profile] = {"songs": per_song}
        for key, items in (("pooled", guitar), ("clean_pooled", clean)):
            if items:
                summary = pool_summaries(items, include_drop_curve=False)
                if not args.quick:
                    summary.update(exact_drop(items))
                output[profile][key] = summary
    write(Path(args.output), output)


def exact_drop(items):
    """Re-match at every distinct confidence using one augmenting path per new note."""
    import numpy as np
    from mir_eval.transcription import N_DECIMALS

    events = []
    states = []
    total_ref = 0
    for song, (ref, est, conf, _) in enumerate(items):
        total_ref += len(ref)
        ref_by_pitch = {pitch: np.flatnonzero(ref[:, 2] == pitch) for pitch in set(ref[:, 2])}
        neighbors = {}
        for note, (onset, _, pitch) in enumerate(est):
            indexes = ref_by_pitch.get(pitch)
            if indexes is not None:
                nearby = np.around(np.abs(ref[indexes, 0] - onset), N_DECIMALS) <= 0.05
                neighbors[note] = indexes[nearby].tolist()
            events.append((float(conf[note]), song, note))
        states.append((neighbors, {}))

    def augment(note, neighbors, matched):
        # Walk alternating edges until a free reference note is found.
        incoming = {}
        queue = [note]
        previous = {note: None}
        for candidate in queue:
            for ref_note in neighbors.get(candidate, ()):
                if ref_note in incoming:
                    continue
                incoming[ref_note] = candidate
                owner = matched.get(ref_note)
                if owner is None:
                    while ref_note is not None:
                        candidate = incoming[ref_note]
                        matched[ref_note] = candidate
                        ref_note = previous[candidate]
                    return 1
                if owner not in previous:
                    previous[owner] = ref_note
                    queue.append(owner)
        return 0

    def point(threshold, kept, tp):
        return {"threshold": threshold, "kept": kept, "tp": tp,
                "p": tp / kept if kept else 0.0,
                "r": tp / total_ref if total_ref else 0.0,
                "f": 2 * tp / (total_ref + kept) if total_ref + kept else 0.0}

    curve = []
    kept = matched = 0
    for confidence, events_at_threshold in groupby(sorted(events, reverse=True), key=lambda row: row[0]):
        for _, song, note in events_at_threshold:
            matched += augment(note, *states[song])
            kept += 1
        curve.append(point(confidence, kept, matched))
    baseline = point(0.0, kept, matched)
    if matched != sum(int(correct.sum()) for _, _, _, correct in items):
        raise ValueError("Exact threshold sweep disagrees with mir_eval at baseline")
    curve.reverse()
    if not curve or curve[0]["threshold"] != 0.0:
        curve.insert(0, baseline)
    best = max(curve, key=lambda entry: entry["f"])
    keys = [entry["threshold"] for entry in curve]
    coarse = []
    for threshold in (0.0, 0.25, 0.3, 0.35, 0.4, 0.45, 0.5, 0.55, 0.6, 0.7, 0.75, 0.8, 0.9, 0.95):
        index = bisect_left(keys, threshold)
        entry = curve[index] if index < len(curve) else point(threshold, 0, 0)
        coarse.append(entry | {"threshold": threshold})
    return {"drop_curve": coarse, "exact_drop_curve": curve,
            "best_drop": best | {"delta_f": best["f"] - baseline["f"]}}


def digest(path):
    with path.open("rb") as stream:
        return hashlib.file_digest(stream, "sha256").digest()


def fill_lightweight_stems():
    """Generate only the two missing HTDemucs caches with the unmodified base CLI."""
    env = os.environ | {
        "BANDSCRIBE_AUDIOCPP": str(ROOT / ".cache/audiocpp-runtime"),
        "BANDSCRIBE_MODEL_CACHE": str(ROOT / ".cache/eval-gaps/e2e-models"),
        "BANDSCRIBE_FFMPEG": shutil.which("ffmpeg") or "",
    }
    matrix = WORK / "runs/base-ht"
    for profile, songs in (("balanced", SONGS), ("lightweight", ("neo", "ringing"))):
        for song in songs:
            original = BASE_RUNS / profile / song
            target = matrix / profile / song
            shutil.copytree(original, target, dirs_exist_ok=True,
                            copy_function=lambda src, dst: dst if Path(dst).exists() else os.link(src, dst))
            shutil.copyfile(original.with_suffix(".command.json"), target.with_suffix(".command.json"))
    for song in ("singalive", "songiam"):
        out = matrix / "lightweight" / song
        manifest = out / "manifest.json"
        if (out / "score.json").exists():
            if read(manifest)["status"] != "done":
                raise ValueError(f"Incomplete base run: {out}")
            continue
        out.mkdir(parents=True, exist_ok=True)
        path = read(BASE_RUNS / "lightweight" / song / "manifest.json")["audio"]["path"]
        command = [str(WORK / "bandscribe-cli-base.exe"), "transcribe", path,
                   "--out", str(out), "--profile", "lightweight", "--instruments", "guitar,bass",
                   "--guitar-tuning", "guitar_drop_d", "--guitar-parts", "combined", "--root", ".", "--json"]
        write(out.with_suffix(".command.json"), {"cwd": str(ARCHIVE), "command": command})
        with out.with_suffix(".stdout.json").open("wb") as stdout, out.with_suffix(".stderr.log").open("wb") as stderr:
            subprocess.run(command, cwd=ARCHIVE, env=env, stdout=stdout, stderr=stderr, check=True)
        result = read(manifest)
        if result["unavailable"] or result["status"] != "done":
            raise ValueError(f"Incomplete base run: {out}")


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    commands = parser.add_subparsers(dest="command", required=True)
    compile_parser = commands.add_parser("build-replay")
    compile_parser.add_argument("mode")
    compile_parser.add_argument("--base-dir", type=lambda path: Path(path).resolve(), default=BASE_RUNS)
    compile_parser.add_argument("--raw-lightweight", action="store_true")
    compile_parser.add_argument("--reuse-beats", action="store_true")
    compile_parser.add_argument("--trial", choices=("octave", "range", "range-octave", "drop-low",
                                                    "range-octave-drop-low", "octave-guarded",
                                                    "range-octave-guarded", "no-item3"))
    run = commands.add_parser("run")
    run.add_argument("mode")
    run.add_argument("--base-dir", type=lambda path: Path(path).resolve(), default=BASE_RUNS)
    run.add_argument("profile", choices=PROFILES)
    run.add_argument("song", choices=SONGS)
    run.add_argument("--replay", action="store_true")
    run.add_argument("--tag")
    evaluate = commands.add_parser("score")
    evaluate.add_argument("directory")
    evaluate.add_argument("output")
    evaluate.add_argument("--compare")
    evaluate.add_argument("--quick", action="store_true")
    evaluate.add_argument("--all-reference-notes", action="store_true")
    commands.add_parser("fill-lightweight-stems")
    args = parser.parse_args()
    if args.command == "build-replay":
        build_replay(args.mode, ARCHIVE if args.mode == "base" else ROOT, args.base_dir,
                     raw_lightweight=args.raw_lightweight or bool(args.trial), trial=args.trial,
                     reuse_beats=args.reuse_beats)
    elif args.command == "run":
        cli(args)
    elif args.command == "fill-lightweight-stems":
        fill_lightweight_stems()
    else:
        score(args)


if __name__ == "__main__":
    main()
