"""Dettato standalone evaluation (Q2) and runtime/VRAM/weight cost benchmark (Q4).

Runs Dettato (kobimusic/dettato transcriber + kobimusic/dettato-evidence repairer; grouper and drums
skipped) on stems/guitar.wav (and optionally full mixes from manifest.json) for the four benchmark
songs, saves note JSONs to .cache/eval-dettato/outputs/, and scores against Guitar Pro references.

Usage:
    .cache/eval-dettato/venv/Scripts/python.exe tools/benchmarks/dettato_eval.py --run-gpu --include-mix --score
    .cache/eval-dettato/venv/Scripts/python.exe tools/benchmarks/dettato_eval.py --run-cpu --cpu-song songiam
"""

from __future__ import annotations

import argparse
import gc
import json
import os
import shutil
import time
from pathlib import Path
from typing import Any

import numpy as np

from consensus_ablation import (
    SONGS,
    best_drop_curve,
    binned_correctness,
    load_notes_json,
    load_ref_guitar,
    match_vs_ref,
    prf_from_counts,
    roc_auc,
    slice_window_notes,
    slice_window_ref,
)

CACHE_ROOT = Path(".cache/eval-dettato")
WEIGHTS_DIR = CACHE_ROOT / "weights"
HF_CACHE_DIR = CACHE_ROOT / "hf-cache"
OUTPUTS_DIR = CACHE_ROOT / "outputs"

REPOS = {
    "dettato": "kobimusic/dettato",
    "dettato-evidence": "kobimusic/dettato-evidence",
}


def ensure_weights(weights_dir: Path = WEIGHTS_DIR, hf_cache: Path = HF_CACHE_DIR) -> dict[str, Any]:
    """Ensure transcriber + evidence weights live under .cache/eval-dettato/weights and set DETTATO_WEIGHTS."""
    weights_dir = weights_dir.resolve()
    hf_cache = hf_cache.resolve()
    weights_dir.mkdir(parents=True, exist_ok=True)
    hf_cache.mkdir(parents=True, exist_ok=True)
    os.environ["HF_HOME"] = str(hf_cache)
    os.environ["HUGGINGFACE_HUB_CACHE"] = str(hf_cache / "hub")

    from huggingface_hub import hf_hub_download

    sizes: dict[str, Any] = {}
    for folder, repo_id in REPOS.items():
        stage_dir = weights_dir / folder
        stage_dir.mkdir(parents=True, exist_ok=True)
        stage_sizes = {}
        for fname in ("config.json", "model.safetensors"):
            dest = stage_dir / fname
            if not dest.exists():
                cached = Path(hf_hub_download(repo_id=repo_id, filename=fname))
                shutil.copy2(cached, dest)
            stage_sizes[fname] = dest.stat().st_size
        sizes[folder] = stage_sizes

    os.environ["DETTATO_WEIGHTS"] = str(weights_dir)
    return sizes


def serialize_transcriber_notes(res: dict[str, np.ndarray]) -> list[dict[str, Any]]:
    notes = []
    for on, off, pitch, conf, slot in zip(
        res["onset"], res["offset"], res["pitch"], res["conf"], res["slot"]
    ):
        notes.append({
            "onset": round(float(on), 4),
            "offset": round(max(float(off), float(on) + 0.01), 4),
            "pitch": int(pitch),
            "conf": round(float(conf), 6),
            "slot": int(slot),
            "sources": ["dettato_transcriber"],
            "flags": [],
        })
    return notes


def serialize_evidence_notes(rep: dict[str, np.ndarray]) -> list[dict[str, Any]]:
    notes = []
    for on, off, pitch, inserted, score in zip(
        rep["onset"], rep["offset"], rep["pitch"], rep["inserted"], rep["score"]
    ):
        notes.append({
            "onset": round(float(on), 4),
            "offset": round(max(float(off), float(on) + 0.01), 4),
            "pitch": int(pitch),
            "conf": round(float(score), 6),
            "inserted": bool(inserted),
            "sources": ["dettato_evidence"],
            "flags": ["inserted"] if bool(inserted) else [],
        })
    return notes


