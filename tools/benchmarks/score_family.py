"""Score one family (from notes/final_<family>.json or score.json) against a GP reference.

Reports P/R/F1, ROC AUC of confidence vs correctness, confidence-bin calibration,
"?" (<0.5) stats, and best-drop threshold sweep.
"""

from __future__ import annotations

import argparse
import json
import sys
from pathlib import Path

import mir_eval
import numpy as np
from sklearn.metrics import roc_auc_score

sys.path.insert(0, str(Path(__file__).resolve().parent))
from score_vs_gp import segmented_offset_check, tick_to_seconds  # noqa: E402

FAMILY_PROGRAMS = {"guitar": (24, 31), "bass": (32, 39)}
CONF_BINS = [
    ("<0.3", 0.0, 0.3),
    ("0.3-0.5", 0.3, 0.5),
    ("0.5-0.75", 0.5, 0.75),
    ("0.75-0.9", 0.75, 0.9),
    (">=0.9", 0.9, 1.01),
]
DROP_THRESHOLDS = [0.0, 0.25, 0.3, 0.35, 0.4, 0.45, 0.5, 0.55, 0.6, 0.7, 0.8]


def load_ref_family(ref_path: str | Path, family: str, offset: float = 0.0,
                    min_time: float | None = None, max_time: float | None = None,
                    dedup: bool = True) -> np.ndarray:
    lo, hi = FAMILY_PROGRAMS[family]
    ref = json.loads(Path(ref_path).read_text(encoding="utf-8"))
    ref["audio_offset_seconds"] = offset
    conv = tick_to_seconds(ref)
    rows = sorted(
        (conv(n["tick"]), conv(n["tick"] + n["length"]), n["key"])
        for t in ref["tracks"]
        if not t["isPercussion"] and lo <= t["program"] <= hi
        for n in t["notes"]
    )
    if dedup:
        out = []
        for row in rows:
            if not any(abs(row[0] - prev[0]) < 0.03 and row[2] == prev[2] for prev in out[-12:]):
                out.append(row)
        rows = out
    arr = np.array(rows, dtype=float).reshape(-1, 3)
    if min_time is not None:
        arr = arr[arr[:, 0] >= min_time]
    if max_time is not None:
        arr = arr[arr[:, 0] < max_time]
    return arr


def load_est_notes(run_dir: str | Path, family: str, source: str = "final",
                   min_time: float | None = None, max_time: float | None = None) -> tuple[np.ndarray, np.ndarray]:
    run = Path(run_dir)
    if source == "score":
        score = json.loads((run / "score.json").read_text(encoding="utf-8"))
        notes = [n for t in score["tracks"] if t["family"] == family for n in t["notes"]]
    else:
        path = run / "notes" / f"final_{family}.json"
        notes = json.loads(path.read_text(encoding="utf-8")) if path.exists() else []
    if min_time is not None:
        notes = [n for n in notes if n["onset"] >= min_time]
    if max_time is not None:
        notes = [n for n in notes if n["onset"] < max_time]
    arr = np.array(
        [(n["onset"], max(n["offset"], n["onset"] + 0.05), n["pitch"]) for n in notes],
        dtype=float,
    ).reshape(-1, 3)
    conf = np.array([float(n.get("confidence", n.get("conf", 1.0))) for n in notes], dtype=float)
    return arr, conf


def match_and_score(ref: np.ndarray, est: np.ndarray, conf: np.ndarray,
                    tol: float = 0.05, include_drop_curve: bool = True) -> tuple[dict, np.ndarray]:
    n_ref, n_est = len(ref), len(est)
    if n_ref == 0 or n_est == 0:
        return {"n_ref": n_ref, "n_est": n_est, "tp": 0, "p": 0.0, "r": 0.0, "f": 0.0}, np.zeros(n_est, bool)
    ri = np.c_[ref[:, 0], np.maximum(ref[:, 1], ref[:, 0] + 0.1)]
    ei = np.c_[est[:, 0], np.maximum(est[:, 1], est[:, 0] + 0.05)]
    matched = mir_eval.transcription.match_notes(
        ri, mir_eval.util.midi_to_hz(ref[:, 2]),
        ei, mir_eval.util.midi_to_hz(est[:, 2]),
        onset_tolerance=tol, offset_ratio=None,
    )
    ok = np.zeros(n_est, bool)
    if matched:
        ok[[e_idx for _, e_idx in matched]] = True
    tp = int(len(matched))
    p = tp / n_est
    r = tp / n_ref
    f = (2 * p * r / (p + r)) if (p + r) > 0 else 0.0
    auc = float(roc_auc_score(ok, conf)) if len(np.unique(ok)) == 2 else None
    low = conf < 0.5
    bins = []
    for label, lo, hi in CONF_BINS:
        mask = (conf >= lo) & (conf < hi)
        cnt = int(mask.sum())
        bins.append({
            "bin": label,
            "count": cnt,
            "acc": round(float(ok[mask].mean()), 4) if cnt else None,
        })
    drop_curve = []
    best_drop = {"threshold": 0.0, "f": round(f, 4), "delta_f": 0.0}
    for thr in (DROP_THRESHOLDS if include_drop_curve else []):
        keep = conf >= thr
        if keep.sum() == 0:
            f_t, p_t, r_t, tp_t = 0.0, 0.0, 0.0, 0
        elif thr == 0.0:
            f_t, p_t, r_t, tp_t = f, p, r, tp
        else:
            m_t = mir_eval.transcription.match_notes(
                ri, mir_eval.util.midi_to_hz(ref[:, 2]),
                ei[keep], mir_eval.util.midi_to_hz(est[keep, 2]),
                onset_tolerance=tol, offset_ratio=None,
            )
            tp_t = len(m_t)
            p_t = tp_t / int(keep.sum())
            r_t = tp_t / n_ref
            f_t = (2 * p_t * r_t / (p_t + r_t)) if (p_t + r_t) > 0 else 0.0
        entry = {"threshold": thr, "kept": int(keep.sum()), "p": round(p_t, 4), "r": round(r_t, 4), "f": round(f_t, 4)}
        drop_curve.append(entry)
        if f_t > best_drop["f"]:
            best_drop = {"threshold": thr, "f": round(f_t, 4), "delta_f": round(f_t - f, 4)}
    summary = {
        "n_ref": n_ref,
        "n_est": n_est,
        "tp": tp,
        "p": round(p, 4),
        "r": round(r, 4),
        "f": round(f, 4),
        "auc": round(auc, 4) if auc is not None else None,
        "low_share": round(float(low.mean()), 4),
        "acc_low": round(float(ok[low].mean()), 4) if low.any() else None,
        "acc_high": round(float(ok[~low].mean()), 4) if (~low).any() else None,
        "bins": bins,
        "drop_curve": drop_curve,
        "best_drop": best_drop,
    }
    return summary, ok


