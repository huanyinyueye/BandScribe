"""Beat and downbeat F-measure of a project's review grid against a Guitar Pro reference
(docs/e2e/2026-12-04-timeline-edit).

    node tools/benchmarks/gp_reference.mjs ref.gp ref.json
    python tools/benchmarks/grid_fmeasure.py ref.json <project dir> [--window 30 60] [--no-anchors]

The grid is the one the review page draws: bar starts and beat times from run/score.json, moved by
the saved alignment (offset and anchors, alignments/<hash>.json), mapped exactly as ScoreView's
buildBase / buildMap do. Reference beats and downbeats come from the GP tempo map and time
signatures (first sync point = audio offset). mir_eval F-measure, 70 ms window.
"""

from __future__ import annotations

import argparse
import json
from pathlib import Path

import mir_eval
import numpy as np

TPB = 960


def reference_grid(ref: dict, end: float):
    ppq = ref["ppq"]
    tempos = sorted(ref["tempos"], key=lambda t: t["tick"])
    offset = ref["syncPoints"][0]["millisecondOffset"] / 1000 if ref["syncPoints"] else 0.0
    starts, secs, acc = [], [], 0.0
    for i, t in enumerate(tempos):
        if i:
            acc += (t["tick"] - tempos[i - 1]["tick"]) / ppq * 60 / tempos[i - 1]["bpm"]
        starts.append(t["tick"]); secs.append(acc)

    def conv(tick):
        i = max(0, np.searchsorted(starts, tick, side="right") - 1)
        return offset + secs[i] + (tick - starts[i]) / ppq * 60 / tempos[i]["bpm"]

    sigs = sorted(ref["timeSignatures"], key=lambda s: s["tick"])
    beats, downs, tick = [], [], 0
    k = 0
    while conv(tick) < end:
        while k + 1 < len(sigs) and sigs[k + 1]["tick"] <= tick:
            k += 1
        num, den = sigs[k]["num"], sigs[k]["den"]
        unit = ppq * 4 // den
        downs.append(conv(tick))
        beats += [conv(tick + j * unit) for j in range(num)]
        tick += num * unit
    return np.array(beats), np.array(downs)


def project_grid(project: Path, anchors_on: bool):
    sheet = json.loads((project / "run" / "score.json").read_text(encoding="utf-8"))
    bars = sheet["bars"]
    # buildBase: one knot per bar start plus the inner beats the tracker found.
    ticks, secs, bar_ticks, beat_ticks = [], [], [], []
    tick, prev = 0, -1e9

    def push(t, s):
        nonlocal prev
        prev = max(s, prev + 1e-3)
        ticks.append(t); secs.append(prev)

    for b in bars:
        unit = TPB * 4 // b["denominator"]
        bar_ticks.append(tick)
        beat_ticks += [tick + j * unit for j in range(b["numerator"])]
        push(tick, b["start_time"])
        times = b.get("beat_times") or []
        if len(times) == b["numerator"] + 1:
            for j in range(1, b["numerator"]):
                if prev < times[j] < b["end_time"]:
                    push(tick + j * unit, times[j])
        tick += b["numerator"] * unit
    push(tick, bars[-1]["end_time"])
    ticks, secs = np.array(ticks, float), np.array(secs)
    offset, anchors = 0.0, []
    if anchors_on:
        files = sorted((project / "alignments").glob("*.json")) if (project / "alignments").is_dir() else []
        if files:
            saved = json.loads(files[-1].read_text(encoding="utf-8"))
            offset, anchors = saved.get("offset", 0.0), saved.get("anchors", [])
    by = secs + offset
    base = lambda t: np.interp(t, ticks, by)
    pts = sorted((round(a["beat"] * TPB), a["seconds"]) for a in anchors)

    def f(t):
        if not pts:
            return base(t)
        at = [p[0] for p in pts]
        k = np.searchsorted(at, t, side="right") - 1
        if k < 0:
            return base(t) + pts[0][1] - base(pts[0][0])
        if k == len(pts) - 1:
            return base(t) + pts[k][1] - base(pts[k][0])
        (ta, sa), (tb, sb) = pts[k], pts[k + 1]
        return sa + (base(t) - base(ta)) * (sb - sa) / (base(tb) - base(ta))

    return np.array([f(t) for t in beat_ticks]), np.array([f(t) for t in bar_ticks])


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("reference")
    ap.add_argument("project")
    ap.add_argument("--window", type=float, nargs=2)
    ap.add_argument("--no-anchors", action="store_true")
    ap.add_argument("--bars", action="store_true", help="print each bar's downbeat error")
    args = ap.parse_args()
    ref = json.loads(Path(args.reference).read_text(encoding="utf-8"))
    beats, downs = project_grid(Path(args.project), not args.no_anchors)
    r_beats, r_downs = reference_grid(ref, beats[-1] + 2)
    a, b = args.window or (0, 1e9)
    cut = lambda x: x[(x >= a) & (x < b)]
    out = {
        "window": args.window, "anchors": not args.no_anchors,
        "beat_f": round(mir_eval.beat.f_measure(cut(r_beats), cut(beats)), 3),
        "downbeat_f": round(mir_eval.beat.f_measure(cut(r_downs), cut(downs)), 3),
        "n_ref_beats": int(len(cut(r_beats))), "n_beats": int(len(cut(beats))),
    }
    print(json.dumps(out))
    if args.bars:
        for i, d in enumerate(downs):
            if a <= d < b:
                j = int(np.argmin(abs(r_downs - d)))
                print(f"bar {i + 1:4d} {d:8.3f}s  nearest ref downbeat {r_downs[j]:8.3f}s  err {1000 * (d - r_downs[j]):+7.1f} ms")


if __name__ == "__main__":
    main()
