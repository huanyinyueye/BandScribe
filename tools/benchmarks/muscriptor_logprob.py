"""Evaluate MuScriptor medium autoregressive token probabilities as per-note confidence.

Usage:
    .cache/eval-muscriptor/venv/Scripts/python.exe tools/benchmarks/muscriptor_logprob.py
    .cache/eval-muscriptor/venv/Scripts/python.exe tools/benchmarks/muscriptor_logprob.py --score-only
    .cache/eval-muscriptor/venv/Scripts/python.exe tools/benchmarks/muscriptor_logprob.py --songs neo ringing
"""

from __future__ import annotations

import argparse
import gc
import json
import math
import sys
import time
from collections import deque
from pathlib import Path
from typing import Any

import mir_eval
import numpy as np
from sklearn.metrics import roc_auc_score

REPO_ROOT = Path(__file__).resolve().parents[2]
sys.path.insert(0, str(Path(__file__).resolve().parent))
import score_vs_gp as svg  # noqa: E402

CACHE_DIR = REPO_ROOT / ".cache" / "eval-muscriptor"

SONGS: dict[str, dict[str, Any]] = {
    "neo": {
        "out_dir": REPO_ROOT / "out" / "neo-guitar-pc",
        "ref_path": REPO_ROOT / "out" / "reference" / "neo.json",
        "audio_offset": 0.172125,
    },
    "ringing": {
        "out_dir": REPO_ROOT / "out" / "ringing-guitar-pc",
        "ref_path": REPO_ROOT / "out" / "reference" / "ringing.json",
        "audio_offset": 0.0,
    },
    "singalive": {
        "out_dir": REPO_ROOT / "out" / "singalive",
        "ref_path": REPO_ROOT / "out" / "reference" / "singalive.json",
        "audio_offset": 0.115,
    },
    "songiam": {
        "out_dir": REPO_ROOT / "out" / "songiam",
        "ref_path": REPO_ROOT / "out" / "reference" / "songiam.json",
        "audio_offset": 0.0,
    },
}

GUITAR_INSTRUMENTS = [
    "acoustic_guitar",
    "clean_electric_guitar",
    "distorted_electric_guitar",
]

ONSET_SHIFT_SEC = 0.03
MATCH_TOL_SEC = 0.05
SANITY_TOL_SEC = 0.02

CONF_BINS = [
    ("<0.3", -1e9, 0.3),
    ("0.3-0.5", 0.3, 0.5),
    ("0.5-0.75", 0.5, 0.75),
    ("0.75-0.9", 0.75, 0.9),
    (">=0.9", 0.9, 1e9),
]

FEATURE_NAMES = [
    "p_pitch",
    "p_pitch_cond",
    "p_pitch_type",
    "p_shift",
    "p_program",
    "p_velocity",
    "p_min",
    "p_geomean",
    "p_pitch_shift_min",
    "p_pitch_shift_geomean",
    "margin_pitch",
    "margin_min",
    "logit_margin_pitch",
    "neg_entropy_pitch",
    "neg_entropy_mean",
]

PROB_FEATURES_FOR_BINS = [
    "p_pitch",
    "p_geomean",
    "p_min",
    "p_pitch_shift_geomean",
    "margin_pitch",
]


