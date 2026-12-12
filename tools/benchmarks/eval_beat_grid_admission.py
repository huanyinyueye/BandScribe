"""Sweep admission thresholds on cached quantized guitar tracks."""

import argparse
import json
import sys
from pathlib import Path

import mir_eval
import numpy as np

sys.path.insert(0, str(Path(__file__).resolve().parent))
from score_family import load_est_notes, load_ref_family, match_and_score  # noqa: E402


def attack_context(notes, solo_attacks=5, solo_gap=0.15):
    attacks = []
    for index in sorted(range(len(notes)), key=lambda i: notes[i]["onset"]):
        onset = notes[index]["onset"]
        if not attacks or onset - notes[attacks[-1][0]]["onset"] >= 0.03:
            attacks.append([])
        attacks[-1].append(index)

    sizes = np.zeros(len(notes), dtype=int)
    solos = np.zeros(len(notes), dtype=bool)
    run = []
    for attack in attacks + [[]]:
        if len(attack) != 1 or (
            run and notes[attack[0]]["onset"] - notes[run[-1]]["onset"] > solo_gap
        ):
            if len(run) >= solo_attacks:
                solos[run] = True
            run = []
        sizes[attack] = len(attack)
        if len(attack) == 1:
            run.extend(attack)
    return sizes, solos


def match_graph(ref, est):
    by_pitch = {pitch: np.flatnonzero(ref[:, 2] == pitch) for pitch in set(ref[:, 2])}
    graph = {}
    for index, (onset, _, pitch) in enumerate(est):
        candidates = by_pitch.get(pitch)
        if candidates is None:
            continue
        difference = np.round(abs(ref[candidates, 0] - onset), mir_eval.transcription.N_DECIMALS)
        neighbors = candidates[difference <= 0.05]
        if neighbors.size:
            graph[index] = neighbors.tolist()
    return graph


def measure(ref, est, conf, masks):
    baseline, correct = match_and_score(ref, est, conf, include_drop_curve=False)
    graph = match_graph(ref, est)
    points = {}
    for label, drop in masks.items():
        remaining = {note: neighbors for note, neighbors in graph.items() if not drop[note]}
        tp = len(mir_eval.util._bipartite_match(remaining))
        kept = len(est) - int(drop.sum())
        points[label] = {
            "removed": int(drop.sum()),
            "removed_matched_in_baseline": int((drop & correct).sum()),
            "tp": tp,
            "n_est": kept,
            "n_ref": len(ref),
            "f": 2 * tp / (len(ref) + kept),
            "r": tp / len(ref),
        }
    if points["none"]["tp"] != baseline["tp"]:
        raise ValueError("Sparse matching disagrees with mir_eval at baseline")
    return points


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("main_tree", type=Path)
    parser.add_argument("base_runs", type=Path)
    args = parser.parse_args()
    alignment = json.loads(
        (args.main_tree / "tools/benchmarks/reference_alignment.json").read_text(encoding="utf-8")
    )["songs"]
    report = {}
    for profile in ("balanced", "lightweight"):
        songs = report[profile] = {}
        for song, info in alignment.items():
            run = args.base_runs / profile / song
            sheet = json.loads((run / "score.json").read_text(encoding="utf-8"))
            notes = [note for t in sheet["tracks"] if t["family"] == "guitar" for note in t["notes"]]
            est, conf = load_est_notes(run, "guitar", "score")
            off_grid = np.array(["off-grid" in note.get("flags", ()) for note in notes])
            sizes, solos = attack_context(notes)
            masks = {"none": np.zeros(len(notes), dtype=bool)}
            for threshold in (0.25, 0.30, 0.35, 0.40, 0.45, 0.50, 0.55, 0.60):
                low = off_grid & (conf < threshold * 0.6)
                masks[f"{threshold:.2f}:unprotected"] = low
                masks[f"{threshold:.2f}:solo"] = low & ~solos
                masks[f"{threshold:.2f}:solo+chord"] = low & ~solos & (sizes < 3)
                masks[f"{threshold:.2f}:solo+double_stop"] = low & ~solos & (sizes < 2)
            windows = {"whole": (None, None)}
            if song == "neo":
                windows["30–90"] = (30.0, 90.0)
            if info["max_time"] is not None:
                windows["clean"] = (0.0, info["max_time"])
            song_report = songs[song] = {
                "off_grid": int(off_grid.sum()),
                "protected_solo_at_0.50": int((masks["0.50:unprotected"] & solos).sum()),
                "protected_chord_at_0.50": int((masks["0.50:unprotected"] & (sizes >= 3)).sum()),
            }
            for name, (start, end) in windows.items():
                ref = load_ref_family(args.main_tree / info["reference"], "guitar",
                                      info["audio_offset_seconds"], start, end, dedup=False)
                inside = (est[:, 0] >= start) & (est[:, 0] < end) if start is not None else slice(None)
                song_report[name] = measure(ref, est[inside], conf[inside],
                                            {label: mask[inside] for label, mask in masks.items()})
    print(json.dumps(report, indent=2))


if __name__ == "__main__":
    main()
