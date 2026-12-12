"""Basic Pitch ablation (Q1) and Dettato-as-second-opinion consensus evaluation (Q3).

Reproduces internal/transcription/consensus.go (greedy 1-to-1 matching by min |onset_p - onset_s|
within tolerance=0.05 s, same MIDI pitch) and scores against Guitar Pro references using mir_eval
(onset tolerance 50 ms, same pitch, offset_ratio=None).

Usage:
    .cache/eval-dettato/venv/Scripts/python.exe tools/benchmarks/consensus_ablation.py --mode bp
    .cache/eval-dettato/venv/Scripts/python.exe tools/benchmarks/consensus_ablation.py --mode dettato \
        --dettato-dir .cache/eval-dettato/outputs --variant guitar_transcriber
"""

from __future__ import annotations

import argparse
import json
from pathlib import Path
from typing import Any

import mir_eval
import numpy as np

from score_vs_gp import tick_to_seconds

TOL = 0.05
MATCHED_BASE = 0.6
PRIMARY_ONLY_SCALE = 0.7
SECONDARY_ONLY_SCALE = 0.35

SONGS = [
    {"id": "neo", "name": "Neo-Aspect", "dir": "out/neo-guitar-pc", "ref": "out/reference/neo.json", "offset": 0.172125},
    {"id": "ringing", "name": "Ringing Bloom", "dir": "out/ringing-guitar-pc", "ref": "out/reference/ringing.json", "offset": 0.0},
    {"id": "singalive", "name": "Sing Alive", "dir": "out/singalive", "ref": "out/reference/singalive.json", "offset": 0.115},
    {"id": "songiam", "name": "Song I am.", "dir": "out/songiam", "ref": "out/reference/songiam.json", "offset": 0.0},
]

CONF_BINS = [
    ("<0.3", -1e9, 0.3),
    ("0.3-0.5", 0.3, 0.5),
    ("0.5-0.75", 0.5, 0.75),
    ("0.75-0.9", 0.75, 0.9),
    (">=0.9", 0.9, 1e9),
]

DROP_THRESHOLDS = [0.0, 0.25, 0.30, 0.35, 0.40, 0.45, 0.50, 0.55, 0.60, 0.65, 0.70, 0.75, 0.80, 0.85, 0.90, 0.95]


def load_ref_guitar(ref_path: Path, offset: float) -> np.ndarray:
    """Load all guitar tracks (not isPercussion and 24 <= program <= 31), dedup < 0.03 s same pitch."""
    ref = json.loads(ref_path.read_text("utf-8"))
    ref["audio_offset_seconds"] = offset
    conv = tick_to_seconds(ref)
    rows = []
    for track in ref["tracks"]:
        if not track.get("isPercussion", False) and 24 <= track.get("program", -1) <= 31:
            for note in track["notes"]:
                rows.append((conv(note["tick"]), conv(note["tick"] + note["length"]), int(note["key"])))
    rows.sort()
    out: list[tuple[float, float, int]] = []
    for row in rows:
        if not any(abs(row[0] - prev[0]) < 0.03 and row[2] == prev[2] for prev in out[-12:]):
            out.append(row)
    return np.array(out, dtype=float).reshape(-1, 3)


def load_notes_json(path: Path) -> list[dict[str, Any]]:
    data = json.loads(path.read_text("utf-8"))
    notes = []
    for item in data:
        onset = float(item["onset"])
        offset = max(float(item.get("offset", onset + 0.05)), onset + 0.01)
        pitch = int(item["pitch"])
        conf = float(item.get("conf", item.get("score", 1.0)))
        notes.append({
            "onset": onset,
            "offset": offset,
            "pitch": pitch,
            "conf": conf,
            "sources": list(item.get("sources", [])),
            "flags": list(item.get("flags", [])),
            "velocity": int(item.get("velocity", 80)),
        })
    return notes


def notes_to_array(notes: list[dict[str, Any]]) -> np.ndarray:
    if not notes:
        return np.zeros((0, 3), dtype=float)
    return np.array([(n["onset"], max(n["offset"], n["onset"] + 0.01), n["pitch"]) for n in notes], dtype=float)