def _extract_song_with_model(model: Any, song_name: str, wav_path: Path) -> dict[str, Any]:
    import torch
    import torch.nn.functional as F
    from muscriptor.events import ChunkBoundary, OpenNoteTracker
    from muscriptor.tokenizer.notes import MINIMUM_NOTE_DURATION_SEC
    from muscriptor.transcription_model import (
        _SAMPLE_RATE,
        _SEGMENT_DURATION,
        instrument_group_from_names,
    )

    device = model._device
    tokenizer = model._tokenizer
    vocab = tokenizer._vocab
    eos_id = tokenizer.eos_id
    frame_rate = tokenizer.frame_rate

    type_indices: dict[str, list[int]] = {}
    for idx, ev in enumerate(vocab):
        type_indices.setdefault(ev.type, []).append(idx)
    type_index_tensors = {
        etype: torch.tensor(idxs, device=device, dtype=torch.long)
        for etype, idxs in type_indices.items()
    }

    instrument_group = instrument_group_from_names(GUITAR_INSTRUMENTS)
    forbidden_tokens = torch.tensor(
        tokenizer.forbidden_token_ids(GUITAR_INSTRUMENTS),
        device=device,
        dtype=torch.long,
    )

    wav = model._load_wav(wav_path, None)
    total_samples = wav.shape[-1]
    total_duration = total_samples / _SAMPLE_RATE
    segment_samples = int(_SEGMENT_DURATION * _SAMPLE_RATE)
    num_chunks = math.ceil(total_samples / segment_samples)
    max_gen_len = 2000

    all_conditions = []
    seek_times: list[float] = []
    for chunk_idx in range(num_chunks):
        start = chunk_idx * segment_samples
        chunk = wav[:, start : start + segment_samples]
        if chunk.shape[-1] < segment_samples:
            chunk = F.pad(chunk, (0, segment_samples - chunk.shape[-1]))
        all_conditions.append(model._build_conditions(chunk, instrument_group)[0])
        seek_times.append(chunk_idx * _SEGMENT_DURATION)

    if device.type == "cuda":
        torch.cuda.reset_peak_memory_stats(device)

    lm = model._model
    orig_sample = lm._sample_next_token
    recorded_steps: deque[tuple[int, dict[str, float]]] = deque()

    def instrumented_sample(
        sequence: torch.Tensor,
        cfg_conditions: Any,
        model_state: Any,
        first_step: bool,
        use_sampling: bool = False,
        temp: float = 1.0,
        top_k: int = 0,
        top_p: float = 0.0,
        cfg_coef: float | None = None,
        forbidden_tokens: torch.Tensor | None = None,
    ) -> torch.Tensor:
        logits = lm._compute_logits(
            sequence,
            cfg_conditions,
            model_state,
            first_step,
            cfg_coef,
            forbidden_tokens=forbidden_tokens,
        )
        row_logits = logits[0]
        next_tokens = torch.argmax(logits, dim=-1)
        chosen = int(next_tokens[0].item())

        probs = torch.softmax(row_logits, dim=-1)
        log_probs = torch.log_softmax(row_logits, dim=-1)
        top2_probs, _ = torch.topk(probs, 2)
        top2_logits, _ = torch.topk(row_logits, 2)

        prob = float(probs[chosen].item())
        margin = float((top2_probs[0] - top2_probs[1]).item())
        if math.isfinite(float(top2_logits[1].item())):
            logit_margin = float((top2_logits[0] - top2_logits[1]).item())
        else:
            logit_margin = 50.0

        valid_mask = probs > 0
        entropy = float(-(probs[valid_mask] * log_probs[valid_mask]).sum().item())

        etype = vocab[chosen].type if 0 <= chosen < len(vocab) else "other"
        if etype in type_index_tensors:
            type_mass = float(probs[type_index_tensors[etype]].sum().item())
        else:
            type_mass = prob
        p_within_type = (prob / type_mass) if type_mass > 1e-12 else 0.0

        recorded_steps.append(
            (
                chosen,
                {
                    "prob": prob,
                    "margin": margin,
                    "logit_margin": logit_margin,
                    "entropy": entropy,
                    "type_mass": type_mass,
                    "p_within_type": p_within_type,
                    "p_eos": float(probs[eos_id].item()),
                },
            )
        )
        return next_tokens

    tracker = OpenNoteTracker(vocab, frame_rate)

    # Mirror OpenNoteTracker state to attach exact token stats to each NoteStartEvent.
    open_notes: dict[tuple[int, int], dict[str, Any]] = {}
    finished_notes: list[dict[str, Any]] = []
    next_index = 0
    total_generated_tokens = 0
    total_forced_tokens = 0

    def close_key(key: tuple[int, int], end_time: float) -> None:
        note = open_notes.pop(key, None)
        if note is not None:
            note["raw_end_time"] = end_time
            finished_notes.append(note)

    def close_all(end_time: float) -> None:
        for key in list(open_notes.keys()):
            close_key(key, end_time)

    t0 = time.perf_counter()
    lm._sample_next_token = instrumented_sample
    try:
        for chunk_idx in range(num_chunks):
            seek_time = seek_times[chunk_idx]
            next_seek_time = seek_times[chunk_idx + 1] if chunk_idx + 1 < num_chunks else None
            bnd = ChunkBoundary(seek_time, next_seek_time)

            tracker.feed(bnd)
            prompt = None
            prompt_len = 0
            if chunk_idx > 0:
                prompt_ids = tokenizer.tie_section_token_ids(tracker.open_keys())
                prompt_len = len(prompt_ids)
                prompt = torch.tensor([prompt_ids], device=device, dtype=torch.long)

            recorded_steps.clear()
            chunk_tokens_with_stats: list[tuple[int, dict[str, float] | None]] = []

            for step_idx, step_tensor in enumerate(
                lm.generate(
                    prompt=prompt,
                    conditions=[all_conditions[chunk_idx]],
                    max_gen_len=max_gen_len,
                    use_sampling=False,
                    temp=1.0,
                    cfg_coef=1.0,
                    early_stop_on_token=eos_id,
                    beam_size=1,
                    forbidden_tokens=forbidden_tokens,
                )
            ):
                tok = int(step_tensor[0].item())
                if step_idx < prompt_len:
                    total_forced_tokens += 1
                    stats = None
                else:
                    rec_tok, stats = recorded_steps.popleft()
                    if rec_tok != tok:
                        raise RuntimeError(
                            f"Token mismatch in {song_name} chunk {chunk_idx} step {step_idx}: "
                            f"recorded={rec_tok} yielded={tok}"
                        )
                    total_generated_tokens += 1
                if tok == eos_id:
                    break
                tracker.feed(tok)
                chunk_tokens_with_stats.append((tok, stats))

            # Decode this chunk's token+stats stream using exact OpenNoteTracker rules.
            start_tick = round(seek_time * frame_rate)
            tick_state = start_tick
            program: int | None = None
            velocity: int | None = None
            in_prologue = True
            skip_rest = False
            tie_set: set[tuple[int, int]] = set()

            last_shift_stats: dict[str, float] | None = None
            last_program_stats: dict[str, float] | None = None
            last_velocity_stats: dict[str, float] | None = None
            shift_note_count = 0

            for tok, stats in chunk_tokens_with_stats:
                ev = vocab[tok]
                etype = ev.type

                if in_prologue:
                    if etype == "tie":
                        in_prologue = False
                        velocity = None
                        for key in [k for k in open_notes if k not in tie_set]:
                            close_key(key, seek_time)
                        continue
                    if etype == "shift":
                        in_prologue = False
                        skip_rest = True
                        close_all(seek_time)
                        continue
                    if etype == "program":
                        program = ev.value
                        last_program_stats = stats
                    elif etype == "pitch" and program is not None:
                        tie_set.add((program, ev.value))
                    continue

                if skip_rest:
                    continue

                if etype == "shift":
                    if ev.value > 0:
                        tick_state = start_tick + ev.value
                    last_shift_stats = stats
                    shift_note_count = 0
                elif etype == "program":
                    program = ev.value
                    last_program_stats = stats
                elif etype == "velocity":
                    velocity = ev.value
                    last_velocity_stats = stats
                elif etype == "pitch":
                    if program is None or velocity is None:
                        continue
                    note_time = tick_state / frame_rate
                    if next_seek_time is not None and note_time >= next_seek_time:
                        continue
                    key = (program, ev.value)
                    if key in open_notes:
                        close_key(key, note_time)
                    if velocity > 0:
                        instrument_name = model._instrument_for_program(program)
                        if stats is None:
                            raise RuntimeError(
                                f"Unexpected forced pitch token in body: {song_name} chunk {chunk_idx}"
                            )
                        active_stats = [stats]
                        if last_shift_stats is not None:
                            active_stats.append(last_shift_stats)
                        if last_program_stats is not None:
                            active_stats.append(last_program_stats)
                        if last_velocity_stats is not None:
                            active_stats.append(last_velocity_stats)

                        probs_list = [s["prob"] for s in active_stats]
                        margins_list = [s["margin"] for s in active_stats]
                        entropies_list = [s["entropy"] for s in active_stats]

                        p_pitch = stats["prob"]
                        p_shift = last_shift_stats["prob"] if last_shift_stats is not None else None
                        p_program = (
                            last_program_stats["prob"] if last_program_stats is not None else None
                        )
                        p_velocity = (
                            last_velocity_stats["prob"] if last_velocity_stats is not None else None
                        )

                        ps_list = [p_pitch] + ([p_shift] if p_shift is not None else [])
                        p_geomean = math.exp(
                            sum(math.log(max(p, 1e-12)) for p in probs_list) / len(probs_list)
                        )
                        p_pitch_shift_geomean = math.exp(
                            sum(math.log(max(p, 1e-12)) for p in ps_list) / len(ps_list)
                        )

                        note_rec = {
                            "index": next_index,
                            "chunk_idx": chunk_idx,
                            "program": program,
                            "instrument": instrument_name,
                            "pitch": ev.value,
                            "raw_start_time": note_time,
                            "raw_end_time": None,
                            "has_shift": last_shift_stats is not None,
                            "has_program": last_program_stats is not None,
                            "has_velocity": last_velocity_stats is not None,
                            "shift_is_fresh": shift_note_count == 0,
                            "p_pitch": p_pitch,
                            "p_pitch_cond": stats["p_within_type"],
                            "p_pitch_type": stats["type_mass"],
                            "p_shift": p_shift if p_shift is not None else 1.0,
                            "p_program": p_program if p_program is not None else 1.0,
                            "p_velocity": p_velocity if p_velocity is not None else 1.0,
                            "p_min": min(probs_list),
                            "p_geomean": p_geomean,
                            "p_pitch_shift_min": min(ps_list),
                            "p_pitch_shift_geomean": p_pitch_shift_geomean,
                            "margin_pitch": stats["margin"],
                            "margin_min": min(margins_list),
                            "logit_margin_pitch": stats["logit_margin"],
                            "neg_entropy_pitch": -stats["entropy"],
                            "neg_entropy_mean": -(sum(entropies_list) / len(entropies_list)),
                        }
                        open_notes[key] = note_rec
                        next_index += 1
                        shift_note_count += 1

            if in_prologue:
                close_all(seek_time)

        # End of stream: close any still-open notes with MINIMUM_NOTE_DURATION_SEC.
        for key in list(open_notes.keys()):
            note = open_notes.pop(key)
            note["raw_end_time"] = note["raw_start_time"] + MINIMUM_NOTE_DURATION_SEC
            finished_notes.append(note)
    finally:
        lm._sample_next_token = orig_sample

    if device.type == "cuda":
        torch.cuda.synchronize(device)
        peak_vram_mb = torch.cuda.max_memory_allocated(device) / (1024 * 1024)
    else:
        peak_vram_mb = 0.0

    elapsed_sec = time.perf_counter() - t0

    # Apply pipeline's -30 ms onset/offset shift for guitar notes & filter to guitar family.
    guitar_set = set(GUITAR_INSTRUMENTS)
    notes_out: list[dict[str, Any]] = []
    for note in finished_notes:
        if note["instrument"] not in guitar_set:
            continue
        raw_start = float(note["raw_start_time"])
        raw_end = max(float(note["raw_end_time"]), raw_start)
        onset = max(0.0, raw_start - ONSET_SHIFT_SEC)
        offset = max(onset, raw_end - ONSET_SHIFT_SEC)
        note["onset"] = round(onset, 4)
        note["offset"] = round(offset, 4)
        notes_out.append(note)

    notes_out.sort(key=lambda n: (n["onset"], n["pitch"], n["offset"]))

    return {
        "song": song_name,
        "wav_path": str(wav_path),
        "duration_sec": round(total_duration, 3),
        "num_chunks": num_chunks,
        "elapsed_sec": round(elapsed_sec, 2),
        "peak_vram_mb": round(peak_vram_mb, 1),
        "total_generated_tokens": total_generated_tokens,
        "total_forced_tokens": total_forced_tokens,
        "num_notes": len(notes_out),
        "notes": notes_out,
    }


