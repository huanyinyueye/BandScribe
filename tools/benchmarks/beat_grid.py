"""How well a run's notated rhythm matches a Guitar Pro reference (docs/e2e/2026-12-04-beat-snap).

    node tools/benchmarks/gp_reference.mjs ref.gp ref.json
    python tools/benchmarks/beat_grid.py ref.json <run dir> --offset 0.172125 [--window 30 90] [--family guitar]

Notes are matched by their audio onset (50 ms, same pitch), as in guitar_split.py. For the matched pairs it
reports where the score wrote them:
  note_f1       F1 of the raw onsets (the transcription itself; quantisation does not change it)
  on_grid_30ms  share of matched notes whose notated position is within 30 ms of the reference time
  grid_err_ms   median |time of the notated position - reference time|
  exact_rhythm  share of matched notes written at exactly the reference beat position (after one global
                beat offset), i.e. the right sixteenth / triplet
  bar_position  share written on the right beat-in-bar (downbeats / pickups in the right place)
"""

from __future__ import annotations

import argparse
import json
from collections import Counter
from fractions import Fraction
from pathlib import Path

import mir_eval
import numpy as np

from score_vs_gp import tick_to_seconds

TOL = 0.05


def match(r_on, r_p, e_on, e_p):
    if not len(r_on) or not len(e_on):
        return []
    return mir_eval.transcription.match_notes(
        np.c_[r_on, r_on + 0.1], mir_eval.util.midi_to_hz(r_p),
        np.c_[e_on, e_on + 0.1], mir_eval.util.midi_to_hz(e_p), onset_tolerance=TOL, offset_ratio=None)


def f1(n, n_ref, n_est):
    p, r = n / max(n_est, 1), n / max(n_ref, 1)
    return round(2 * p * r / max(p + r, 1e-9), 3)


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("reference")
    ap.add_argument("run")
    ap.add_argument("--offset", type=float, default=0.0)
    ap.add_argument("--window", type=float, nargs=2, default=None)
    ap.add_argument("--family", default="guitar")
    args = ap.parse_args()
    ref = json.loads(Path(args.reference).read_text(encoding="utf-8"))
    ref["audio_offset_seconds"] = args.offset
    conv = tick_to_seconds(ref)
    programs = {"guitar": range(24, 32), "bass": range(32, 40)}[args.family]
    rows = sorted({(round(conv(n["tick"]), 4), n["key"], n["tick"]) for t in ref["tracks"]
                   if not t["isPercussion"] and t["program"] in programs for n in t["notes"]})
    r_on = np.array([r[0] for r in rows]); r_p = np.array([r[1] for r in rows])
    r_beat = np.array([r[2] / ref["ppq"] for r in rows])
    num = ref["timeSignatures"][0]["num"]

    sheet = json.loads((Path(args.run) / "score.json").read_text(encoding="utf-8"))
    bars = sheet["bars"]
    beat_index, grid_time, e_on, e_p = [], [], [], []
    for track in sheet["tracks"]:
        if track["family"] != args.family:
            continue
        for n in track["notes"]:
            bar = bars[n["bar"]]
            beats = float(Fraction(n["pos_q"])) * bar["denominator"] / 4
            times = bar["beat_times"]
            whole = min(int(beats), len(times) - 2)
            grid_time.append(times[whole] + (beats - whole) * (times[whole + 1] - times[whole]))
            beat_index.append((bar["start_beat"] + beats, beats, bar["numerator"]))
            e_on.append(n["onset"]); e_p.append(n["pitch"])
    e_on, e_p, grid_time = np.array(e_on), np.array(e_p), np.array(grid_time)
    if args.window:
        a, b = args.window
        keep = (r_on >= a) & (r_on < b); r_on, r_p, r_beat = r_on[keep], r_p[keep], r_beat[keep]
        keep = (e_on >= a) & (e_on < b)
        e_on, e_p, grid_time = e_on[keep], e_p[keep], grid_time[keep]
        beat_index = [x for x, k in zip(beat_index, keep) if k]
    pairs = match(r_on, r_p, e_on, e_p)
    offsets = Counter(round(r_beat[r] - beat_index[e][0]) for r, e in pairs)
    shift = offsets.most_common(1)[0][0] if offsets else 0
    exact = sum(abs(r_beat[r] - beat_index[e][0] - shift) < 1e-6 for r, e in pairs)
    in_bar = sum(abs(r_beat[r] % num - beat_index[e][1]) < 1e-6 for r, e in pairs)
    err = [abs(grid_time[e] - r_on[r]) * 1000 for r, e in pairs]
    raw_err = [abs(e_on[e] - r_on[r]) * 1000 for r, e in pairs]
    print(json.dumps({
        "window": args.window, "n_ref": len(r_on), "n_est": len(e_on), "matched": len(pairs),
        "note_f1": f1(len(pairs), len(r_on), len(e_on)),
        "on_grid_30ms": round(sum(x <= 30 for x in err) / max(len(err), 1), 3),
        "grid_err_ms": round(float(np.median(err)), 1) if err else None,
        "raw_err_ms": round(float(np.median(raw_err)), 1) if raw_err else None,
        "exact_rhythm": round(exact / max(len(pairs), 1), 3),
        "bar_position": round(in_bar / max(len(pairs), 1), 3),
        "beat_shift": shift,
    }))


if __name__ == "__main__":
    main()
