"""Compare same-stem real-CLI baseline vs Phase 1+3 runs across all 4 songs."""

from __future__ import annotations

import json
import sys
from pathlib import Path

import numpy as np

sys.path.insert(0, str(Path(__file__).resolve().parent))
from score_family import load_est_notes, load_ref_family, match_and_score, pool_summaries  # noqa: E402

ALIGN_PATH = Path("tools/benchmarks/reference_alignment.json")
RUN_PAIRS = {
    "neo": (".cache/eval-new/neo", ".cache/eval-d/runs/p1/neo"),
    "ringing": (".cache/eval-new/ringing", ".cache/eval-d/runs/p1/ringing"),
    "singalive": (".cache/eval-d/runs/base/singalive", ".cache/eval-d/runs/p1/singalive"),
    "songiam": (".cache/eval-d/runs/base/songiam", ".cache/eval-d/runs/p1/songiam"),
}
RAW_FILES_GUITAR = [
    "raw_muscriptor_medium_guitar.json",
    "raw_muscriptor_medium_guitar_shift+1.json",
    "raw_muscriptor_medium_guitar_shift-1.json",
    "raw_dettato_guitar.json",
]
RAW_FILES_BASS = [
    "raw_muscriptor_medium_bass.json",
    "raw_dettato_bass.json",
]


def count_json(path: Path) -> int | None:
    if not path.exists():
        return None
    return len(json.loads(path.read_text(encoding="utf-8")))


def load_notes_list(path: Path) -> tuple[np.ndarray, np.ndarray, list[dict]]:
    notes = json.loads(path.read_text(encoding="utf-8"))
    arr = np.array(
        [(n["onset"], max(n["offset"], n["onset"] + 0.05), n["pitch"]) for n in notes],
        dtype=float,
    ).reshape(-1, 3)
    conf = np.array([float(n.get("confidence", n.get("conf", 1.0))) for n in notes], dtype=float)
    return arr, conf, notes


