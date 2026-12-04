"""Score a run with split guitars (Guitar 1 rhythm / Guitar 2 lead) against a Guitar Pro reference.

    node tools/benchmarks/gp_reference.mjs ref.gp ref.json
    uv run python tools/benchmarks/guitar_split.py ref.json out/<song> --offset 0.172125 [--window 30 90]

ref.json may also be a per-part reference in seconds, {"rhythm": [[onset, offset, midi], ...], "lead": [...]}
(the GuitarSet two-guitar mixes of docs/e2e/2026-12-04-dual-guitar).

Reports, for the whole song (or the window): note F1 of the guitar tracks together against all reference
guitars (the split must not change it), note F1 of each part against every reference guitar, and the
share of correctly transcribed notes that landed in each part per reference guitar.
"""

from __future__ import annotations

import argparse
import json
from pathlib import Path

import mir_eval
import numpy as np

from score_vs_gp import tick_to_seconds

TOL = 0.05


def f1(ref_on, ref_pitch, est_on, est_off, est_pitch):
    if not len(ref_on) or not len(est_on):
        return {"p": 0.0, "r": 0.0, "f": 0.0, "n_ref": int(len(ref_on)), "n_est": int(len(est_on))}
    p, r, f, _ = mir_eval.transcription.precision_recall_f1_overlap(
        np.c_[ref_on, ref_on + 0.1], mir_eval.util.midi_to_hz(ref_pitch),
        np.c_[est_on, np.maximum(est_off, est_on + 0.05)], mir_eval.util.midi_to_hz(est_pitch),
        onset_tolerance=TOL, offset_ratio=None)
    return {"p": round(p, 3), "r": round(r, 3), "f": round(f, 3), "n_ref": int(len(ref_on)), "n_est": int(len(est_on))}


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("reference")
    parser.add_argument("run")
    parser.add_argument("--offset", type=float, default=0.0, help="audio offset of the reference in seconds")
    parser.add_argument("--window", type=float, nargs=2, default=None)
    args = parser.parse_args()
    ref = json.loads(Path(args.reference).read_text(encoding="utf-8"))
    if "tracks" in ref:
        ref["audio_offset_seconds"] = args.offset
        conv = tick_to_seconds(ref)
        guitars = [i for i, t in enumerate(ref["tracks"]) if not t["isPercussion"] and 24 <= t["program"] <= 31]
        names = [f"GT{g + 1} {ref['tracks'][i]['name']} ({len(ref['tracks'][i]['notes'])} notes)" for g, i in enumerate(guitars)]
        rows = sorted((conv(n["tick"]), n["key"], g) for g, i in enumerate(guitars) for n in ref["tracks"][i]["notes"])
    else:
        guitars = list(ref)
        names = [f"GT{g + 1} {part} ({len(ref[part])} notes)" for g, part in enumerate(guitars)]
        rows = sorted((on + args.offset, int(pitch), g) for g, part in enumerate(guitars) for on, _, pitch in ref[part])
    ron = np.array([r[0] for r in rows]); rp = np.array([r[1] for r in rows]); rt = np.array([r[2] for r in rows])
    score = json.loads((Path(args.run) / "score.json").read_text(encoding="utf-8"))
    parts = [t for t in score["tracks"] if t["family"] == "guitar"]
    notes = [(n["onset"], n["offset"], n["pitch"], k) for k, t in enumerate(parts) for n in t["notes"]]
    eon = np.array([n[0] for n in notes]); eoff = np.array([n[1] for n in notes])
    ep = np.array([n[2] for n in notes]); epart = np.array([n[3] for n in notes])
    if args.window:
        a, b = args.window
        keep = (ron >= a) & (ron < b); ron, rp, rt = ron[keep], rp[keep], rt[keep]
        keep = (eon >= a) & (eon < b); eon, eoff, ep, epart = eon[keep], eoff[keep], ep[keep], epart[keep]
    result = {"parts": [t["name"] for t in parts],
              "reference": names,
              "together": f1(ron, rp, eon, eoff, ep), "per_part": {}, "assignment": {}}
    for k, name in enumerate(result["parts"]):
        sel = epart == k
        result["per_part"][name] = {f"GT{g + 1}": f1(ron[rt == g], rp[rt == g], eon[sel], eoff[sel], ep[sel])["f"]
                                    for g in range(len(guitars))}
    matched = mir_eval.transcription.match_notes(
        np.c_[ron, ron + 0.1], mir_eval.util.midi_to_hz(rp),
        np.c_[eon, np.maximum(eoff, eon + 0.05)], mir_eval.util.midi_to_hz(ep), onset_tolerance=TOL, offset_ratio=None)
    for g in range(len(guitars)):
        counts = [int(sum(1 for r, e in matched if rt[r] == g and epart[e] == k)) for k in range(len(parts))]
        result["assignment"][f"GT{g + 1}"] = dict(zip(result["parts"], counts))
    print(json.dumps(result, ensure_ascii=False, indent=1))


if __name__ == "__main__":
    main()