def extract_songs(song_names: list[str], force: bool = False) -> None:
    CACHE_DIR.mkdir(parents=True, exist_ok=True)
    todo = [
        name
        for name in song_names
        if force or not (CACHE_DIR / f"{name}_notes.json").exists()
    ]
    if not todo:
        print("[extract] All requested songs already cached.", flush=True)
        return

    import torch
    from muscriptor.transcription_model import TranscriptionModel

    print(f"[extract] Loading MuScriptor medium on CUDA for {todo}...", flush=True)
    model = None
    for attempt in range(1, 4):
        try:
            model = TranscriptionModel.load_model("medium", device="cuda")
            break
        except torch.cuda.OutOfMemoryError:
            print(f"[extract] CUDA OOM during model load (attempt {attempt}/3), retrying...", flush=True)
            gc.collect()
            torch.cuda.empty_cache()
            time.sleep(10)
    if model is None:
        raise RuntimeError("Failed to load MuScriptor medium on CUDA after 3 retries")

    for name in todo:
        wav_path = SONGS[name]["out_dir"] / "stems" / "guitar.wav"
        print(f"[extract] Running {name} ({wav_path})...", flush=True)
        result = None
        for attempt in range(1, 4):
            try:
                result = _extract_song_with_model(model, name, wav_path)
                break
            except torch.cuda.OutOfMemoryError:
                print(f"[extract] CUDA OOM on {name} (attempt {attempt}/3), retrying...", flush=True)
                gc.collect()
                torch.cuda.empty_cache()
                time.sleep(10)
        if result is None:
            raise RuntimeError(f"Failed to extract {name} after 3 retries")

        out_path = CACHE_DIR / f"{name}_notes.json"
        out_path.write_text(json.dumps(result, indent=1), encoding="utf-8")
        print(
            f"[extract] {name}: {result['num_notes']} notes in {result['elapsed_sec']}s "
            f"(peak VRAM {result['peak_vram_mb']} MB) -> {out_path}",
            flush=True,
        )

    del model
    gc.collect()
    if torch.cuda.is_available():
        torch.cuda.empty_cache()


