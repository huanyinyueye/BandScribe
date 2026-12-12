"""Phase 2: Extract <= 8 Dettato probability-map features and run strong L2 logistic LOSO CV."""

from __future__ import annotations

import json
import struct
import sys
from pathlib import Path

import numpy as np
from sklearn.linear_model import LogisticRegression
from sklearn.metrics import roc_auc_score
from sklearn.preprocessing import StandardScaler

sys.path.insert(0, str(Path(__file__).resolve().parent))
from score_family import load_ref_family, match_and_score, pool_summaries  # noqa: E402

ALIGN_PATH = Path("tools/benchmarks/reference_alignment.json")
CLEAN_SONGS = ["neo", "ringing", "singalive"]
MAP_DIR = Path(".cache/eval-d/maps")
RUN_DIR = Path(".cache/eval-d/runs/p1")

FEATURE_NAMES = [
    "onset_peak",
    "frame_mean",
    "octave_contrast",
    "semitone_contrast",
    "muscriptor_votes",
    "matched_dettato",
    "polyphony",
    "duration",
]


def load_dettato_maps(path: Path) -> tuple[np.ndarray, int, float]:
    raw = path.read_bytes()
    channels, total_frames, keys, first_pitch, hop = struct.unpack_from("<4if", raw, 0)
    data = np.frombuffer(raw, dtype="<f4", offset=20).reshape(channels, total_frames, keys)
    return data, first_pitch, float(hop)


def parse_votes(note: dict) -> float:
    flags = note.get("flags") or []
    for fl in flags:
        if fl.startswith("pitch-votes:"):
            try:
                return float(int(fl.split(":", 1)[1]))
            except ValueError:
                pass
    if "dettato-only" in flags:
        return 0.0
    sources = note.get("sources") or []
    return 3.0 if "muscriptor_medium" in sources else 0.0


def extract_features(notes: list[dict], maps: np.ndarray, first_pitch: int, hop: float,
                     contrast_mode: str = "frame_onset") -> np.ndarray:
    _, total_frames, keys = maps.shape
    on_plane = np.maximum(maps[0], maps[3])
    fr_plane = np.maximum(maps[1], maps[4])

    onsets = np.array([float(n["onset"]) for n in notes], dtype=float)
    X = np.zeros((len(notes), len(FEATURE_NAMES)), dtype=float)

    for i, n in enumerate(notes):
        onset = float(n["onset"])
        offset = max(float(n["offset"]), onset + 0.02)
        pitch = int(n["pitch"])
        key = pitch - first_pitch
        f0 = int(np.clip(round(onset / hop), 0, total_frames - 1))
        f1 = int(np.clip(round(offset / hop), f0 + 1, total_frames))
        on_lo = max(0, f0 - 2)
        on_hi = min(total_frames, f0 + 3)

        if 0 <= key < keys:
            onset_peak = float(on_plane[on_lo:on_hi, key].max())
            frame_mean = float(fr_plane[f0:f1, key].mean())
        else:
            onset_peak = 0.0
            frame_mean = 0.0

        def neighbor_max(plane: np.ndarray, lo: int, hi: int, offsets: tuple[int, ...], use_mean: bool) -> float:
            vals = []
            for d in offsets:
                nk = key + d
                if 0 <= nk < keys:
                    seg = plane[lo:hi, nk]
                    vals.append(float(seg.mean() if use_mean else seg.max()))
            return max(vals) if vals else 0.0

        if contrast_mode == "frame_only":
            oct_c = neighbor_max(fr_plane, f0, f1, (-12, 12), True) - frame_mean
            semi_c = neighbor_max(fr_plane, f0, f1, (-1, 1), True) - frame_mean
        elif contrast_mode == "onset_only":
            oct_c = neighbor_max(on_plane, on_lo, on_hi, (-12, 12), False) - onset_peak
            semi_c = neighbor_max(on_plane, on_lo, on_hi, (-1, 1), False) - onset_peak
        else:  # frame_onset: octave on sustained frame, semitone on onset peak
            oct_c = neighbor_max(fr_plane, f0, f1, (-12, 12), True) - frame_mean
            semi_c = neighbor_max(on_plane, on_lo, on_hi, (-1, 1), False) - onset_peak

        votes = parse_votes(n)
        sources = n.get("sources") or []
        matched_det = 1.0 if ("dettato" in sources and "muscriptor_medium" in sources) else 0.0

        lo_idx = int(np.searchsorted(onsets, onset - 0.05, side="left"))
        hi_idx = int(np.searchsorted(onsets, onset + 0.05, side="right"))
        poly = float(hi_idx - lo_idx)
        dur = min(offset - onset, 4.0)

        X[i] = [onset_peak, frame_mean, oct_c, semi_c, votes, matched_det, poly, dur]
    return X