def slice_window_ref(ref: np.ndarray, window: tuple[float, float] | None) -> np.ndarray:
    if window is None or len(ref) == 0:
        return ref
    lo, hi = window
    return ref[(ref[:, 0] >= lo) & (ref[:, 0] < hi)]


def slice_window_notes(notes: list[dict[str, Any]], window: tuple[float, float] | None) -> list[dict[str, Any]]:
    if window is None:
        return notes
    lo, hi = window
    return [n for n in notes if lo <= n["onset"] < hi]


def match_vs_ref(ref: np.ndarray, est_notes: list[dict[str, Any]]) -> tuple[np.ndarray, dict[str, Any]]:
    """Run mir_eval 1-to-1 matching (onset tol 50 ms, same pitch, offset_ratio=None).

    Returns (correct_mask_bool_len_est, metrics_dict).
    """
    n_ref = len(ref)
    n_est = len(est_notes)
    correct = np.zeros(n_est, dtype=bool)
    if n_ref == 0 or n_est == 0:
        return correct, {"tp": 0, "n_ref": n_ref, "n_est": n_est, "p": 0.0, "r": 0.0, "f": 0.0}
    est = notes_to_array(est_notes)
    ri = np.c_[ref[:, 0], np.maximum(ref[:, 1], ref[:, 0] + 0.05)]
    ei = np.c_[est[:, 0], np.maximum(est[:, 1], est[:, 0] + 0.05)]
    matched = mir_eval.transcription.match_notes(
        ri, mir_eval.util.midi_to_hz(ref[:, 2]),
        ei, mir_eval.util.midi_to_hz(est[:, 2]),
        onset_tolerance=TOL, offset_ratio=None,
    )
    for _, est_idx in matched:
        correct[est_idx] = True
    tp = int(correct.sum())
    prec = tp / n_est
    rec = tp / n_ref
    f1 = 2 * prec * rec / (prec + rec) if (prec + rec) > 0 else 0.0
    return correct, {"tp": tp, "n_ref": n_ref, "n_est": n_est, "p": prec, "r": rec, "f": f1}


def prf_from_counts(tp: int, n_est: int, n_ref: int) -> dict[str, Any]:
    prec = tp / n_est if n_est > 0 else 0.0
    rec = tp / n_ref if n_ref > 0 else 0.0
    f1 = 2 * prec * rec / (prec + rec) if (prec + rec) > 0 else 0.0
    return {"tp": tp, "n_est": n_est, "n_ref": n_ref, "p": prec, "r": rec, "f": f1}


def match_notes_go(primary: list[dict[str, Any]], secondary: list[dict[str, Any]],
                   tolerance: float = TOL) -> list[tuple[int, int]]:
    """Exact port of MatchNotes in internal/transcription/consensus.go."""
    p_order = sorted(range(len(primary)), key=lambda idx: primary[idx]["onset"])
    s_order = sorted(range(len(secondary)), key=lambda idx: secondary[idx]["onset"])
    start = 0
    candidates: list[tuple[float, int, int]] = []
    for p_idx in p_order:
        p_note = primary[p_idx]
        p_on = p_note["onset"]
        while start < len(s_order) and secondary[s_order[start]]["onset"] < p_on - tolerance:
            start += 1
        for s_idx in s_order[start:]:
            s_note = secondary[s_idx]
            if s_note["onset"] > p_on + tolerance:
                break
            if p_note["pitch"] == s_note["pitch"]:
                candidates.append((abs(p_on - s_note["onset"]), p_idx, s_idx))
    candidates.sort(key=lambda item: (item[0], item[1], item[2]))
    used_p = [False] * len(primary)
    used_s = [False] * len(secondary)
    pairs: list[tuple[int, int]] = []
    for _, p_idx, s_idx in candidates:
        if not used_p[p_idx] and not used_s[s_idx]:
            pairs.append((p_idx, s_idx))
            used_p[p_idx] = True
            used_s[s_idx] = True
    pairs.sort()
    return pairs