def main() -> None:
    align = json.loads(ALIGN_PATH.read_text(encoding="utf-8"))["songs"]
    out: dict = {"parity": {}, "guitar": {}, "guitar_clean_pooled": {}, "neo_30_90": {}, "ringing_bass": {}}
    pooled_items: dict[str, list] = {"base": [], "p1": []}

    print("=== 1. Same-Stem Raw Parity Check ===")
    for song, (base_dir, p1_dir) in RUN_PAIRS.items():
        song_parity = {}
        ok_all = True
        for fname in RAW_FILES_GUITAR + RAW_FILES_BASS:
            c_base = count_json(Path(base_dir) / "notes" / fname)
            c_p1 = count_json(Path(p1_dir) / "notes" / fname)
            same = (c_base == c_p1) and (c_base is not None)
            song_parity[fname] = {"base": c_base, "p1": c_p1, "same": same}
            if not same:
                ok_all = False
        out["parity"][song] = song_parity
        g_b = song_parity["raw_muscriptor_medium_guitar.json"]["base"]
        g_p = song_parity["raw_muscriptor_medium_guitar.json"]["p1"]
        d_b = song_parity["raw_dettato_guitar.json"]["base"]
        d_p = song_parity["raw_dettato_guitar.json"]["p1"]
        print(f"  {song:10s}: parity={'OK' if ok_all else 'MISMATCH'} | muscriptor_guitar={g_b}/{g_p} | dettato_guitar={d_b}/{d_p}")

    print("\n=== 2. Guitar Real-CLI Comparison (final_guitar.json) ===")
    for song, (base_dir, p1_dir) in RUN_PAIRS.items():
        cfg = align[song]
        ref = load_ref_family(cfg["reference"], "guitar", cfg["audio_offset_seconds"], None, cfg["max_time"])
        out["guitar"][song] = {}
        for label, rdir in [("base", base_dir), ("p1", p1_dir)]:
            est, conf = load_est_notes(rdir, "guitar", "final", None, cfg["max_time"])
            summary, ok = match_and_score(ref, est, conf, include_drop_curve=True)
            raw_notes = json.loads((Path(rdir) / "notes" / "final_guitar.json").read_text(encoding="utf-8"))
            if cfg["max_time"] is not None:
                raw_notes = [n for n in raw_notes if n["onset"] < cfg["max_time"]]
            rescued_idx = [i for i, n in enumerate(raw_notes) if "dettato-rescued" in (n.get("flags") or [])]
            detonly_idx = [i for i, n in enumerate(raw_notes) if "dettato-only" in (n.get("flags") or [])]
            summary["rescued_count"] = len(rescued_idx)
            summary["rescued_acc"] = round(float(ok[rescued_idx].mean()), 4) if rescued_idx else None
            summary["dettato_only_count"] = len(detonly_idx)
            summary["dettato_only_acc"] = round(float(ok[detonly_idx].mean()), 4) if detonly_idx else None
            out["guitar"][song][label] = summary
            if cfg["in_clean_set"]:
                pooled_items[label].append((ref, est, conf, ok))
        sb, sp = out["guitar"][song]["base"], out["guitar"][song]["p1"]
        tag = "recall-only" if cfg.get("recall_only") else ("0-225s" if cfg["max_time"] else "whole")
        print(
            f"  {song:10s} ({tag:11s}): "
            f"F1 {sb['f']:.4f} -> {sp['f']:.4f} ({sp['f']-sb['f']:+.4f}) | "
            f"P {sb['p']:.4f}->{sp['p']:.4f} R {sb['r']:.4f}->{sp['r']:.4f} | "
            f"AUC {sb['auc']:.4f}->{sp['auc']:.4f} | "
            f"rescued={sp['rescued_count']}({sp['rescued_acc']}) det-only={sp['dettato_only_count']}({sp['dettato_only_acc']})"
        )

    for label in ("base", "p1"):
        out["guitar_clean_pooled"][label] = pool_summaries(pooled_items[label], include_drop_curve=True)
    pb, pp = out["guitar_clean_pooled"]["base"], out["guitar_clean_pooled"]["p1"]
    print(
        f"  {'CLEAN POOL':10s} (3 songs    ): "
        f"F1 {pb['f']:.4f} -> {pp['f']:.4f} ({pp['f']-pb['f']:+.4f}) | "
        f"P {pb['p']:.4f}->{pp['p']:.4f} R {pb['r']:.4f}->{pp['r']:.4f} | "
        f"AUC {pb['auc']:.4f}->{pp['auc']:.4f} | "
        f"low(<0.5) {pb['low_share']:.3f}({pb['acc_low']:.4f}) -> {pp['low_share']:.3f}({pp['acc_low']:.4f})"
    )

    print("\n=== 3. Neo Guitar 30-90 s ===")
    neo_cfg = align["neo"]
    neo_ref_30_90 = load_ref_family(neo_cfg["reference"], "guitar", neo_cfg["audio_offset_seconds"], 30.0, 90.0)
    for label, rdir in [("base", RUN_PAIRS["neo"][0]), ("p1", RUN_PAIRS["neo"][1])]:
        est, conf = load_est_notes(rdir, "guitar", "final", 30.0, 90.0)
        summary, _ = match_and_score(neo_ref_30_90, est, conf, include_drop_curve=False)
        out["neo_30_90"][label] = summary
    nb, np1 = out["neo_30_90"]["base"], out["neo_30_90"]["p1"]
    print(
        f"  neo 30-90s: F1 {nb['f']:.4f} -> {np1['f']:.4f} ({np1['f']-nb['f']:+.4f}) | "
        f"P {nb['p']:.4f}->{np1['p']:.4f} R {nb['r']:.4f}->{np1['r']:.4f}"
    )

    print("\n=== 4. Ringing Bass (consensus & final) ===")
    bass_ref = load_ref_family("out/reference/ringing.json", "bass", 0.0)
    for stage in ("consensus", "final"):
        out["ringing_bass"][stage] = {}
        for label, rdir in [("base", RUN_PAIRS["ringing"][0]), ("p1", RUN_PAIRS["ringing"][1])]:
            arr, conf, notes = load_notes_list(Path(rdir) / "notes" / f"{stage}_bass.json")
            summary, ok = match_and_score(bass_ref, arr, conf, include_drop_curve=(stage == "final"))
            det_idx = [i for i, n in enumerate(notes) if "dettato-only" in (n.get("flags") or [])]
            summary["dettato_only_count"] = len(det_idx)
            summary["dettato_only_acc"] = round(float(ok[det_idx].mean()), 4) if det_idx else None
            out["ringing_bass"][stage][label] = summary
        bb, bp = out["ringing_bass"][stage]["base"], out["ringing_bass"][stage]["p1"]
        print(
            f"  ringing bass ({stage:9s}): F1 {bb['f']:.4f} -> {bp['f']:.4f} ({bp['f']-bb['f']:+.4f}) | "
            f"P {bb['p']:.4f}->{bp['p']:.4f} R {bb['r']:.4f}->{bp['r']:.4f} | "
            f"AUC {bb['auc']:.4f}->{bp['auc']:.4f} | det-only={bp['dettato_only_count']}({bp['dettato_only_acc']})"
        )

    out_path = Path(".cache/eval-d/phase1_cli_results.json")
    out_path.write_text(json.dumps(out, indent=2), encoding="utf-8")
    print(f"\nSaved {out_path}")


if __name__ == "__main__":
    main()