def run_single_audio(
    transcriber,
    repairer,
    audio_path: Path,
    device: str,
    batch: int = 2,
    buf_device: str | None = "cpu",
    max_seconds: float | None = None,
) -> tuple[list[dict[str, Any]], list[dict[str, Any]], dict[str, Any]]:
    import torch
    from dettato import audio as det_audio
    from dettato.grouper import retune

    t_load0 = time.perf_counter()
    loaded = det_audio.load(str(audio_path))
    x16 = loaded.at(16000)
    if max_seconds is not None and max_seconds > 0:
        x16 = x16[: int(round(max_seconds * 16000))]
    audio_sec = len(x16) / 16000.0
    t_load = time.perf_counter() - t_load0

    delta, strength, shift, ratio = retune.ratio(x16)
    y16 = retune.resample(x16, ratio) if shift else x16

    if device.startswith("cuda"):
        torch.cuda.empty_cache()
        torch.cuda.reset_peak_memory_stats()
        torch.cuda.synchronize()

    t0 = time.perf_counter()
    maps, bufs = transcriber.run(
        y16,
        hop_frac=0.25,
        batch=batch,
        taps=("hidden",),
        buf_device=buf_device if device.startswith("cuda") else None,
    )
    if device.startswith("cuda"):
        torch.cuda.synchronize()
    t_trans = time.perf_counter() - t0

    t1 = time.perf_counter()
    rep, res, rinfo = repairer.from_run(transcriber, maps, bufs.pop("hidden"))
    if device.startswith("cuda"):
        torch.cuda.synchronize()
    t_ev = time.perf_counter() - t1

    if ratio != 1.0:
        rep = {**rep, "onset": rep["onset"] * ratio, "offset": rep["offset"] * ratio}
        res = {**res, "onset": res["onset"] * ratio, "offset": res["offset"] * ratio}

    peak_alloc_mb = None
    peak_res_mb = None
    if device.startswith("cuda"):
        peak_alloc_mb = round(torch.cuda.max_memory_allocated() / (1024 * 1024), 1)
        peak_res_mb = round(torch.cuda.max_memory_reserved() / (1024 * 1024), 1)

    del maps, bufs
    gc.collect()
    if device.startswith("cuda"):
        torch.cuda.empty_cache()

    meta = {
        "audio_path": str(audio_path),
        "audio_seconds": round(audio_sec, 2),
        "device": device,
        "batch": batch,
        "buf_device": buf_device,
        "retune": {
            "delta_cents": round(float(delta), 3),
            "strength": round(float(strength), 4),
            "shift": bool(shift),
            "ratio": round(float(ratio), 6),
        },
        "load_s": round(t_load, 2),
        "transcriber_s": round(t_trans, 2),
        "evidence_s": round(t_ev, 2),
        "total_infer_s": round(t_trans + t_ev, 2),
        "rtf_infer": round((t_trans + t_ev) / max(audio_sec, 1e-6), 4),
        "peak_vram_alloc_mb": peak_alloc_mb,
        "peak_vram_reserved_mb": peak_res_mb,
        "repairer_info": rinfo,
    }
    return serialize_transcriber_notes(res), serialize_evidence_notes(rep), meta