def run_loso(dataset: dict[str, dict], C_values: list[float], contrast_mode: str) -> dict:
    results = {}
    for C in C_values:
        oof_items = []
        per_song = {}
        for held in CLEAN_SONGS:
            X_tr = np.vstack([dataset[s]["X"][contrast_mode] for s in CLEAN_SONGS if s != held])
            y_tr = np.concatenate([dataset[s]["y"] for s in CLEAN_SONGS if s != held]).astype(int)
            X_te = dataset[held]["X"][contrast_mode]
            y_te = dataset[held]["y"].astype(int)

            scaler = StandardScaler()
            X_tr_s = scaler.fit_transform(X_tr)
            X_te_s = scaler.transform(X_te)
            clf = LogisticRegression(C=C, penalty="l2", solver="lbfgs", max_iter=1000)
            clf.fit(X_tr_s, y_tr)
            probs = clf.predict_proba(X_te_s)[:, 1]

            summary, _ = match_and_score(dataset[held]["ref"], dataset[held]["est"], probs, include_drop_curve=True)
            per_song[held] = summary
            oof_items.append((dataset[held]["ref"], dataset[held]["est"], probs, dataset[held]["y"]))

        pooled = pool_summaries(oof_items, include_drop_curve=True)
        results[str(C)] = {"pooled": pooled, "per_song": per_song}
    return results