def load_ref_guitars(song_name: str) -> tuple[np.ndarray, list[str]]:
    cfg = SONGS[song_name]
    ref = json.loads(cfg["ref_path"].read_text(encoding="utf-8"))
    ref["audio_offset_seconds"] = cfg["audio_offset"]
    gt_tracks = [
        t["name"]
        for t in ref["tracks"]
        if not t["isPercussion"] and 24 <= t["program"] <= 31
    ]
    return svg.ref_notes(ref, gt_tracks), gt_tracks


def notes_to_array(notes: list[dict[str, Any]]) -> np.ndarray:
    if not notes:
        return np.zeros((0, 3), dtype=float)
    return np.array(
        [(float(n["onset"]), max(float(n["offset"]), float(n["onset"]) + 0.01), float(n["pitch"])) for n in notes],
        dtype=float,
    ).reshape(-1, 3)


def match_one_to_one(
    ref_arr: np.ndarray, est_arr: np.ndarray, tol: float = MATCH_TOL_SEC
) -> list[tuple[int, int]]:
    """Exact 1-to-1 mir_eval matching partitioned by exact integer MIDI pitch for speed."""
    if len(ref_arr) == 0 or len(est_arr) == 0:
        return []
    ref_pitches = np.rint(ref_arr[:, 2]).astype(int)
    est_pitches = np.rint(est_arr[:, 2]).astype(int)
    common_pitches = np.intersect1d(np.unique(ref_pitches), np.unique(est_pitches))
    out: list[tuple[int, int]] = []
    for midi_pitch in common_pitches:
        r_idx = np.flatnonzero(ref_pitches == midi_pitch)
        e_idx = np.flatnonzero(est_pitches == midi_pitch)
        hz = float(mir_eval.util.midi_to_hz(float(midi_pitch)))
        r_hz = np.full(len(r_idx), hz, dtype=float)
        e_hz = np.full(len(e_idx), hz, dtype=float)
        pairs = mir_eval.transcription.match_notes(
            ref_arr[r_idx, :2],
            r_hz,
            est_arr[e_idx, :2],
            e_hz,
            onset_tolerance=tol,
            offset_ratio=None,
        )
        for r_local, e_local in pairs:
            out.append((int(r_idx[r_local]), int(e_idx[e_local])))
    return out


def prf_from_counts(tp: int, n_ref: int, n_est: int) -> dict[str, Any]:
    p = tp / n_est if n_est else 0.0
    r = tp / n_ref if n_ref else 0.0
    f = (2 * p * r / (p + r)) if (p + r) else 0.0
    return {
        "p": round(p, 4),
        "r": round(r, 4),
        "f": round(f, 4),
        "tp": int(tp),
        "n_ref": int(n_ref),
        "n_est": int(n_est),
    }


def evaluate_note_correctness(
    ref_arr: np.ndarray, est_arr: np.ndarray, tol: float = MATCH_TOL_SEC
) -> tuple[np.ndarray, dict[str, Any]]:
    pairs = match_one_to_one(ref_arr, est_arr, tol=tol)
    correct = np.zeros(len(est_arr), dtype=int)
    for _, e_idx in pairs:
        correct[e_idx] = 1
    return correct, prf_from_counts(len(pairs), len(ref_arr), len(est_arr))


def compute_bins(scores: np.ndarray, correct: np.ndarray) -> list[dict[str, Any]]:
    rows = []
    for label, lo, hi in CONF_BINS:
        mask = (scores >= lo) & (scores < hi)
        cnt = int(mask.sum())
        acc = round(float(correct[mask].mean()), 4) if cnt else None
        rows.append({"bin": label, "count": cnt, "acc": acc})
    return rows


def safe_auc(y_true: np.ndarray, scores: np.ndarray) -> float | None:
    if len(y_true) == 0 or len(np.unique(y_true)) < 2:
        return None
    if float(np.std(scores)) == 0.0:
        return 0.5
    return round(float(roc_auc_score(y_true, scores)), 4)


def best_drop_curve(
    song_items: list[tuple[np.ndarray, np.ndarray, np.ndarray]],
    thresholds: list[float],
) -> tuple[list[dict[str, Any]], dict[str, Any]]:
    """Compute micro-pooled (or single-song) F1 curve when dropping notes with score < threshold."""
    curve = []
    best = None
    for thr in thresholds:
        tp_sum = 0
        ref_sum = 0
        est_sum = 0
        per_song_f = []
        for ref_arr, est_arr, scores in song_items:
            keep = scores >= thr
            sub_est = est_arr[keep]
            pairs = match_one_to_one(ref_arr, sub_est, tol=MATCH_TOL_SEC)
            tp = len(pairs)
            tp_sum += tp
            ref_sum += len(ref_arr)
            est_sum += len(sub_est)
            per_song_f.append(prf_from_counts(tp, len(ref_arr), len(sub_est))["f"])
        row = prf_from_counts(tp_sum, ref_sum, est_sum)
        row["threshold"] = round(float(thr), 3)
        row["macro_f"] = round(float(np.mean(per_song_f)), 4) if per_song_f else 0.0
        curve.append(row)
        if best is None or row["f"] > best["f"]:
            best = dict(row)
    assert best is not None
    return curve, best