def run_consensus_go(primary: list[dict[str, Any]], secondary: list[dict[str, Any]],
                     tolerance: float = TOL) -> dict[str, Any]:
    """Build matched, primary_only, secondary_only, union (Consensus), and intersection notes."""
    pairs = match_notes_go(primary, secondary, tolerance=tolerance)
    used_p = set()
    used_s = set()
    matched_notes: list[dict[str, Any]] = []
    matched_secondary_conf: dict[int, float] = {}
    for p_idx, s_idx in pairs:
        used_p.add(p_idx)
        used_s.add(s_idx)
        p_note = primary[p_idx]
        s_note = secondary[s_idx]
        conf = MATCHED_BASE + (1.0 - MATCHED_BASE) * (p_note["conf"] + s_note["conf"]) / 2.0
        matched_secondary_conf[p_idx] = s_note["conf"]
        matched_notes.append({
            **p_note,
            "conf": conf,
            "group": "agreed",
            "sec_conf": s_note["conf"],
            "prim_conf": p_note["conf"],
            "p_idx": p_idx,
        })

    primary_only_notes: list[dict[str, Any]] = []
    for p_idx, p_note in enumerate(primary):
        if p_idx not in used_p:
            primary_only_notes.append({
                **p_note,
                "conf": p_note["conf"] * PRIMARY_ONLY_SCALE,
                "group": "primary_only",
                "sec_conf": 0.0,
                "prim_conf": p_note["conf"],
                "p_idx": p_idx,
            })

    secondary_only_notes: list[dict[str, Any]] = []
    for s_idx, s_note in enumerate(secondary):
        if s_idx not in used_s:
            secondary_only_notes.append({
                **s_note,
                "conf": s_note["conf"] * SECONDARY_ONLY_SCALE,
                "group": "secondary_only",
                "sec_conf": s_note["conf"],
                "prim_conf": 0.0,
                "p_idx": -1,
            })

    union_notes = sorted(
        matched_notes + primary_only_notes + secondary_only_notes,
        key=lambda n: (n["onset"], n["pitch"]),
    )
    inter_notes = sorted(matched_notes, key=lambda n: (n["onset"], n["pitch"]))
    primary_annotated = sorted(matched_notes + primary_only_notes, key=lambda n: (n["onset"], n["pitch"]))
    return {
        "pairs": pairs,
        "matched": matched_notes,
        "primary_only": primary_only_notes,
        "secondary_only": secondary_only_notes,
        "union": union_notes,
        "intersection": inter_notes,
        "primary_annotated": primary_annotated,
        "matched_secondary_conf": matched_secondary_conf,
        "stats": {
            "matched": len(pairs),
            "primary_only": len(primary_only_notes),
            "secondary_only": len(secondary_only_notes),
        },
    }


def roc_auc(scores: np.ndarray, labels: np.ndarray) -> float | None:
    """Exact ROC AUC via rank-sum (handles ties with average rank)."""
    labels = np.asarray(labels, dtype=bool)
    scores = np.asarray(scores, dtype=float)
    n_pos = int(labels.sum())
    n_neg = int((~labels).sum())
    if n_pos == 0 or n_neg == 0:
        return None
    order = np.argsort(scores, kind="mergesort")
    sorted_scores = scores[order]
    ranks = np.empty(len(scores), dtype=float)
    idx = 0
    while idx < len(scores):
        end = idx + 1
        while end < len(scores) and sorted_scores[end] == sorted_scores[idx]:
            end += 1
        avg_rank = 0.5 * (idx + 1 + end)
        ranks[order[idx:end]] = avg_rank
        idx = end
    pos_rank_sum = float(ranks[labels].sum())
    return (pos_rank_sum - n_pos * (n_pos + 1) / 2.0) / (n_pos * n_neg)


def binned_correctness(scores: np.ndarray, labels: np.ndarray) -> list[dict[str, Any]]:
    scores = np.asarray(scores, dtype=float)
    labels = np.asarray(labels, dtype=bool)
    rows = []
    for name, lo, hi in CONF_BINS:
        mask = (scores >= lo) & (scores < hi)
        cnt = int(mask.sum())
        corr = int(labels[mask].sum())
        rows.append({
            "bin": name,
            "count": cnt,
            "correct": corr,
            "rate": (corr / cnt) if cnt > 0 else None,
        })
    return rows


