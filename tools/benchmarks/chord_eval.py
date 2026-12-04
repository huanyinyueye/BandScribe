"""Score BandScribe chord symbols against chords read off a reference Guitar Pro score.

No reference score we own carries chord symbols, so the reference labels come from the
reference *notes*: every beat (quarter note of the GP tempo map) takes the pitch classes of the
notes sounding in it, weighted by overlap, and gets the mir_eval chord whose pitch-class set
matches exactly (root = the lowest note when it fits; pitch classes under a quarter of the strongest
one's weight count as passing notes). Beats whose set fits no chord are 'X'
(ignored by mir_eval), beats without notes are 'N'.

    node tools/benchmarks/gp_reference.mjs ref.gp ref.json         (or out/reference/neo.json)
    go run ./tools/chordeval -track guitar out/neo-split/score.json > est.json
    .venv/Scripts/python tools/benchmarks/chord_eval.py ref.json est.json [--tracks GT1,GT2]

Prints mir_eval root / majmin / sevenths / tetrads (weighted by duration) as JSON.
"""

from __future__ import annotations

import argparse
import json
import sys
from pathlib import Path

import mir_eval
import numpy as np

sys.path.insert(0, str(Path(__file__).parent))
from score_vs_gp import tick_to_seconds  # noqa: E402

# mir_eval quality -> intervals above the root. Order breaks ties (simpler first).
QUALITIES = [
    ("maj", (0, 4, 7)), ("min", (0, 3, 7)), ("5", (0, 7)), ("dim", (0, 3, 6)), ("aug", (0, 4, 8)),
    ("sus4", (0, 5, 7)), ("sus2", (0, 2, 7)), ("7", (0, 4, 7, 10)), ("maj7", (0, 4, 7, 11)),
    ("min7", (0, 3, 7, 10)), ("minmaj7", (0, 3, 7, 11)), ("hdim7", (0, 3, 6, 10)),
    ("dim7", (0, 3, 6, 9)), ("maj6", (0, 4, 7, 9)), ("min6", (0, 3, 7, 9)),
    ("9", (0, 2, 4, 7, 10)), ("maj9", (0, 2, 4, 7, 11)), ("min9", (0, 2, 3, 7, 10)),
    ("maj(9)", (0, 2, 4, 7)), ("min(9)", (0, 2, 3, 7)), ("sus4(b7)", (0, 5, 7, 10)),
    ("11", (0, 2, 4, 5, 7, 10)), ("min11", (0, 2, 3, 5, 7, 10)), ("13", (0, 2, 4, 7, 9, 10)),
]
# A pitch class sounding less than this share of the strongest one in the beat is a passing note.
PASSING = 0.25
NAMES = ["C", "C#", "D", "D#", "E", "F", "F#", "G", "G#", "A", "A#", "B"]
# BandScribe suffix -> mir_eval quality
SUFFIX = {"": "maj", "m": "min", "5": "5", "dim": "dim", "aug": "aug", "sus4": "sus4", "sus2": "sus2",
          "7": "7", "maj7": "maj7", "m7": "min7", "m(maj7)": "minmaj7", "m7b5": "hdim7", "dim7": "dim7",
          "6": "maj6", "m6": "min6", "9": "9", "maj9": "maj9", "m9": "min9", "add9": "maj(9)",
          "madd9": "min(9)", "7sus4": "sus4(b7)", "11": "11", "m11": "min11", "13": "13"}


def label_for(weights: np.ndarray, bass: int | None) -> str:
    total = weights.sum()
    if total <= 0:
        return "N"
    present = {pc for pc in range(12) if weights[pc] >= PASSING * weights.max()}
    best = None
    for root in sorted(range(12), key=lambda r: (r != bass, -weights[r])):
        for quality, intervals in QUALITIES:
            if {(root + i) % 12 for i in intervals} == present:
                best = (root, quality)
                break
        if best:
            break
    if not best:
        return "X"
    root, quality = best
    return f"{NAMES[root]}:{quality}"  # metrics here ignore inversions