def sanity_check_song(song_name: str, ours: list[dict[str, Any]]) -> dict[str, Any]:
    out_dir = SONGS[song_name]["out_dir"]
    raw_notes = json.loads((out_dir / "notes" / "raw_muscriptor_medium_guitar.json").read_text("utf-8"))
    dropped_path = out_dir / "notes" / "dropped_power_chord_octave_guitar.json"
    dropped_notes = json.loads(dropped_path.read_text("utf-8")) if dropped_path.exists() else []

    ours_arr = notes_to_array(ours)
    raw_arr = notes_to_array(raw_notes)
    pairs_20 = match_one_to_one(raw_arr, ours_arr, tol=SANITY_TOL_SEC)
    pairs_50 = match_one_to_one(raw_arr, ours_arr, tol=MATCH_TOL_SEC)

    onset_diffs_ms = [
        (float(ours_arr[e, 0]) - float(raw_arr[r, 0])) * 1000.0 for r, e in pairs_20
    ]

    # Notes with pitch-votes:3 were guaranteed present in audio.cpp shift-0 pass.
    v3_notes = [n for n in raw_notes if "pitch-votes:3" in (n.get("flags") or [])]
    v2_notes = [n for n in raw_notes if "pitch-votes:2" in (n.get("flags") or [])]
    v3_arr = notes_to_array(v3_notes)
    v2_arr = notes_to_array(v2_notes)
    pairs_v3_20 = match_one_to_one(v3_arr, ours_arr, tol=SANITY_TOL_SEC)
    pairs_v2_20 = match_one_to_one(v2_arr, ours_arr, tol=SANITY_TOL_SEC)

    pre_drop_notes = raw_notes + dropped_notes
    pre_drop_arr = notes_to_array(pre_drop_notes)
    pairs_predrop_20 = match_one_to_one(pre_drop_arr, ours_arr, tol=SANITY_TOL_SEC)

    return {
        "n_ours": len(ours),
        "n_raw": len(raw_notes),
        "n_dropped_octave": len(dropped_notes),
        "matched_raw_20ms": len(pairs_20),
        "pct_raw_matched_20ms": round(len(pairs_20) / len(raw_notes), 4) if raw_notes else 0.0,
        "pct_ours_matched_20ms": round(len(pairs_20) / len(ours), 4) if ours else 0.0,
        "f1_vs_raw_20ms": prf_from_counts(len(pairs_20), len(raw_notes), len(ours))["f"],
        "pct_raw_matched_50ms": round(len(pairs_50) / len(raw_notes), 4) if raw_notes else 0.0,
        "n_raw_votes3": len(v3_notes),
        "pct_votes3_matched_20ms": round(len(pairs_v3_20) / len(v3_notes), 4) if v3_notes else 0.0,
        "n_raw_votes2": len(v2_notes),
        "pct_votes2_matched_20ms": round(len(pairs_v2_20) / len(v2_notes), 4) if v2_notes else 0.0,
        "pct_ours_in_predrop_20ms": round(len(pairs_predrop_20) / len(ours), 4) if ours else 0.0,
        "median_onset_diff_ms": round(float(np.median(onset_diffs_ms)), 2) if onset_diffs_ms else None,
        "mean_abs_onset_diff_ms": round(float(np.mean(np.abs(onset_diffs_ms))), 2) if onset_diffs_ms else None,
    }