def best_drop_curve(song_items: list[tuple[np.ndarray, list[dict[str, Any]], np.ndarray]],
                    thresholds: list[float] | None = None) -> dict[str, Any]:
    """Compute F1 curve when dropping notes with score < t.

    Each item in song_items is (ref_array, notes_list, scores_array).
    Re-runs mir_eval matching at each threshold so 1-to-1 matching is exact after filtering.
    """
    if thresholds is None:
        thresholds = list(DROP_THRESHOLDS)
    curve = []
    for thresh in thresholds:
        tp_sum = 0
        est_sum = 0
        ref_sum = 0
        for ref, notes, scores in song_items:
            kept = [note for note, sc in zip(notes, scores) if sc >= thresh]
            _, metrics = match_vs_ref(ref, kept)
            tp_sum += metrics["tp"]
            est_sum += metrics["n_est"]
            ref_sum += metrics["n_ref"]
        row = prf_from_counts(tp_sum, est_sum, ref_sum)
        row["threshold"] = thresh
        curve.append(row)
    base_f1 = curve[0]["f"] if curve else 0.0
    best_row = max(curve, key=lambda r: r["f"]) if curve else None
    return {
        "base_f1": base_f1,
        "best": best_row,
        "improves": bool(best_row and best_row["f"] > base_f1 + 1e-6),
        "curve": curve,
    }


def extract_pitch_votes(note: dict[str, Any]) -> int:
    for flag in note.get("flags", []):
        if flag.startswith("pitch-votes:"):
            try:
                return int(flag.split(":", 1)[1])
            except ValueError:
                pass
    return 3


def verify_baseline() -> dict[str, Any]:
    """Verify known Neo-Aspect baseline and all 4 final_guitar.json scores."""
    out: dict[str, Any] = {}
    neo_split = Path("out/neo-split/notes/final_guitar.json")
    if neo_split.exists():
        ref = load_ref_guitar(Path("out/reference/neo.json"), 0.172125)
        est = load_notes_json(neo_split)
        _, whole = match_vs_ref(ref, est)
        _, win = match_vs_ref(slice_window_ref(ref, (30.0, 90.0)), slice_window_notes(est, (30.0, 90.0)))
        out["neo_split_whole"] = whole
        out["neo_split_30_90"] = win
    for song in SONGS:
        ref = load_ref_guitar(Path(song["ref"]), song["offset"])
        est = load_notes_json(Path(song["dir"]) / "notes" / "final_guitar.json")
        _, whole = match_vs_ref(ref, est)
        out[f"{song['id']}_final_whole"] = whole
        if song["id"] == "neo":
            _, win = match_vs_ref(slice_window_ref(ref, (30.0, 90.0)), slice_window_notes(est, (30.0, 90.0)))
            out["neo_final_30_90"] = win
    return out


