"""Compare two whole-song runs using the same Guitar Pro reference."""

from __future__ import annotations

import argparse
import json
from pathlib import Path

import numpy as np
from mir_eval.transcription import precision_recall_f1_overlap
from mir_eval.util import midi_to_hz

from benchmarks.score_vs_gp import TOL, est_notes, ref_notes


def read_json(path: Path):
    return json.loads(path.read_text(encoding="utf-8"))


def score(reference: np.ndarray, estimated: np.ndarray) -> float:
    return float(precision_recall_f1_overlap(
        reference[:, :2], midi_to_hz(reference[:, 2]),
        estimated[:, :2], midi_to_hz(estimated[:, 2]),
        onset_tolerance=TOL, offset_ratio=None,
    )[2])


def excerpt(notes: np.ndarray) -> np.ndarray:
    return notes[(notes[:, 0] >= 30) & (notes[:, 0] < 90)]


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("reference", type=Path)
    parser.add_argument("baseline", type=Path)
    parser.add_argument("candidate", type=Path)
    parser.add_argument("--track", default="Distortion Guitar")
    parser.add_argument("--audio-offset", type=float, default=0)
    parser.add_argument("--minimum-excerpt", type=float, default=0)
    args = parser.parse_args()
    reference = read_json(args.reference)
    reference["audio_offset_seconds"] = args.audio_offset
    ref = ref_notes(reference, [args.track])
    base = est_notes(args.baseline / "notes" / "final_guitar.json")
    actual = est_notes(args.candidate / "notes" / "final_guitar.json")
    if not len(ref) or not len(base) or not len(actual):
        parser.error("reference and both runs must contain guitar notes")
    failed = False
    for label, ref_set, base_set, actual_set, minimum in (
        ("whole song", ref, base, actual, 0),
        ("30–90 s", excerpt(ref), excerpt(base), excerpt(actual), args.minimum_excerpt),
    ):
        before, after = score(ref_set, base_set), score(ref_set, actual_set)
        print(f"{label}: {before:.9f} -> {after:.9f} ({len(base_set)} -> {len(actual_set)} notes)")
        failed |= after < max(before, minimum)
    baseline = read_json(args.baseline / "analysis.json")
    candidate = read_json(args.candidate / "analysis.json")
    for key in ("beats", "downbeats", "meter", "bars"):
        equal = baseline[key] == candidate[key]
        print(f"{key}: {'equal' if equal else 'different'}")
        failed |= not equal
    return int(failed)


if __name__ == "__main__":
    raise SystemExit(main())