def score_songs(song_names: list[str]) -> dict[str, Any]:
    coarse_thresholds = [round(i * 0.05, 2) for i in range(20)]  # 0.00 .. 0.95
    fine_thresholds = [round(i * 0.02, 2) for i in range(48)]    # 0.00 .. 0.94

    summary: dict[str, Any] = {
        "songs": {},
        "pooled": {},
    }

    pooled_ours_y: list[np.ndarray] = []
    pooled_ours_feats: dict[str, list[np.ndarray]] = {f: [] for f in FEATURE_NAMES}
    pooled_ours_bp_agree: list[np.ndarray] = []
    pooled_ours_items_by_feat: dict[str, list[tuple[np.ndarray, np.ndarray, np.ndarray]]] = {
        f: [] for f in PROB_FEATURES_FOR_BINS
    }

    pooled_final_y: list[np.ndarray] = []
    pooled_final_conf: list[np.ndarray] = []
    pooled_final_bp: list[np.ndarray] = []
    pooled_final_items_conf: list[tuple[np.ndarray, np.ndarray, np.ndarray]] = []
    pooled_final_mus_y: list[np.ndarray] = []
    pooled_final_mus_bp: list[np.ndarray] = []
    pooled_final_mus_conf: list[np.ndarray] = []
    pooled_final_mus_matched_y: list[np.ndarray] = []
    pooled_final_mus_matched_p_pitch: list[np.ndarray] = []
    pooled_final_mus_matched_p_geomean: list[np.ndarray] = []
    pooled_final_mus_matched_votes3: list[np.ndarray] = []
    pooled_final_mus_matched_items: list[tuple[np.ndarray, np.ndarray, np.ndarray]] = []

    pooled_ours_tp = pooled_ours_ref = pooled_ours_est = 0
    pooled_final_tp = pooled_final_ref = pooled_final_est = 0

    for name in song_names:
        cache_path = CACHE_DIR / f"{name}_notes.json"
        if not cache_path.exists():
            raise FileNotFoundError(f"Missing cached notes for {name}: {cache_path}")
        extracted = json.loads(cache_path.read_text("utf-8"))
        ours = extracted["notes"]
        ours_arr = notes_to_array(ours)
        ref_arr, gt_tracks = load_ref_guitars(name)

        ours_y, ours_prf = evaluate_note_correctness(ref_arr, ours_arr)
        pooled_ours_tp += ours_prf["tp"]
        pooled_ours_ref += ours_prf["n_ref"]
        pooled_ours_est += ours_prf["n_est"]
        pooled_ours_y.append(ours_y)

        # Basic Pitch binary agreement against our single-pass MuScriptor notes.
        bp_notes = json.loads(
            (SONGS[name]["out_dir"] / "notes" / "raw_basic_pitch_guitar.json").read_text("utf-8")
        )
        bp_arr = notes_to_array(bp_notes)
        ours_bp_pairs = match_one_to_one(bp_arr, ours_arr, tol=MATCH_TOL_SEC)
        ours_bp_agree = np.zeros(len(ours), dtype=float)
        for _, e_idx in ours_bp_pairs:
            ours_bp_agree[e_idx] = 1.0
        pooled_ours_bp_agree.append(ours_bp_agree)

        feat_aucs: dict[str, float | None] = {}
        feat_arrays: dict[str, np.ndarray] = {}
        for fname in FEATURE_NAMES:
            vals = np.array([float(n[fname]) for n in ours], dtype=float)
            feat_arrays[fname] = vals
            feat_aucs[fname] = safe_auc(ours_y, vals)
            pooled_ours_feats[fname].append(vals)
            if fname in PROB_FEATURES_FOR_BINS:
                pooled_ours_items_by_feat[fname].append((ref_arr, ours_arr, vals))

        ours_bins = {
            fname: compute_bins(feat_arrays[fname], ours_y)
            for fname in PROB_FEATURES_FOR_BINS
        }

        ours_drop: dict[str, Any] = {}
        for fname in ("p_pitch", "p_geomean", "p_min", "p_pitch_shift_geomean", "margin_pitch"):
            curve, best = best_drop_curve([(ref_arr, ours_arr, feat_arrays[fname])], coarse_thresholds)
            _, best_fine = best_drop_curve([(ref_arr, ours_arr, feat_arrays[fname])], fine_thresholds)
            ours_drop[fname] = {
                "baseline_f": ours_prf["f"],
                "best_coarse": best,
                "best_fine": best_fine,
                "delta_f": round(best_fine["f"] - ours_prf["f"], 4),
                "curve": curve,
            }

        # final_guitar.json baseline & Basic Pitch agreement comparison.
        final_notes = json.loads(
            (SONGS[name]["out_dir"] / "notes" / "final_guitar.json").read_text("utf-8")
        )
        final_arr = notes_to_array(final_notes)
        final_y, final_prf = evaluate_note_correctness(ref_arr, final_arr)
        pooled_final_tp += final_prf["tp"]
        pooled_final_ref += final_prf["n_ref"]
        pooled_final_est += final_prf["n_est"]

        final_conf = np.array([float(n.get("conf", 0.0)) for n in final_notes], dtype=float)
        final_bp = np.array(
            [1.0 if "basic_pitch" in (n.get("sources") or []) else 0.0 for n in final_notes],
            dtype=float,
        )
        final_is_mus = np.array(
            ["muscriptor_medium" in (n.get("sources") or []) for n in final_notes], dtype=bool
        )
        final_votes3 = np.array(
            [1.0 if "pitch-votes:3" in (n.get("flags") or []) else 0.0 for n in final_notes],
            dtype=float,
        )

        pooled_final_y.append(final_y)
        pooled_final_conf.append(final_conf)
        pooled_final_bp.append(final_bp)
        pooled_final_items_conf.append((ref_arr, final_arr, final_conf))

        pooled_final_mus_y.append(final_y[final_is_mus])
        pooled_final_mus_bp.append(final_bp[final_is_mus])
        pooled_final_mus_conf.append(final_conf[final_is_mus])

        _, final_best_drop = best_drop_curve([(ref_arr, final_arr, final_conf)], coarse_thresholds)

        # Attach our single-pass token probs onto final_guitar.json MuScriptor notes (20 ms match).
        final_to_ours = match_one_to_one(final_arr, ours_arr, tol=SANITY_TOL_SEC)
        matched_f_idx = []
        matched_p_pitch = []
        matched_p_geomean = []
        final_attached_score = np.full(len(final_notes), 0.5, dtype=float)
        for f_idx, o_idx in final_to_ours:
            final_attached_score[f_idx] = float(ours[o_idx]["p_geomean"])
            if final_is_mus[f_idx]:
                matched_f_idx.append(f_idx)
                matched_p_pitch.append(float(ours[o_idx]["p_pitch"]))
                matched_p_geomean.append(float(ours[o_idx]["p_geomean"]))

        matched_f_idx_arr = np.array(matched_f_idx, dtype=int)
        matched_y = final_y[matched_f_idx_arr] if len(matched_f_idx_arr) else np.zeros(0, dtype=int)
        matched_pp = np.array(matched_p_pitch, dtype=float)
        matched_pg = np.array(matched_p_geomean, dtype=float)
        matched_v3 = final_votes3[matched_f_idx_arr] if len(matched_f_idx_arr) else np.zeros(0, dtype=float)

        pooled_final_mus_matched_y.append(matched_y)
        pooled_final_mus_matched_p_pitch.append(matched_pp)
        pooled_final_mus_matched_p_geomean.append(matched_pg)
        pooled_final_mus_matched_votes3.append(matched_v3)
        pooled_final_mus_matched_items.append((ref_arr, final_arr, final_attached_score))

        song_entry: dict[str, Any] = {
            "meta": {
                "gt_tracks": gt_tracks,
                "audio_offset": SONGS[name]["audio_offset"],
                "duration_sec": extracted["duration_sec"],
                "elapsed_sec": extracted["elapsed_sec"],
                "peak_vram_mb": extracted["peak_vram_mb"],
                "total_generated_tokens": extracted["total_generated_tokens"],
                "total_forced_tokens": extracted["total_forced_tokens"],
            },
            "sanity": sanity_check_song(name, ours),
            "ours": {
                "prf": ours_prf,
                "aucs": feat_aucs,
                "bp_agree_auc": safe_auc(ours_y, ours_bp_agree),
                "bp_agree_stats": {
                    "n_agreed": int((ours_bp_agree == 1).sum()),
                    "acc_agreed": round(float(ours_y[ours_bp_agree == 1].mean()), 4)
                    if (ours_bp_agree == 1).any()
                    else None,
                    "n_mus_only": int((ours_bp_agree == 0).sum()),
                    "acc_mus_only": round(float(ours_y[ours_bp_agree == 0].mean()), 4)
                    if (ours_bp_agree == 0).any()
                    else None,
                },
                "bins": ours_bins,
                "best_drop": ours_drop,
            },
            "final_guitar": {
                "prf": final_prf,
                "conf_auc": safe_auc(final_y, final_conf),
                "bp_agree_auc_all": safe_auc(final_y, final_bp),
                "bp_agree_auc_mus_only": safe_auc(final_y[final_is_mus], final_bp[final_is_mus]),
                "conf_auc_mus_only": safe_auc(final_y[final_is_mus], final_conf[final_is_mus]),
                "votes3_auc_mus_only": safe_auc(final_y[final_is_mus], final_votes3[final_is_mus]),
                "conf_bins": compute_bins(final_conf, final_y),
                "best_drop_conf": final_best_drop,
                "bp_stats_mus": {
                    "n_both": int(((final_bp == 1) & final_is_mus).sum()),
                    "acc_both": round(float(final_y[(final_bp == 1) & final_is_mus].mean()), 4)
                    if ((final_bp == 1) & final_is_mus).any()
                    else None,
                    "n_mus_only": int(((final_bp == 0) & final_is_mus).sum()),
                    "acc_mus_only": round(float(final_y[(final_bp == 0) & final_is_mus].mean()), 4)
                    if ((final_bp == 0) & final_is_mus).any()
                    else None,
                    "n_bp_only": int((~final_is_mus).sum()),
                    "acc_bp_only": round(float(final_y[~final_is_mus].mean()), 4)
                    if (~final_is_mus).any()
                    else None,
                },
                "attached_token_prob": {
                    "n_matched": int(len(matched_y)),
                    "auc_p_pitch": safe_auc(matched_y, matched_pp),
                    "auc_p_geomean": safe_auc(matched_y, matched_pg),
                    "auc_votes3_same_subset": safe_auc(matched_y, matched_v3),
                },
            },
        }

        if name == "neo":
            r30 = ref_arr[(ref_arr[:, 0] >= 30.0) & (ref_arr[:, 0] < 90.0)]
            o30_mask = (ours_arr[:, 0] >= 30.0) & (ours_arr[:, 0] < 90.0)
            f30_mask = (final_arr[:, 0] >= 30.0) & (final_arr[:, 0] < 90.0)
            o30_y, o30_prf = evaluate_note_correctness(r30, ours_arr[o30_mask])
            f30_y, f30_prf = evaluate_note_correctness(r30, final_arr[f30_mask])
            song_entry["neo_30_90"] = {
                "ours_prf": o30_prf,
                "ours_auc_p_pitch": safe_auc(o30_y, feat_arrays["p_pitch"][o30_mask]),
                "ours_auc_p_geomean": safe_auc(o30_y, feat_arrays["p_geomean"][o30_mask]),
                "ours_auc_p_min": safe_auc(o30_y, feat_arrays["p_min"][o30_mask]),
                "final_prf": f30_prf,
                "final_conf_auc": safe_auc(f30_y, final_conf[f30_mask]),
            }

        summary["songs"][name] = song_entry

    # Pooled statistics across all songs.
    all_ours_y = np.concatenate(pooled_ours_y)
    all_ours_bp = np.concatenate(pooled_ours_bp_agree)
    pooled_feat_aucs = {
        fname: safe_auc(all_ours_y, np.concatenate(pooled_ours_feats[fname]))
        for fname in FEATURE_NAMES
    }
    pooled_bins = {
        fname: compute_bins(np.concatenate(pooled_ours_feats[fname]), all_ours_y)
        for fname in PROB_FEATURES_FOR_BINS
    }
    pooled_ours_prf = prf_from_counts(pooled_ours_tp, pooled_ours_ref, pooled_ours_est)
    pooled_drop = {}
    for fname in PROB_FEATURES_FOR_BINS:
        curve, best_c = best_drop_curve(pooled_ours_items_by_feat[fname], coarse_thresholds)
        _, best_f = best_drop_curve(pooled_ours_items_by_feat[fname], fine_thresholds)
        pooled_drop[fname] = {
            "baseline_f": pooled_ours_prf["f"],
            "best_coarse": best_c,
            "best_fine": best_f,
            "delta_f": round(best_f["f"] - pooled_ours_prf["f"], 4),
            "curve": curve,
        }

    all_final_y = np.concatenate(pooled_final_y)
    all_final_conf = np.concatenate(pooled_final_conf)
    all_final_bp = np.concatenate(pooled_final_bp)
    all_final_mus_y = np.concatenate(pooled_final_mus_y)
    all_final_mus_bp = np.concatenate(pooled_final_mus_bp)
    all_final_mus_conf = np.concatenate(pooled_final_mus_conf)
    pooled_final_prf = prf_from_counts(pooled_final_tp, pooled_final_ref, pooled_final_est)
    final_curve, final_best_c = best_drop_curve(pooled_final_items_conf, coarse_thresholds)

    all_matched_y = np.concatenate(pooled_final_mus_matched_y)
    all_matched_pp = np.concatenate(pooled_final_mus_matched_p_pitch)
    all_matched_pg = np.concatenate(pooled_final_mus_matched_p_geomean)
    all_matched_v3 = np.concatenate(pooled_final_mus_matched_votes3)
    _, attached_best_f = best_drop_curve(pooled_final_mus_matched_items, fine_thresholds)

    summary["pooled"] = {
        "ours": {
            "prf": pooled_ours_prf,
            "aucs": pooled_feat_aucs,
            "bp_agree_auc": safe_auc(all_ours_y, all_ours_bp),
            "bp_agree_stats": {
                "n_agreed": int((all_ours_bp == 1).sum()),
                "acc_agreed": round(float(all_ours_y[all_ours_bp == 1].mean()), 4),
                "n_mus_only": int((all_ours_bp == 0).sum()),
                "acc_mus_only": round(float(all_ours_y[all_ours_bp == 0].mean()), 4),
            },
            "bins": pooled_bins,
            "best_drop": pooled_drop,
        },
        "final_guitar": {
            "prf": pooled_final_prf,
            "conf_auc": safe_auc(all_final_y, all_final_conf),
            "bp_agree_auc_all": safe_auc(all_final_y, all_final_bp),
            "bp_agree_auc_mus_only": safe_auc(all_final_mus_y, all_final_mus_bp),
            "conf_auc_mus_only": safe_auc(all_final_mus_y, all_final_mus_conf),
            "conf_bins": compute_bins(all_final_conf, all_final_y),
            "best_drop_conf": final_best_c,
            "best_drop_conf_curve": final_curve,
            "attached_token_prob": {
                "n_matched": int(len(all_matched_y)),
                "auc_p_pitch": safe_auc(all_matched_y, all_matched_pp),
                "auc_p_geomean": safe_auc(all_matched_y, all_matched_pg),
                "auc_votes3_same_subset": safe_auc(all_matched_y, all_matched_v3),
                "best_drop_final_with_geomean": attached_best_f,
            },
        },
    }

    summary_path = CACHE_DIR / "summary.json"
    summary_path.write_text(json.dumps(summary, indent=2), encoding="utf-8")
    return summary