def run_gpu_suite(include_mix: bool, batch: int, outputs_dir: Path, force: bool = False) -> dict[str, Any]:
    import torch
    from dettato.evidence import EvidenceRepairer
    from dettato.transcriber import Transcriber

    sizes = ensure_weights()
    outputs_dir.mkdir(parents=True, exist_ok=True)
    device = "cuda" if torch.cuda.is_available() else "cpu"
    print(f"Loading Dettato Transcriber + EvidenceRepairer on {device}...")
    t_init = time.perf_counter()
    transcriber = Transcriber.from_pretrained(device)
    repairer = EvidenceRepairer.from_pretrained(device)
    if device == "cuda":
        torch.cuda.synchronize()
    init_s = round(time.perf_counter() - t_init, 2)
    print(f"Loaded in {init_s} s.")

    runs: dict[str, Any] = {}
    targets = [("guitar", lambda s: Path(s["dir"]) / "stems" / "guitar.wav")]
    if include_mix:
        targets.append(("mix", lambda s: Path(json.loads((Path(s["dir"]) / "manifest.json").read_text("utf-8"))["audio"]["path"])))

    for kind, path_fn in targets:
        for song in SONGS:
            sid = song["id"]
            audio_path = path_fn(song)
            out_t = outputs_dir / f"{sid}_{kind}_transcriber.json"
            out_e = outputs_dir / f"{sid}_{kind}_evidence.json"
            out_m = outputs_dir / f"{sid}_{kind}_meta.json"
            if not force and out_t.exists() and out_e.exists() and out_m.exists():
                print(f"[skip cached] {sid} {kind}")
                runs[f"{sid}_{kind}"] = json.loads(out_m.read_text("utf-8"))
                continue
            print(f"[gpu] Running {sid} ({kind}): {audio_path} ...")
            t_notes, e_notes, meta = run_single_audio(
                transcriber, repairer, audio_path, device=device, batch=batch, buf_device="cpu"
            )
            out_t.write_text(json.dumps(t_notes, indent=1), encoding="utf-8")
            out_e.write_text(json.dumps(e_notes, indent=1), encoding="utf-8")
            out_m.write_text(json.dumps(meta, indent=2), encoding="utf-8")
            runs[f"{sid}_{kind}"] = meta
            print(
                f"  done {sid}_{kind}: trans={meta['transcriber_s']}s, ev={meta['evidence_s']}s, "
                f"total={meta['total_infer_s']}s (RTF={meta['rtf_infer']}), "
                f"VRAM alloc={meta['peak_vram_alloc_mb']}MB / res={meta['peak_vram_reserved_mb']}MB, "
                f"notes={len(t_notes)} -> {len(e_notes)}"
            )

    summary = {"weight_sizes": sizes, "init_s": init_s, "runs": runs}
    (outputs_dir / "gpu_bench.json").write_text(json.dumps(summary, indent=2), encoding="utf-8")
    return summary


def run_cpu_benchmark(song_id: str, max_seconds: float | None, batch: int, outputs_dir: Path) -> dict[str, Any]:
    from dettato.evidence import EvidenceRepairer
    from dettato.transcriber import Transcriber

    ensure_weights()
    outputs_dir.mkdir(parents=True, exist_ok=True)
    song = next(s for s in SONGS if s["id"] == song_id)
    audio_path = Path(song["dir"]) / "stems" / "guitar.wav"
    print(f"[cpu] Loading Dettato on CPU for {song_id} (max_seconds={max_seconds})...")
    t_init = time.perf_counter()
    transcriber = Transcriber.from_pretrained("cpu")
    repairer = EvidenceRepairer.from_pretrained("cpu")
    init_s = round(time.perf_counter() - t_init, 2)
    t_notes, e_notes, meta = run_single_audio(
        transcriber, repairer, audio_path, device="cpu", batch=batch, buf_device=None, max_seconds=max_seconds
    )
    meta["init_s"] = init_s
    meta["n_transcriber_notes"] = len(t_notes)
    meta["n_evidence_notes"] = len(e_notes)
    tag = f"{int(max_seconds)}s" if max_seconds else "full"
    out_path = outputs_dir / f"cpu_bench_{song_id}_{tag}.json"
    out_path.write_text(json.dumps(meta, indent=2), encoding="utf-8")
    print(
        f"[cpu] done {song_id} ({tag}, {meta['audio_seconds']}s): trans={meta['transcriber_s']}s, "
        f"ev={meta['evidence_s']}s, total={meta['total_infer_s']}s (RTF={meta['rtf_infer']})"
    )
    return meta