def reference_labels(ref: dict, tracks: list[str] | None):
    conv = tick_to_seconds(ref)
    ppq = ref["ppq"]
    notes = [n for t in ref["tracks"] if not t["isPercussion"] and (not tracks or t["name"] in tracks)
             for n in t["notes"]]
    end = max(n["tick"] + n["length"] for n in notes)
    starts = np.arange(0, end, ppq)
    weights = np.zeros((len(starts), 12))
    lowest = np.full(len(starts), 999)
    for n in notes:
        first, last = n["tick"] // ppq, (n["tick"] + n["length"] - 1) // ppq
        for b in range(first, last + 1):
            overlap = min(n["tick"] + n["length"], (b + 1) * ppq) - max(n["tick"], b * ppq)
            if overlap > 0:
                weights[b, n["key"] % 12] += overlap
                lowest[b] = min(lowest[b], n["key"])
    labels = [label_for(w, None if lo == 999 else lo % 12) for w, lo in zip(weights, lowest)]
    times = np.array([conv(t) for t in list(starts) + [end]])
    intervals = np.stack([times[:-1], times[1:]], axis=1)
    keep = intervals[:, 1] > 0  # beats before the audio starts
    intervals = np.maximum(intervals[keep], 0)
    return intervals, [label for label, k in zip(labels, keep) if k]


def estimate_labels(est: dict):
    rows = est["chords"]
    intervals, labels = [], []
    for i, row in enumerate(rows):
        start = row["time"]
        stop = rows[i + 1]["time"] if i + 1 < len(rows) else est["end"]
        if stop <= start:
            continue
        intervals.append((start, stop))
        labels.append(to_mir(row["label"]))
    if not intervals or intervals[0][0] > 0:
        intervals.insert(0, (0.0, intervals[0][0] if intervals else est["end"]))
        labels.insert(0, "N")
    return np.array(intervals), labels


def to_mir(name: str) -> str:
    name = name.replace("♭", "b").replace("♯", "#")
    root_len = 2 if len(name) > 1 and name[1] in "#b" else 1
    root, rest = name[:root_len], name[root_len:]
    bass = None
    if "/" in rest:
        rest, bass = rest.rsplit("/", 1)
    quality = SUFFIX.get(rest)
    if quality is None:
        return "X"
    label = f"{root}:{quality}"
    if bass:
        pc = lambda n: (dict(C=0, D=2, E=4, F=5, G=7, A=9, B=11)[n[0]] + (n[1:] == "#") - (n[1:] == "b")) % 12  # noqa: E731
        degree = (pc(bass) - pc(root)) % 12
        label += "/" + {0: "1", 1: "b2", 2: "2", 3: "b3", 4: "3", 5: "4", 6: "b5", 7: "5", 8: "b6", 9: "6",
                        10: "b7", 11: "7"}[degree]
    return label


def main() -> None:
    parser = argparse.ArgumentParser()
    parser.add_argument("reference")
    parser.add_argument("estimate")
    parser.add_argument("--tracks", help="comma-separated reference track names (default: all pitched)")
    parser.add_argument("--dump", help="write the reference labels here")
    args = parser.parse_args()
    ref = json.loads(Path(args.reference).read_text())
    est = json.loads(Path(args.estimate).read_text())
    ref_int, ref_lab = reference_labels(ref, args.tracks.split(",") if args.tracks else None)
    est_int, est_lab = estimate_labels(est)
    if args.dump:
        Path(args.dump).write_text("\n".join(f"{a:.3f}\t{b:.3f}\t{lab}" for (a, b), lab in zip(ref_int, ref_lab)))
    est_int, est_lab = mir_eval.util.adjust_intervals(est_int, est_lab, ref_int.min(), ref_int.max(),
                                                       mir_eval.chord.NO_CHORD, mir_eval.chord.NO_CHORD)
    merged, ref_m, est_m = mir_eval.util.merge_labeled_intervals(ref_int, ref_lab, est_int, est_lab)
    durations = mir_eval.util.intervals_to_durations(merged)
    result = {}
    for metric in ("root", "majmin", "sevenths", "tetrads"):
        comparison = getattr(mir_eval.chord, metric)(ref_m, est_m)
        result[metric] = round(float(mir_eval.chord.weighted_accuracy(comparison, durations)), 4)
        result[metric + "_coverage"] = round(float(durations[comparison >= 0].sum() / durations.sum()), 3)
    counts: dict[str, int] = {}
    for label in ref_lab:
        kind = label.split(":")[-1] if ":" in label else label
        counts[kind] = counts.get(kind, 0) + 1
    result["reference_beats"] = dict(sorted(counts.items(), key=lambda kv: -kv[1]))
    result["estimate_chords"] = len(est["chords"])
    print(json.dumps(result))


if __name__ == "__main__":
    main()