def evaluate_second_opinion(
    secondary_loader,
    label: str,
    check_manifest: bool = False,
) -> dict[str, Any]:
    """Evaluate primary (MuScriptor raw) vs secondary (Basic Pitch or Dettato)."""
    per_song: dict[str, Any] = {}

    pooled_counts = {
        "mus_only": [0, 0, 0],
        "union": [0, 0, 0],
        "inter": [0, 0, 0],
        "sec_only_model": [0, 0, 0],
    }
    pooled_union_groups = {
        "agreed": [0, 0],
        "primary_only": [0, 0],
        "secondary_only": [0, 0],
    }
    pooled_prim_groups = {
        "agreed": [0, 0],
        "primary_only": [0, 0],
    }
    pooled_union_scores: list[float] = []
    pooled_union_labels: list[bool] = []
    pooled_prim_consensus_scores: list[float] = []
    pooled_prim_sec_conf_scores: list[float] = []
    pooled_prim_votes_sec_scores: list[float] = []
    pooled_prim_labels: list[bool] = []
    pooled_sec_scores: list[float] = []
    pooled_sec_labels: list[bool] = []

    union_drop_items = []
    prim_sec_drop_items = []
    prim_cons_drop_items = []
    prim_votes_sec_drop_items = []
    sec_drop_items = []

    neo_30_90: dict[str, Any] = {}

    for song in SONGS:
        sid = song["id"]
        ref = load_ref_guitar(Path(song["ref"]), song["offset"])
        primary = load_notes_json(Path(song["dir"]) / "notes" / "raw_muscriptor_medium_guitar.json")
        secondary = secondary_loader(song)

        cons = run_consensus_go(primary, secondary, tolerance=TOL)

        if check_manifest:
            manifest = json.loads((Path(song["dir"]) / "manifest.json").read_text("utf-8"))
            m_stats = manifest.get("consensus", {}).get("guitar", {})
            diff_m = abs(int(m_stats.get("matched", -1)) - cons["stats"]["matched"])
            if diff_m > 5:
                raise AssertionError(f"{sid}: matched mismatch {m_stats} vs {cons['stats']}")
            if diff_m > 0:
                print(f"[note] {sid}: manifest matched={m_stats.get('matched')} vs Go consensus.go={cons['stats']['matched']} (50 ms float boundary)")

        prim_corr, prim_m = match_vs_ref(ref, cons["primary_annotated"])
        union_corr, union_m = match_vs_ref(ref, cons["union"])
        inter_corr, inter_m = match_vs_ref(ref, cons["intersection"])
        sec_corr, sec_m = match_vs_ref(ref, secondary)

        for key, metrics in [
            ("mus_only", prim_m),
            ("union", union_m),
            ("inter", inter_m),
            ("sec_only_model", sec_m),
        ]:
            pooled_counts[key][0] += metrics["tp"]
            pooled_counts[key][1] += metrics["n_est"]
            pooled_counts[key][2] += metrics["n_ref"]

        u_groups = {}
        for grp in ("agreed", "primary_only", "secondary_only"):
            idxs = [i for i, n in enumerate(cons["union"]) if n["group"] == grp]
            corr = int(union_corr[idxs].sum()) if idxs else 0
            u_groups[grp] = {"correct": corr, "count": len(idxs), "rate": (corr / len(idxs)) if idxs else None}
            pooled_union_groups[grp][0] += corr
            pooled_union_groups[grp][1] += len(idxs)

        p_groups = {}
        for grp in ("agreed", "primary_only"):
            idxs = [i for i, n in enumerate(cons["primary_annotated"]) if n["group"] == grp]
            corr = int(prim_corr[idxs].sum()) if idxs else 0
            p_groups[grp] = {"correct": corr, "count": len(idxs), "rate": (corr / len(idxs)) if idxs else None}
            pooled_prim_groups[grp][0] += corr
            pooled_prim_groups[grp][1] += len(idxs)

        union_scores = np.array([n["conf"] for n in cons["union"]], dtype=float)
        prim_cons_scores = np.array([n["conf"] for n in cons["primary_annotated"]], dtype=float)
        prim_sec_scores = np.array([n["sec_conf"] for n in cons["primary_annotated"]], dtype=float)
        prim_votes_sec_scores = np.array([
            (extract_pitch_votes(n) / 3.0) * (0.5 + 0.5 * n["sec_conf"])
            for n in cons["primary_annotated"]
        ], dtype=float)
        sec_scores = np.array([n["conf"] for n in secondary], dtype=float)

        pooled_union_scores.extend(union_scores.tolist())
        pooled_union_labels.extend(union_corr.tolist())
        pooled_prim_consensus_scores.extend(prim_cons_scores.tolist())
        pooled_prim_sec_conf_scores.extend(prim_sec_scores.tolist())
        pooled_prim_votes_sec_scores.extend(prim_votes_sec_scores.tolist())
        pooled_prim_labels.extend(prim_corr.tolist())
        pooled_sec_scores.extend(sec_scores.tolist())
        pooled_sec_labels.extend(sec_corr.tolist())

        union_drop_items.append((ref, cons["union"], union_scores))
        prim_sec_drop_items.append((ref, cons["primary_annotated"], prim_sec_scores))
        prim_cons_drop_items.append((ref, cons["primary_annotated"], prim_cons_scores))
        prim_votes_sec_drop_items.append((ref, cons["primary_annotated"], prim_votes_sec_scores))
        sec_drop_items.append((ref, secondary, sec_scores))

        per_song[sid] = {
            "name": song["name"],
            "stats": cons["stats"],
            "mus_only": prim_m,
            "union": union_m,
            "inter": inter_m,
            "sec_model": sec_m,
            "union_groups": u_groups,
            "primary_groups": p_groups,
            "auc_union_consensus_conf": roc_auc(union_scores, union_corr),
            "auc_prim_consensus_conf": roc_auc(prim_cons_scores, prim_corr),
            "auc_prim_sec_conf_or_0": roc_auc(prim_sec_scores, prim_corr),
            "auc_prim_votes_plus_sec": roc_auc(prim_votes_sec_scores, prim_corr),
            "auc_sec_own_conf": roc_auc(sec_scores, sec_corr),
        }

        if sid == "neo":
            ref_w = slice_window_ref(ref, (30.0, 90.0))
            _, m_prim_w = match_vs_ref(ref_w, slice_window_notes(cons["primary_annotated"], (30.0, 90.0)))
            _, m_union_w = match_vs_ref(ref_w, slice_window_notes(cons["union"], (30.0, 90.0)))
            _, m_inter_w = match_vs_ref(ref_w, slice_window_notes(cons["intersection"], (30.0, 90.0)))
            _, m_sec_w = match_vs_ref(ref_w, slice_window_notes(secondary, (30.0, 90.0)))
            neo_30_90 = {
                "mus_only": m_prim_w,
                "union": m_union_w,
                "inter": m_inter_w,
                "sec_model": m_sec_w,
            }

    pooled = {
        "mus_only": prf_from_counts(*pooled_counts["mus_only"]),
        "union": prf_from_counts(*pooled_counts["union"]),
        "inter": prf_from_counts(*pooled_counts["inter"]),
        "sec_model": prf_from_counts(*pooled_counts["sec_only_model"]),
        "union_groups": {
            grp: {"correct": c, "count": n, "rate": (c / n) if n > 0 else None}
            for grp, (c, n) in pooled_union_groups.items()
        },
        "primary_groups": {
            grp: {"correct": c, "count": n, "rate": (c / n) if n > 0 else None}
            for grp, (c, n) in pooled_prim_groups.items()
        },
        "auc_union_consensus_conf": roc_auc(np.array(pooled_union_scores), np.array(pooled_union_labels)),
        "bins_union_consensus_conf": binned_correctness(np.array(pooled_union_scores), np.array(pooled_union_labels)),
        "auc_prim_consensus_conf": roc_auc(np.array(pooled_prim_consensus_scores), np.array(pooled_prim_labels)),
        "bins_prim_consensus_conf": binned_correctness(np.array(pooled_prim_consensus_scores), np.array(pooled_prim_labels)),
        "auc_prim_sec_conf_or_0": roc_auc(np.array(pooled_prim_sec_conf_scores), np.array(pooled_prim_labels)),
        "bins_prim_sec_conf_or_0": binned_correctness(np.array(pooled_prim_sec_conf_scores), np.array(pooled_prim_labels)),
        "auc_prim_votes_plus_sec": roc_auc(np.array(pooled_prim_votes_sec_scores), np.array(pooled_prim_labels)),
        "bins_prim_votes_plus_sec": binned_correctness(np.array(pooled_prim_votes_sec_scores), np.array(pooled_prim_labels)),
        "auc_sec_own_conf": roc_auc(np.array(pooled_sec_scores), np.array(pooled_sec_labels)),
        "bins_sec_own_conf": binned_correctness(np.array(pooled_sec_scores), np.array(pooled_sec_labels)),
        "best_drop_union_consensus": best_drop_curve(union_drop_items),
        "best_drop_prim_sec_or_0": best_drop_curve(prim_sec_drop_items),
        "best_drop_prim_consensus": best_drop_curve(prim_cons_drop_items),
        "best_drop_prim_votes_plus_sec": best_drop_curve(prim_votes_sec_drop_items),
        "best_drop_sec_own": best_drop_curve(sec_drop_items),
    }

    return {
        "label": label,
        "per_song": per_song,
        "neo_30_90": neo_30_90,
        "pooled": pooled,
    }