def score_variant(variant_name: str, notes_loader) -> dict[str, Any]:
    per_song: dict[str, Any] = {}
    tp_sum = est_sum = ref_sum = 0
    all_scores: list[float] = []
    all_labels: list[bool] = []
    drop_items = []
    neo_30_90 = None

    for song in SONGS:
        sid = song["id"]
        ref = load_ref_guitar(Path(song["ref"]), song["offset"])
        est = notes_loader(song)
        corr, metrics = match_vs_ref(ref, est)
        scores = np.array([n["conf"] for n in est], dtype=float)
        tp_sum += metrics["tp"]
        est_sum += metrics["n_est"]
        ref_sum += metrics["n_ref"]
        all_scores.extend(scores.tolist())
        all_labels.extend(corr.tolist())
        drop_items.append((ref, est, scores))

        per_song[sid] = {
            "name": song["name"],
            "metrics": metrics,
            "auc": roc_auc(scores, corr),
            "bins": binned_correctness(scores, corr),
        }
        if sid == "neo":
            ref_w = slice_window_ref(ref, (30.0, 90.0))
            est_w = slice_window_notes(est, (30.0, 90.0))
            _, mw = match_vs_ref(ref_w, est_w)
            neo_30_90 = mw

    pooled_scores = np.array(all_scores, dtype=float)
    pooled_labels = np.array(all_labels, dtype=bool)
    return {
        "variant": variant_name,
        "per_song": per_song,
        "neo_30_90": neo_30_90,
        "pooled": {
            "metrics": prf_from_counts(tp_sum, est_sum, ref_sum),
            "auc": roc_auc(pooled_scores, pooled_labels),
            "bins": binned_correctness(pooled_scores, pooled_labels),
            "best_drop": best_drop_curve(drop_items),
        },
    }


def score_all(outputs_dir: Path) -> dict[str, Any]:
    results: dict[str, Any] = {}
    results["muscriptor_raw"] = score_variant(
        "muscriptor_raw",
        lambda s: load_notes_json(Path(s["dir"]) / "notes" / "raw_muscriptor_medium_guitar.json"),
    )
    for variant in ("guitar_transcriber", "guitar_evidence", "mix_transcriber", "mix_evidence"):
        sample = outputs_dir / f"{SONGS[0]['id']}_{variant}.json"
        if not sample.exists():
            continue
        results[variant] = score_variant(
            variant,
            lambda s, v=variant: load_notes_json(outputs_dir / f"{s['id']}_{v}.json"),
        )

    out_path = outputs_dir / "q2_dettato_scores.json"
    out_path.write_text(json.dumps(results, indent=2), encoding="utf-8")

    print("\n=== Q2 Standalone F1 Summary ===")
    for name, res in results.items():
        ps = res["per_song"]
        nw = res["neo_30_90"]
        pm = res["pooled"]["metrics"]
        auc = res["pooled"]["auc"]
        bd = res["pooled"]["best_drop"]["best"]
        auc_str = f"{auc:.4f}" if auc is not None else "n/a"
        print(
            f"  {name:20s} | Neo={ps['neo']['metrics']['f']:.4f} (30-90={nw['f']:.4f}) "
            f"| Ring={ps['ringing']['metrics']['f']:.4f} | Sing={ps['singalive']['metrics']['f']:.4f} "
            f"| Song={ps['songiam']['metrics']['f']:.4f} | POOL={pm['f']:.4f} (P={pm['p']:.3f},R={pm['r']:.3f}) "
            f"| AUC={auc_str} | BestDrop={bd['f']:.4f}@t={bd['threshold']:.2f}"
        )
    return results


def main() -> None:
    parser = argparse.ArgumentParser()
    parser.add_argument("--run-gpu", action="store_true")
    parser.add_argument("--include-mix", action="store_true")
    parser.add_argument("--force", action="store_true")
    parser.add_argument("--batch", type=int, default=2)
    parser.add_argument("--run-cpu", action="store_true")
    parser.add_argument("--cpu-song", default="songiam")
    parser.add_argument("--cpu-seconds", type=float, default=None)
    parser.add_argument("--score", action="store_true")
    parser.add_argument("--outputs-dir", type=Path, default=OUTPUTS_DIR)
    args = parser.parse_args()

    if args.run_gpu:
        run_gpu_suite(include_mix=args.include_mix, batch=args.batch, outputs_dir=args.outputs_dir, force=args.force)
    if args.run_cpu:
        run_cpu_benchmark(song_id=args.cpu_song, max_seconds=args.cpu_seconds, batch=args.batch, outputs_dir=args.outputs_dir)
    if args.score:
        score_all(args.outputs_dir)


if __name__ == "__main__":
    main()