def pool_summaries(items: list[tuple[np.ndarray, np.ndarray, np.ndarray, np.ndarray]],
                   include_drop_curve: bool = True) -> dict:
    total_ref = sum(len(r) for r, _, _, _ in items)
    total_est = sum(len(e) for _, e, _, _ in items)
    all_ok = np.concatenate([ok for _, _, _, ok in items]) if items else np.zeros(0, bool)
    all_conf = np.concatenate([c for _, _, c, _ in items]) if items else np.zeros(0, float)
    tp = int(all_ok.sum())
    p = tp / total_est if total_est else 0.0
    r = tp / total_ref if total_ref else 0.0
    f = (2 * p * r / (p + r)) if (p + r) > 0 else 0.0
    auc = float(roc_auc_score(all_ok, all_conf)) if len(np.unique(all_ok)) == 2 else None
    low = all_conf < 0.5
    bins = []
    for label, lo, hi in CONF_BINS:
        mask = (all_conf >= lo) & (all_conf < hi)
        cnt = int(mask.sum())
        bins.append({"bin": label, "count": cnt, "acc": round(float(all_ok[mask].mean()), 4) if cnt else None})
    # Re-match per song for drop curve
    drop_curve = []
    best_drop = {"threshold": 0.0, "f": round(f, 4), "delta_f": 0.0}
    for thr in (DROP_THRESHOLDS if include_drop_curve else []):
        tp_sum, est_sum = 0, 0
        for ref, est, conf, ok in items:
            if thr == 0.0:
                tp_sum += int(ok.sum())
                est_sum += len(est)
                continue
            keep = conf >= thr
            est_sum += int(keep.sum())
            if keep.sum() == 0 or len(ref) == 0:
                continue
            ri = np.c_[ref[:, 0], np.maximum(ref[:, 1], ref[:, 0] + 0.1)]
            ei = np.c_[est[keep, 0], np.maximum(est[keep, 1], est[keep, 0] + 0.05)]
            m = mir_eval.transcription.match_notes(
                ri, mir_eval.util.midi_to_hz(ref[:, 2]),
                ei, mir_eval.util.midi_to_hz(est[keep, 2]),
                onset_tolerance=0.05, offset_ratio=None,
            )
            tp_sum += len(m)
        p_t = tp_sum / est_sum if est_sum else 0.0
        r_t = tp_sum / total_ref if total_ref else 0.0
        f_t = (2 * p_t * r_t / (p_t + r_t)) if (p_t + r_t) > 0 else 0.0
        drop_curve.append({"threshold": thr, "kept": est_sum, "p": round(p_t, 4), "r": round(r_t, 4), "f": round(f_t, 4)})
        if f_t > best_drop["f"]:
            best_drop = {"threshold": thr, "f": round(f_t, 4), "delta_f": round(f_t - f, 4)}
    return {
        "n_ref": total_ref,
        "n_est": total_est,
        "tp": tp,
        "p": round(p, 4),
        "r": round(r, 4),
        "f": round(f, 4),
        "auc": round(auc, 4) if auc is not None else None,
        "low_share": round(float(low.mean()), 4) if len(all_conf) else None,
        "acc_low": round(float(all_ok[low].mean()), 4) if low.any() else None,
        "acc_high": round(float(all_ok[~low].mean()), 4) if (~low).any() else None,
        "bins": bins,
        "drop_curve": drop_curve,
        "best_drop": best_drop,
    }


def main() -> None:
    ap = argparse.ArgumentParser()
    ap.add_argument("ref")
    ap.add_argument("run")
    ap.add_argument("family")
    ap.add_argument("offset", nargs="?", type=float, default=0.0)
    ap.add_argument("--source", choices=["final", "score"], default="final")
    ap.add_argument("--min-time", type=float, default=None)
    ap.add_argument("--max-time", type=float, default=None)
    ap.add_argument("--segments", action="store_true")
    args = ap.parse_args()
    ref = load_ref_family(args.ref, args.family, args.offset, args.min_time, args.max_time)
    est, conf = load_est_notes(args.run, args.family, args.source, args.min_time, args.max_time)
    summary, _ = match_and_score(ref, est, conf)
    summary["family"] = args.family
    summary["source"] = args.source
    if args.segments:
        segs, warns = segmented_offset_check(ref, est)
        summary["segments"] = segs
        summary["alignment_warnings"] = warns
    print(json.dumps(summary, indent=2))


if __name__ == "__main__":
    main()