def main() -> None:
    align = json.loads(ALIGN_PATH.read_text(encoding="utf-8"))["songs"]
    dataset: dict[str, dict] = {}
    p1_items = []

    for song in CLEAN_SONGS:
        cfg = align[song]
        ref = load_ref_family(cfg["reference"], "guitar", cfg["audio_offset_seconds"], None, cfg["max_time"])
        all_notes = json.loads((RUN_DIR / song / "notes" / "final_guitar.json").read_text(encoding="utf-8"))
        if cfg["max_time"] is not None:
            notes = [n for n in all_notes if n["onset"] < cfg["max_time"]]
        else:
            notes = all_notes
        est = np.array(
            [(n["onset"], max(n["offset"], n["onset"] + 0.05), n["pitch"]) for n in notes],
            dtype=float,
        ).reshape(-1, 3)
        conf = np.array([float(n.get("confidence", n.get("conf", 1.0))) for n in notes], dtype=float)
        p1_summary, ok = match_and_score(ref, est, conf, include_drop_curve=True)
        p1_items.append((ref, est, conf, ok))

        maps, first_pitch, hop = load_dettato_maps(MAP_DIR / f"{song}_guitar.bin")
        feats = {}
        for mode in ("frame_only", "onset_only", "frame_onset"):
            feats[mode] = extract_features(notes, maps, first_pitch, hop, contrast_mode=mode)
        dataset[song] = {"ref": ref, "est": est, "conf": conf, "y": ok, "X": feats, "p1": p1_summary}

    p1_pooled = pool_summaries(p1_items, include_drop_curve=True)
    print("=== Phase 1 Current Confidence (Real-CLI Clean Set) ===")
    print(
        f"  POOLED: F1={p1_pooled['f']:.4f} AUC={p1_pooled['auc']:.4f} "
        f"low(<0.5)={p1_pooled['low_share']:.3f} (acc={p1_pooled['acc_low']:.4f}) "
        f"high(>=0.5) acc={p1_pooled['acc_high']:.4f} best_drop={p1_pooled['best_drop']}"
    )
    for s in CLEAN_SONGS:
        sp = dataset[s]["p1"]
        print(f"  {s:10s}: AUC={sp['auc']:.4f} low={sp['low_share']:.3f}({sp['acc_low']}) high={sp['acc_high']} best_drop={sp['best_drop']}")

    C_values = [0.005, 0.01, 0.02, 0.05, 0.1, 0.2, 0.5, 1.0]
    all_modes = {}
    best_overall = None

    for mode in ("frame_only", "onset_only", "frame_onset"):
        print(f"\n=== Phase 2 LOSO CV (contrast={mode}) ===")
        res = run_loso(dataset, C_values, mode)
        all_modes[mode] = res
        for C in C_values:
            r = res[str(C)]
            p = r["pooled"]
            s_aucs = " ".join(f"{s}={r['per_song'][s]['auc']:.4f}" for s in CLEAN_SONGS)
            strict_05 = next((d for d in p["drop_curve"] if abs(d["threshold"] - 0.5) < 1e-6), {})
            print(
                f"  C={C:5.3f} | pool AUC={p['auc']:.4f} ({p['auc']-p1_pooled['auc']:+.4f}) | "
                f"{s_aucs} | low={p['low_share']:.3f}({p['acc_low']}) strict@0.5 F1={strict_05.get('f')} "
                f"best_drop={p['best_drop']['threshold']}->{p['best_drop']['f']}({p['best_drop']['delta_f']:+.4f})"
            )
            if best_overall is None or p["auc"] > best_overall["pooled_auc"]:
                best_overall = {"mode": mode, "C": C, "pooled_auc": p["auc"], "res": r}

    # Fit full clean set on best (mode, C) and export raw-space weights for Go
    bmode, bC = best_overall["mode"], best_overall["C"]
    X_all = np.vstack([dataset[s]["X"][bmode] for s in CLEAN_SONGS])
    y_all = np.concatenate([dataset[s]["y"] for s in CLEAN_SONGS]).astype(int)
    scaler = StandardScaler()
    X_all_s = scaler.fit_transform(X_all)
    clf = LogisticRegression(C=bC, penalty="l2", solver="lbfgs", max_iter=1000)
    clf.fit(X_all_s, y_all)
    w_raw = clf.coef_[0] / scaler.scale_
    b_raw = float(clf.intercept_[0] - np.sum(clf.coef_[0] * scaler.mean_ / scaler.scale_))

    # Also single-feature AUCs on pooled clean set to show feature contributions
    single_aucs = {}
    for j, fname in enumerate(FEATURE_NAMES):
        a = float(roc_auc_score(y_all, X_all[:, j]))
        single_aucs[fname] = round(a, 4)

    print(f"\n=== Best LOSO Model: mode={bmode}, C={bC}, pooled OOF AUC={best_overall['pooled_auc']:.4f} (vs P1 {p1_pooled['auc']:.4f}, delta={best_overall['pooled_auc']-p1_pooled['auc']:+.4f}) ===")
    print("Single-feature pooled AUCs:", single_aucs)
    print("Full-fit raw coefficients:")
    print(f"  intercept = {b_raw:.6f}")
    for fname, w_s, w_r in zip(FEATURE_NAMES, clf.coef_[0], w_raw):
        print(f"  {fname:18s}: w_std={w_s:+.4f}  w_raw={w_r:+.6f}")

    out = {
        "phase1_clean_pooled": p1_pooled,
        "phase1_per_song": {s: dataset[s]["p1"] for s in CLEAN_SONGS},
        "loso_by_mode": all_modes,
        "best": {
            "mode": bmode,
            "C": bC,
            "pooled": best_overall["res"]["pooled"],
            "per_song": best_overall["res"]["per_song"],
            "single_feature_aucs": single_aucs,
            "feature_names": FEATURE_NAMES,
            "intercept_raw": b_raw,
            "weights_raw": {f: float(w) for f, w in zip(FEATURE_NAMES, w_raw)},
            "weights_std": {f: float(w) for f, w in zip(FEATURE_NAMES, clf.coef_[0])},
        },
    }
    out_path = Path(".cache/eval-d/phase2_loso_results.json")
    out_path.write_text(json.dumps(out, indent=2), encoding="utf-8")
    print(f"\nSaved {out_path}")


if __name__ == "__main__":
    main()