def print_brief_report(summary: dict[str, Any]) -> None:
    print("\n=== SANITY CHECK (PyTorch single-pass vs raw_muscriptor_medium_guitar.json, 20ms) ===")
    for name, data in summary["songs"].items():
        s = data["sanity"]
        print(
            f"{name:10s} n_ours={s['n_ours']:4d} n_raw={s['n_raw']:4d} "
            f"raw_match={s['pct_raw_matched_20ms']:.3f} votes3_match={s['pct_votes3_matched_20ms']:.3f} "
            f"ours_in_predrop={s['pct_ours_in_predrop_20ms']:.3f} med_dt={s['median_onset_diff_ms']}ms"
        )

    print("\n=== NOTE F1 & TOP FEATURE AUCS ===")
    for name, data in summary["songs"].items():
        aucs = data["ours"]["aucs"]
        fg = data["final_guitar"]
        print(
            f"{name:10s} ours_F1={data['ours']['prf']['f']:.3f} final_F1={fg['prf']['f']:.3f} | "
            f"p_pitch={aucs['p_pitch']:.4f} p_geo={aucs['p_geomean']:.4f} p_min={aucs['p_min']:.4f} "
            f"p_ps_geo={aucs['p_pitch_shift_geomean']:.4f} margin={aucs['margin_pitch']:.4f} | "
            f"final_conf={fg['conf_auc']:.4f} bp_agree(ours)={data['ours']['bp_agree_auc']:.4f}"
        )
    p = summary["pooled"]
    paucs = p["ours"]["aucs"]
    pfg = p["final_guitar"]
    print(
        f"{'POOLED':10s} ours_F1={p['ours']['prf']['f']:.3f} final_F1={pfg['prf']['f']:.3f} | "
        f"p_pitch={paucs['p_pitch']:.4f} p_geo={paucs['p_geomean']:.4f} p_min={paucs['p_min']:.4f} "
        f"p_ps_geo={paucs['p_pitch_shift_geomean']:.4f} margin={paucs['margin_pitch']:.4f} | "
        f"final_conf={pfg['conf_auc']:.4f} bp_agree(ours)={p['ours']['bp_agree_auc']:.4f}"
    )

    print("\n=== POOLED ALL FEATURE AUCS ===")
    for fname, val in sorted(paucs.items(), key=lambda kv: (kv[1] or 0.0), reverse=True):
        print(f"  {fname:24s}: {val:.4f}")

    print("\n=== POOLED BEST-DROP SUMMARY ===")
    for fname, bd in p["ours"]["best_drop"].items():
        bf = bd["best_fine"]
        print(
            f"  {fname:24s}: base={bd['baseline_f']:.4f} -> best={bf['f']:.4f} "
            f"(delta={bd['delta_f']:+.4f} at thr={bf['threshold']:.2f}, P={bf['p']:.4f} R={bf['r']:.4f} n={bf['n_est']})"
        )


def main() -> None:
    parser = argparse.ArgumentParser()
    parser.add_argument("--songs", nargs="+", default=list(SONGS.keys()), choices=list(SONGS.keys()))
    parser.add_argument("--extract-only", action="store_true")
    parser.add_argument("--score-only", action="store_true")
    parser.add_argument("--force-extract", action="store_true")
    args = parser.parse_args()

    if not args.score_only:
        extract_songs(args.songs, force=args.force_extract)
    if not args.extract_only:
        summary = score_songs(args.songs)
        print_brief_report(summary)


if __name__ == "__main__":
    main()