def main() -> None:
    parser = argparse.ArgumentParser()
    parser.add_argument("--mode", choices=["bp", "dettato"], required=True)
    parser.add_argument("--dettato-dir", type=Path, default=Path(".cache/eval-dettato/outputs"))
    parser.add_argument("--variant", default="guitar_transcriber",
                        help="For --mode dettato: guitar_transcriber, guitar_evidence, mix_transcriber, mix_evidence")
    parser.add_argument("--out-json", type=Path, default=None)
    args = parser.parse_args()

    baseline = verify_baseline()

    if args.mode == "bp":
        result = evaluate_second_opinion(
            secondary_loader=lambda song: load_notes_json(Path(song["dir"]) / "notes" / "raw_basic_pitch_guitar.json"),
            label="basic_pitch",
            check_manifest=True,
        )
    else:
        variant = args.variant
        result = evaluate_second_opinion(
            secondary_loader=lambda song: load_notes_json(args.dettato_dir / f"{song['id']}_{variant}.json"),
            label=f"dettato_{variant}",
            check_manifest=False,
        )

    payload = {"baseline": baseline, "result": result}
    if args.out_json:
        args.out_json.parent.mkdir(parents=True, exist_ok=True)
        args.out_json.write_text(json.dumps(payload, indent=2), encoding="utf-8")

    print(f"=== Mode: {result['label']} ===")
    print("Baseline Neo-split 30-90s F1:", round(baseline.get("neo_split_30_90", {}).get("f", 0.0), 4),
          "whole F1:", round(baseline.get("neo_split_whole", {}).get("f", 0.0), 4))
    print("\nPer-song F1 (MuScriptor only / Union / Intersection / Secondary only):")
    for sid, row in result["per_song"].items():
        print(
            f"  {sid:10s} | Mus={row['mus_only']['f']:.4f} | Union={row['union']['f']:.4f} "
            f"| Inter={row['inter']['f']:.4f} | Sec={row['sec_model']['f']:.4f} "
            f"| Agreed={row['union_groups']['agreed']['rate']:.3f}({row['union_groups']['agreed']['count']}) "
            f"| MusOnly={row['union_groups']['primary_only']['rate']:.3f}({row['union_groups']['primary_only']['count']}) "
            f"| SecOnly={row['union_groups']['secondary_only']['rate']:.3f}({row['union_groups']['secondary_only']['count']})"
        )
    nw = result["neo_30_90"]
    print(f"  {'neo 30-90':10s} | Mus={nw['mus_only']['f']:.4f} | Union={nw['union']['f']:.4f} "
          f"| Inter={nw['inter']['f']:.4f} | Sec={nw['sec_model']['f']:.4f}")
    p = result["pooled"]
    print(f"  {'POOLED':10s} | Mus={p['mus_only']['f']:.4f} | Union={p['union']['f']:.4f} "
          f"| Inter={p['inter']['f']:.4f} | Sec={p['sec_model']['f']:.4f}")
    print("\nPooled correctness (union match):")
    for grp, info in p["union_groups"].items():
        print(f"  {grp:15s}: {info['rate']:.4f} ({info['correct']}/{info['count']})")
    print("Pooled correctness (MuScriptor match, confirmed vs unconfirmed):")
    for grp, info in p["primary_groups"].items():
        print(f"  {grp:15s}: {info['rate']:.4f} ({info['correct']}/{info['count']})")
    print("\nPooled ROC AUC:")
    for key in ("auc_union_consensus_conf", "auc_prim_consensus_conf", "auc_prim_sec_conf_or_0",
                "auc_prim_votes_plus_sec", "auc_sec_own_conf"):
        val = p[key]
        print(f"  {key:28s}: {val:.4f}" if val is not None else f"  {key:28s}: None")
    print("\nBest-drop summary:")
    for key in ("best_drop_union_consensus", "best_drop_prim_sec_or_0", "best_drop_prim_consensus", "best_drop_sec_own"):
        bd = p[key]
        b = bd["best"]
        print(f"  {key:28s}: base={bd['base_f1']:.4f} -> best={b['f']:.4f} @ t={b['threshold']:.2f} "
              f"(P={b['p']:.4f}, R={b['r']:.4f}, kept={b['n_est']})")


if __name__ == "__main__":
    main()
