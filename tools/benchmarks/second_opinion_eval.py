"""Phase 1 second-opinion evaluation for replacing Basic Pitch (Track C).

Evaluates:
  - Guitar (4 songs, pooled + per song + Neo 30-90s):
      Basic Pitch vs Dettato (transcriber & evidence) vs GAPS,
      on both raw MuScriptor and post-pitch-ensemble MuScriptor.
  - Bass (6 songs: Ringing Bloom + 5 Slakh2100 test tracks):
      MuScriptor bass (raw / +octave / +mono) vs
      GAPS (raw / +octave / +octave+lowest-simultaneous) vs
      FiloBass (raw / +mono / +octave) vs
      Dettato (raw / +mono),
      standalone and as second opinions to MuScriptor bass.
  - Dettato ONNX parity (fpp-ableton/dettato-onnx transcriber.onnx vs PyTorch).

Usage:
  .cache/eval-dettato/venv/Scripts/python.exe tools/benchmarks/second_opinion_eval.py --run-bass-dettato
  .cache/eval-gaps/venv/Scripts/python.exe tools/benchmarks/second_opinion_eval.py --run-gaps-filobass
  .cache/eval-gaps/venv/Scripts/python.exe tools/benchmarks/second_opinion_eval.py --check-onnx-parity
  .cache/eval-gaps/venv/Scripts/python.exe tools/benchmarks/second_opinion_eval.py --score
"""

from __future__ import annotations

import argparse
import gc
import json
import math
import sys
import time
from pathlib import Path
from typing import Any

import numpy as np

sys.path.insert(0, str(Path(__file__).resolve().parent))
from consensus_ablation import (
    CONF_BINS,
    DROP_THRESHOLDS,
    SONGS,
    TOL,
    best_drop_curve,
    binned_correctness,
    extract_pitch_votes,
    load_notes_json,
    load_ref_guitar,
    match_notes_go,
    match_vs_ref,
    notes_to_array,
    prf_from_counts,
    roc_auc,
    run_consensus_go,
    slice_window_notes,
    slice_window_ref,
    verify_baseline,
)
from score_vs_gp import tick_to_seconds

EVAL_ROOT = Path(".cache/eval-gaps")
WEIGHTS_DIR = EVAL_ROOT / "weights"
OUT_DIR = EVAL_ROOT / "outputs"
MUS_BASS_DIR = EVAL_ROOT / "muscriptor_bass"
SLAKH_DIR = EVAL_ROOT / "slakh"
DETTATO_OUT_DIR = Path(".cache/eval-dettato/outputs")

BASS_SONGS = [
    {
        "id": "ringing",
        "name": "Ringing Bloom",
        "kind": "gp",
        "audio": "out/ringing-guitar-pc/stems/bass.wav",
        "ref": "out/reference/ringing.json",
        "offset": 0.0,
    },
] + [
    {
        "id": tid,
        "name": tid,
        "kind": "slakh",
        "audio": f".cache/eval-gaps/slakh/{tid}/bass.wav",
        "ref": f".cache/eval-gaps/slakh/{tid}/all_src.mid",
        "offset": 0.0,
    }
    for tid in ("Track01876", "Track01877", "Track01878", "Track01880", "Track01881")
]


# ---------------------------------------------------------------------------
# Reference loaders & MuScriptor bass event loader
# ---------------------------------------------------------------------------

def load_ref_bass(song: dict[str, Any]) -> np.ndarray:
    if song["kind"] == "gp":
        ref = json.loads(Path(song["ref"]).read_text("utf-8"))
        ref["audio_offset_seconds"] = song["offset"]
        conv = tick_to_seconds(ref)
        rows = []
        for track in ref["tracks"]:
            if not track.get("isPercussion", False) and 32 <= track.get("program", -1) <= 39:
                for note in track["notes"]:
                    rows.append((conv(note["tick"]), conv(note["tick"] + note["length"]), int(note["key"])))
    else:
        import pretty_midi
        pm = pretty_midi.PrettyMIDI(song["ref"])
        rows = []
        for inst in pm.instruments:
            if not inst.is_drum and 32 <= inst.program <= 39:
                for note in inst.notes:
                    rows.append((float(note.start), float(note.end), int(note.pitch)))
    rows.sort()
    out: list[tuple[float, float, int]] = []
    for row in rows:
        if not any(abs(row[0] - prev[0]) < 0.03 and row[2] == prev[2] for prev in out[-12:]):
            out.append(row)
    return np.array(out, dtype=float).reshape(-1, 3)


def load_muscriptor_raw_events(path: Path, family: str = "bass") -> list[dict[str, Any]]:
    """Exact port of readMuScriptorNotes in internal/audiocpp/muscriptor_windows.go."""
    events = json.loads(path.read_text("utf-8"))
    starts = {ev["index"]: ev for ev in events if ev.get("type") == "start"}
    fam_map = {
        "acoustic_guitar": "guitar",
        "clean_electric_guitar": "guitar",
        "distorted_electric_guitar": "guitar",
        "acoustic_bass": "bass",
        "electric_bass": "bass",
        "acoustic_piano": "piano",
        "electric_piano": "piano",
        "voice": "vocals",
        "drums": "drums",
    }
    notes = []
    for ev in events:
        if ev.get("type") != "end" or ev.get("start_event_index") is None:
            continue
        st = starts.get(ev["start_event_index"])
        if st is None:
            continue
        inst = fam_map.get(st.get("instrument", ""), "other")
        if family not in ("mix", "other") and inst != family:
            continue
        onset = float(st["start_time"])
        offset = max(float(ev["end_time"]), onset)
        if inst == "drums":
            offset = onset + 0.05
        else:
            onset = max(0.0, onset - 0.03)
            offset = max(onset, offset - 0.03)
        notes.append({
            "onset": onset,
            "offset": max(offset, onset + 0.01),
            "pitch": int(st["pitch"]),
            "conf": 1.0,
            "velocity": 80,
            "sources": ["muscriptor_medium"],
            "flags": [f"mus:{st.get('instrument', '')}"],
        })
    notes.sort(key=lambda n: (n["onset"], n["pitch"], n["offset"]))
    return notes


# ---------------------------------------------------------------------------
# Pitch ensemble (exact port of internal/transcription/ensemble.go)
# ---------------------------------------------------------------------------

def unshift_notes(notes: list[dict[str, Any]], semitones: int) -> list[dict[str, Any]]:
    out = []
    for note in notes:
        pitch = note["pitch"] - semitones
        if 0 <= pitch <= 127:
            out.append({**note, "pitch": pitch})
    return out


def vote_pitch_runs(runs: list[tuple[int, list[dict[str, Any]]]], min_votes: int = 2,
                    tolerance: float = 0.05) -> list[dict[str, Any]]:
    pool = []
    for shift, notes in runs:
        for note in notes:
            pool.append((note, shift))
    pool.sort(key=lambda item: (item[0]["onset"], item[0]["pitch"], item[0]["offset"]))
    used = [False] * len(pool)
    out = []
    for idx, (anchor, ashift) in enumerate(pool):
        if used[idx]:
            continue
        members = [(anchor, ashift)]
        shifts = {ashift}
        used[idx] = True
        for j in range(idx + 1, len(pool)):
            other, oshift = pool[j]
            if other["onset"] - anchor["onset"] > tolerance:
                break
            if not used[j] and other["pitch"] == anchor["pitch"] and oshift not in shifts:
                members.append((other, oshift))
                used[j] = True
                shifts.add(oshift)
        if len(members) < min_votes:
            continue
        base = None
        if 0 in shifts:
            for m_note, m_shift in members:
                if m_shift == 0:
                    base = dict(m_note)
                    break
        if base is None:
            base = dict(anchor)
            onsets = sorted(m[0]["onset"] for m in members)
            offsets = sorted(m[0]["offset"] for m in members)
            mid = len(onsets) // 2
            med_on = onsets[mid] if len(onsets) % 2 == 1 else 0.5 * (onsets[mid - 1] + onsets[mid])
            med_off = offsets[mid] if len(offsets) % 2 == 1 else 0.5 * (offsets[mid - 1] + offsets[mid])
            base["onset"] = med_on
            base["offset"] = max(med_on, med_off)
        flags = list(base.get("flags", []))
        flags.append(f"pitch-votes:{len(members)}")
        base["flags"] = flags
        base["conf"] = float(base["conf"]) * (len(members) / float(len(runs)))
        base["votes"] = len(members)
        out.append(base)
    out.sort(key=lambda n: (n["onset"], n["pitch"], n["offset"]))
    return out


def drop_root_octaves(notes: list[dict[str, Any]], tolerance: float = 0.03) -> list[dict[str, Any]]:
    ordered = sorted(notes, key=lambda n: (n["onset"], n["pitch"], n["offset"]))
    kept = []
    start = 0
    while start < len(ordered):
        end = start + 1
        while end < len(ordered) and ordered[end]["onset"] - ordered[start]["onset"] <= tolerance:
            end += 1
        chord = ordered[start:end]
        root = min(n["pitch"] for n in chord)
        has_fifth = any(n["pitch"] == root + 7 for n in chord)
        for note in chord:
            if not (has_fifth and note["pitch"] == root + 12):
                kept.append(note)
        start = end
    kept.sort(key=lambda n: (n["onset"], n["pitch"], n["offset"]))
    return kept


def load_muscriptor_guitar_voted(song_dir: Path) -> list[dict[str, Any]]:
    base = load_notes_json(song_dir / "notes" / "raw_muscriptor_medium_guitar.json")
    p1_path = song_dir / "notes" / "raw_muscriptor_medium_guitar_shift+1.json"
    m1_path = song_dir / "notes" / "raw_muscriptor_medium_guitar_shift-1.json"
    runs = [(0, base)]
    if p1_path.exists():
        runs.append((1, unshift_notes(load_notes_json(p1_path), 1)))
    if m1_path.exists():
        runs.append((-1, unshift_notes(load_notes_json(m1_path), -1)))
    voted = vote_pitch_runs(runs, min_votes=2, tolerance=0.05) if len(runs) > 1 else base
    return drop_root_octaves(voted, tolerance=0.03)


# ---------------------------------------------------------------------------
# Bass octave correction & monophonic lowest-simultaneous filter
# ---------------------------------------------------------------------------

def load_audio_mono_16k(path: Path) -> tuple[np.ndarray, int]:
    import librosa
    audio, sr = librosa.load(str(path), sr=16000, mono=True)
    return audio.astype(np.float32), int(sr)


def _goertzel_energy(segment: np.ndarray, freq_hz: float, sr: int) -> float:
    """Narrowband DFT energy at freq_hz (plus small +-1.5% detune sweep for pitch accuracy)."""
    n = len(segment)
    if n < 16 or freq_hz <= 0.0 or freq_hz >= sr * 0.49:
        return 0.0
    win = np.hanning(n).astype(np.float64)
    sig = segment.astype(np.float64) * win
    t = np.arange(n, dtype=np.float64) / float(sr)
    best = 0.0
    for mul in (0.985, 1.0, 1.015):
        ang = 2.0 * math.pi * (freq_hz * mul) * t
        re = float(np.dot(sig, np.cos(ang)))
        im = float(np.dot(sig, np.sin(ang)))
        energy = re * re + im * im
        if energy > best:
            best = energy
    return best


def apply_bass_octave_correction(
    notes: list[dict[str, Any]],
    audio: np.ndarray,
    sr: int,
    ratio_thresh: float = 0.02,
    max_pitch_to_check: int = 60,
    min_target_pitch: int = 24,
) -> tuple[list[dict[str, Any]], int]:
    """If energy at fundamental 1 octave below > ratio_thresh * energy at current pitch, drop an octave."""
    out = []
    dropped_count = 0
    n_samples = len(audio)
    for note in notes:
        pitch = int(note["pitch"])
        new_pitch = pitch
        if pitch <= max_pitch_to_check and pitch - 12 >= min_target_pitch:
            s0 = max(0, int(round(note["onset"] * sr)))
            dur = max(0.08, min(0.25, note["offset"] - note["onset"]))
            s1 = min(n_samples, s0 + int(round(dur * sr)))
            if s1 - s0 >= int(0.04 * sr):
                seg = audio[s0:s1]
                f_cur = 440.0 * (2.0 ** ((pitch - 69) / 12.0))
                f_sub = f_cur * 0.5
                e_cur = _goertzel_energy(seg, f_cur, sr)
                e_sub = _goertzel_energy(seg, f_sub, sr)
                if e_cur > 1e-12 and (e_sub / e_cur) > ratio_thresh:
                    new_pitch = pitch - 12
                    dropped_count += 1
        out.append({**note, "pitch": new_pitch})
    out.sort(key=lambda n: (n["onset"], n["pitch"], n["offset"]))
    return out, dropped_count


def keep_lowest_simultaneous(notes: list[dict[str, Any]], tolerance: float = 0.05) -> list[dict[str, Any]]:
    """Among simultaneous onsets within tolerance, keep only the lowest pitch (removes harmonics)."""
    if not notes:
        return []
    ordered = sorted(notes, key=lambda n: (n["onset"], n["pitch"], n["offset"]))
    kept = []
    start = 0
    while start < len(ordered):
        end = start + 1
        while end < len(ordered) and ordered[end]["onset"] - ordered[start]["onset"] <= tolerance:
            end += 1
        cluster = ordered[start:end]
        lowest = min(cluster, key=lambda n: (n["pitch"], -n["conf"]))
        kept.append(lowest)
        start = end
    kept.sort(key=lambda n: (n["onset"], n["pitch"], n["offset"]))
    return kept


def count_octave_errors(ref: np.ndarray, est_notes: list[dict[str, Any]], tol: float = 0.05) -> dict[str, int]:
    """Among unmatched estimated notes, count how many match an unmatched ref note at +-12 semitones."""
    import mir_eval
    if len(ref) == 0 or len(est_notes) == 0:
        return {"exact_tp": 0, "oct_up_err": 0, "oct_down_err": 0}
    est = notes_to_array(est_notes)
    ri = np.c_[ref[:, 0], np.maximum(ref[:, 1], ref[:, 0] + 0.05)]
    ei = np.c_[est[:, 0], np.maximum(est[:, 1], est[:, 0] + 0.05)]
    exact = mir_eval.transcription.match_notes(
        ri, mir_eval.util.midi_to_hz(ref[:, 2]),
        ei, mir_eval.util.midi_to_hz(est[:, 2]),
        onset_tolerance=tol, offset_ratio=None,
    )
    used_r = {r for r, _ in exact}
    used_e = {e for _, e in exact}
    rem_r = [i for i in range(len(ref)) if i not in used_r]
    rem_e = [i for i in range(len(est)) if i not in used_e]
    oct_up = 0   # est is 12 semitones ABOVE ref (common guitar-model-on-bass error)
    oct_dn = 0   # est is 12 semitones BELOW ref
    if rem_r and rem_e:
        ri_rem = ri[rem_r]
        ei_rem = ei[rem_e]
        r_p = ref[rem_r, 2]
        e_p = est[rem_e, 2]
        m_up = mir_eval.transcription.match_notes(
            ri_rem, mir_eval.util.midi_to_hz(r_p + 12),
            ei_rem, mir_eval.util.midi_to_hz(e_p),
            onset_tolerance=tol, offset_ratio=None,
        )
        oct_up = len(m_up)
        m_dn = mir_eval.transcription.match_notes(
            ri_rem, mir_eval.util.midi_to_hz(np.maximum(0, r_p - 12)),
            ei_rem, mir_eval.util.midi_to_hz(e_p),
            onset_tolerance=tol, offset_ratio=None,
        )
        oct_dn = len(m_dn)
    return {"exact_tp": len(exact), "oct_up_err": oct_up, "oct_down_err": oct_dn}


# ---------------------------------------------------------------------------
# Model runners: Dettato (bass), GAPS & FiloBass (guitar & bass), Dettato ONNX
# ---------------------------------------------------------------------------

def run_bass_dettato() -> None:
    """Run Dettato transcriber on the 6 bass stems (requires .cache/eval-dettato/venv)."""
    import torch
    from dettato_eval import ensure_weights, serialize_transcriber_notes
    from dettato import audio as det_audio
    from dettato.grouper import retune
    from dettato.transcriber import Transcriber

    OUT_DIR.mkdir(parents=True, exist_ok=True)
    ensure_weights()
    device = "cuda" if torch.cuda.is_available() else "cpu"
    transcriber = Transcriber.from_pretrained(device)
    meta_all = {}
    for song in BASS_SONGS:
        sid = song["id"]
        out_path = OUT_DIR / f"bass_{sid}_dettato.json"
        audio_path = Path(song["audio"])
        loaded = det_audio.load(str(audio_path))
        x16 = loaded.at(16000)
        audio_sec = len(x16) / 16000.0
        _, _, shift, ratio = retune.ratio(x16)
        y16 = retune.resample(x16, ratio) if shift else x16
        if device == "cuda":
            torch.cuda.empty_cache()
            torch.cuda.reset_peak_memory_stats()
            torch.cuda.synchronize()
        t0 = time.perf_counter()
        maps, _ = transcriber.run(y16, hop_frac=0.25, batch=2, taps=(), buf_device="cpu")
        res = transcriber.notes(maps)
        if device == "cuda":
            torch.cuda.synchronize()
        elapsed = time.perf_counter() - t0
        peak_mb = (torch.cuda.max_memory_allocated() / (1024 * 1024)) if device == "cuda" else 0.0
        notes = serialize_transcriber_notes(res)
        out_path.write_text(json.dumps(notes), encoding="utf-8")
        meta_all[sid] = {
            "audio_sec": round(audio_sec, 2),
            "elapsed_sec": round(elapsed, 2),
            "peak_vram_mb": round(peak_mb, 1),
            "n_notes": len(notes),
        }
        print(f"[dettato-bass] {sid:12s} audio={audio_sec:6.1f}s time={elapsed:5.2f}s "
              f"vram={peak_mb:6.1f}MB notes={len(notes)}")
    (OUT_DIR / "bass_dettato_meta.json").write_text(json.dumps(meta_all, indent=2), encoding="utf-8")


def _transcribe_crnn(transcriber, audio_path: Path, source_name: str, device: str) -> tuple[list[dict[str, Any]], dict[str, Any]]:
    import torch
    audio, sr = load_audio_mono_16k(audio_path)
    audio_sec = len(audio) / float(sr)
    if device == "cuda":
        torch.cuda.empty_cache()
        torch.cuda.reset_peak_memory_stats()
        torch.cuda.synchronize()
    t0 = time.perf_counter()
    res = transcriber.transcribe(audio, None)
    if device == "cuda":
        torch.cuda.synchronize()
    elapsed = time.perf_counter() - t0
    peak_mb = (torch.cuda.max_memory_allocated() / (1024 * 1024)) if device == "cuda" else 0.0

    onset_map = res["output_dict"]["reg_onset_output"]
    frame_map = res["output_dict"]["frame_output"]
    fps = transcriber.frames_per_second
    t_len = onset_map.shape[0]
    notes = []
    for ev in res["est_note_events"]:
        on = float(ev["onset_time"])
        off = max(float(ev["offset_time"]), on + 0.01)
        pitch = int(ev["midi_note"])
        key_idx = pitch - 21
        conf = 0.5
        if 0 <= key_idx < onset_map.shape[1] and t_len > 0:
            f0 = int(round(on * fps))
            lo = max(0, f0 - 2)
            hi = min(t_len, f0 + 3)
            on_peak = float(onset_map[lo:hi, key_idx].max()) if hi > lo else 0.0
            f1 = min(t_len, max(f0 + 1, int(round(off * fps))))
            fr_mean = float(frame_map[max(0, min(f0, t_len - 1)):f1, key_idx].mean()) if f1 > f0 else on_peak
            conf = max(0.0, min(1.0, on_peak))
        else:
            on_peak = conf
            fr_mean = conf
        notes.append({
            "onset": round(on, 4),
            "offset": round(off, 4),
            "pitch": pitch,
            "velocity": int(ev.get("velocity", 80)),
            "conf": round(conf, 6),
            "frame_conf": round(max(0.0, min(1.0, fr_mean)), 6),
            "sources": [source_name],
            "flags": [],
        })
    notes.sort(key=lambda n: (n["onset"], n["pitch"], n["offset"]))
    meta = {
        "audio_sec": round(audio_sec, 2),
        "elapsed_sec": round(elapsed, 2),
        "peak_vram_mb": round(peak_mb, 1),
        "n_notes": len(notes),
    }
    return notes, meta


def run_gaps_filobass() -> None:
    """Run GAPS (guitar + bass) and FiloBass (bass) on GPU (requires .cache/eval-gaps/venv)."""
    import torch
    from piano_transcription_inference import PianoTranscription

    OUT_DIR.mkdir(parents=True, exist_ok=True)
    device = "cuda" if torch.cuda.is_available() else "cpu"
    meta_all: dict[str, Any] = {"gaps_guitar": {}, "gaps_bass": {}, "filobass_bass": {}}

    print("=== Loading GAPS (guitar-gaps.pth) ===")
    gaps = PianoTranscription(
        model_type="Regress_onset_offset_frame_velocity_CRNN",
        checkpoint_path=str(WEIGHTS_DIR / "guitar-gaps.pth"),
        device=device,
        batch_size=4,
    )
    for song in SONGS:
        sid = song["id"]
        audio_path = Path(song["dir"]) / "stems" / "guitar.wav"
        notes, meta = _transcribe_crnn(gaps, audio_path, "gaps", device)
        (OUT_DIR / f"guitar_{sid}_gaps.json").write_text(json.dumps(notes), encoding="utf-8")
        meta_all["gaps_guitar"][sid] = meta
        print(f"[gaps-guitar] {sid:12s} audio={meta['audio_sec']:6.1f}s time={meta['elapsed_sec']:5.2f}s "
              f"vram={meta['peak_vram_mb']:6.1f}MB notes={meta['n_notes']}")

    for song in BASS_SONGS:
        sid = song["id"]
        audio_path = Path(song["audio"])
        notes, meta = _transcribe_crnn(gaps, audio_path, "gaps", device)
        (OUT_DIR / f"bass_{sid}_gaps_raw.json").write_text(json.dumps(notes), encoding="utf-8")
        meta_all["gaps_bass"][sid] = meta
        print(f"[gaps-bass]   {sid:12s} audio={meta['audio_sec']:6.1f}s time={meta['elapsed_sec']:5.2f}s "
              f"vram={meta['peak_vram_mb']:6.1f}MB notes={meta['n_notes']}")

    del gaps
    gc.collect()
    if device == "cuda":
        torch.cuda.empty_cache()

    print("=== Loading FiloBass (filobass_20000_iterations.pth) ===")
    filo = PianoTranscription(
        model_type="Regress_onset_offset_frame_velocity_CRNN",
        checkpoint_path=str(WEIGHTS_DIR / "filobass_20000_iterations.pth"),
        device=device,
        batch_size=4,
    )
    for song in BASS_SONGS:
        sid = song["id"]
        audio_path = Path(song["audio"])
        notes, meta = _transcribe_crnn(filo, audio_path, "filobass", device)
        (OUT_DIR / f"bass_{sid}_filobass_raw.json").write_text(json.dumps(notes), encoding="utf-8")
        meta_all["filobass_bass"][sid] = meta
        print(f"[filobass]    {sid:12s} audio={meta['audio_sec']:6.1f}s time={meta['elapsed_sec']:5.2f}s "
              f"vram={meta['peak_vram_mb']:6.1f}MB notes={meta['n_notes']}")

    (OUT_DIR / "crnn_meta.json").write_text(json.dumps(meta_all, indent=2), encoding="utf-8")


# ---------------------------------------------------------------------------
# Dettato ONNX reference decode + parity check
# ---------------------------------------------------------------------------

def _dettato_peaks(p: np.ndarray, th: float) -> np.ndarray:
    left = np.vstack([np.full((1, p.shape[1]), -1.0, dtype=p.dtype), p[:-1]])
    right = np.vstack([p[1:], np.full((1, p.shape[1]), -1.0, dtype=p.dtype)])
    return (p >= th) & (p > left) & (p >= right)


def _dettato_refine(p: np.ndarray, t: int, l: int) -> float:
    t_len = p.shape[0]
    c = float(p[t, l])
    a = float(p[t - 1, l]) if t > 0 else c
    b = float(p[t + 1, l]) if t + 1 < t_len else c
    den = 2.0 * (c - min(a, b))
    if den <= 1e-6:
        return 0.0
    return float(np.clip((b - a) / den, -0.5, 0.5))


def _dettato_decode_voice(on: np.ndarray, fr: np.ndarray, off: np.ndarray, hop: float = 0.02,
                          on_th: float = 0.25, off_th: float = 0.3, fr_th: float = 0.4,
                          fr_low_frames: int = 2, on_nms: int = 3, min_dur: float = 0.02,
                          off_min_frames: int = 2) -> list[dict[str, Any]]:
    t_len, n_keys = on.shape
    pk_on = _dettato_peaks(on, on_th)
    pk_off = _dettato_peaks(off, off_th)
    low = fr < fr_th
    run = low.copy()
    for k in range(1, fr_low_frames):
        run[:t_len - k] &= low[k:]
    notes = []
    for l in range(n_keys):
        ons = np.nonzero(pk_on[:, l])[0]
        if len(ons) == 0:
            continue
        if on_nms > 0 and len(ons) > 1:
            keep = np.ones(len(ons), dtype=bool)
            for oi in np.argsort(-on[ons, l]):
                if not keep[oi]:
                    continue
                close = np.abs(ons - ons[oi]) <= on_nms
                close[oi] = False
                keep &= ~close
            ons = ons[keep]
        offs = np.nonzero(pk_off[:, l])[0]
        lows = np.nonzero(run[:, l])[0]
        for i, t0 in enumerate(ons):
            u0 = t0 + _dettato_refine(on, int(t0), l)
            nxt = int(ons[i + 1]) if i + 1 < len(ons) else t_len
            j = int(np.searchsorted(lows, t0 + 1))
            e_fr = int(lows[j]) if j < len(lows) else t_len
            j = int(np.searchsorted(offs, t0 + off_min_frames))
            e_off = int(offs[j]) if j < len(offs) else t_len
            if e_off < t_len and e_off <= min(e_fr, nxt):
                u1 = e_off + _dettato_refine(off, e_off, l)
            elif e_fr <= nxt:
                u1 = e_fr - 0.5
            else:
                u1 = nxt + (_dettato_refine(on, nxt, l) if nxt < t_len else 0.0)
            on_s = u0 * hop
            off_s = max(u1 * hop, on_s + min_dur)
            t_idx = int(min(max(round(u0), 0), t_len - 1))
            notes.append({
                "onset": float(on_s),
                "offset": float(off_s),
                "pitch": int(21 + l),
                "conf": float(on[t_idx, l]),
                "sources": ["dettato_onnx"],
                "flags": [],
            })
    return notes


def run_dettato_onnx_array(sess, audio_16k: np.ndarray, hop_frac: float = 0.25) -> list[dict[str, Any]]:
    sr = 16000
    hop = 0.02
    win_samples = 128000
    fw = 400
    n = len(audio_16k)
    t_len = int(math.ceil(n / sr / hop))
    step = max(1, int(round(win_samples * hop_frac)))
    pad = win_samples // 2
    g_pad = int(round(pad / sr / hop))
    starts = list(range(0, n + pad, step))
    x_all = np.concatenate([
        np.zeros(pad, np.float32),
        audio_16k.astype(np.float32),
        np.zeros(pad + win_samples, np.float32),
    ])
    hann = np.hanning(fw + 2)[1:-1].astype(np.float32)
    acc = np.zeros((6, t_len, 88), dtype=np.float32)
    wsum = np.zeros(t_len, dtype=np.float32)
    in_name = sess.get_inputs()[0].name
    for s0 in starts:
        chunk = x_all[s0:s0 + win_samples][None, :]
        maps = sess.run(None, {in_name: chunk})[0][0]  # (6, 400, 88)
        g0 = int(round(s0 / sr / hop)) - g_pad
        a, b = max(0, g0), min(t_len, g0 + fw)
        if b <= a:
            continue
        wt = hann[a - g0:b - g0]
        acc[:, a:b, :] += maps[:, a - g0:b - g0, :] * wt[None, :, None]
        wsum[a:b] += wt
    acc /= np.maximum(wsum, 1e-6)[None, :, None]
    notes = _dettato_decode_voice(acc[0], acc[1], acc[2], hop=hop, on_th=0.25)
    notes += _dettato_decode_voice(acc[3], acc[4], acc[5], hop=hop, on_th=0.30)
    notes.sort(key=lambda r: (r["onset"], r["offset"], r["pitch"]))
    return notes


def check_onnx_parity() -> None:
    import onnxruntime as ort

    OUT_DIR.mkdir(parents=True, exist_ok=True)
    onnx_path = WEIGHTS_DIR / "transcriber.onnx"
    providers = ort.get_available_providers()
    print("ONNX Runtime providers:", providers)
    so = ort.SessionOptions()
    so.intra_op_num_threads = 8
    sess = ort.InferenceSession(str(onnx_path), sess_options=so, providers=["CPUExecutionProvider"])

    # Compare on Neo-Aspect guitar 30-90s (run on 0-95s so boundary matches cleanly)
    audio, sr = load_audio_mono_16k(Path("out/neo-guitar-pc/stems/guitar.wav"))
    clip = audio[:95 * sr]
    ref = slice_window_ref(load_ref_guitar(Path("out/reference/neo.json"), 0.172125), (30.0, 90.0))
    pt_all = load_notes_json(DETTATO_OUT_DIR / "neo_guitar_transcriber.json")
    pt_win = slice_window_notes(pt_all, (30.0, 90.0))
    _, pt_m = match_vs_ref(ref, pt_win)

    out = {"providers": providers, "pytorch_neo_30_90": pt_m, "onnx": {}}
    for hop_frac in (0.25, 0.50):
        t0 = time.perf_counter()
        onnx_notes = run_dettato_onnx_array(sess, clip, hop_frac=hop_frac)
        elapsed = time.perf_counter() - t0
        win_notes = slice_window_notes(onnx_notes, (30.0, 90.0))
        _, m_ref = match_vs_ref(ref, win_notes)
        pairs = match_notes_go(pt_win, win_notes, tolerance=0.05)
        agree_p = len(pairs) / len(win_notes) if win_notes else 0.0
        agree_r = len(pairs) / len(pt_win) if pt_win else 0.0
        agree_f = 2 * agree_p * agree_r / (agree_p + agree_r) if (agree_p + agree_r) > 0 else 0.0
        out["onnx"][f"hop_{hop_frac}"] = {
            "clip_sec": 95.0,
            "cpu_elapsed_sec": round(elapsed, 2),
            "est_300s_cpu_sec": round(elapsed * (300.0 / 95.0), 1),
            "vs_ref_30_90": m_ref,
            "vs_pytorch_30_90": {"matched": len(pairs), "pt": len(pt_win), "onnx": len(win_notes), "f1": round(agree_f, 4)},
        }
        print(f"[onnx hop={hop_frac}] 95s CPU={elapsed:.2f}s (~{elapsed*300/95:.1f}s/5m) "
              f"vs_ref F1={m_ref['f']:.4f} (PT={pt_m['f']:.4f}) vs_PT F1={agree_f:.4f}")

    (OUT_DIR / "onnx_parity.json").write_text(json.dumps(out, indent=2), encoding="utf-8")


# ---------------------------------------------------------------------------
# Unified consensus / confidence evaluator
# ---------------------------------------------------------------------------

def eval_pair_set(
    items: list[dict[str, Any]],
    label: str,
    neo_window: bool = False,
) -> dict[str, Any]:
    """Evaluate a set of songs where each item has {id, name, ref, primary, secondary}."""
    per_song = {}
    pooled_counts = {k: [0, 0, 0] for k in ("prim", "sec", "union", "inter")}
    pooled_p_groups = {"agreed": [0, 0], "primary_only": [0, 0]}
    pooled_u_groups = {"agreed": [0, 0], "primary_only": [0, 0], "secondary_only": [0, 0]}
    p_cons_scores, p_sec_scores, p_votes_sec_scores, p_labels = [], [], [], []
    s_scores, s_labels = [], []
    drop_p_sec, drop_p_votes_sec = [], []
    neo_30_90 = None

    for it in items:
        sid = it["id"]
        ref = it["ref"]
        prim = it["primary"]
        sec = it["secondary"]
        cons = run_consensus_go(prim, sec, tolerance=TOL)
        p_corr, p_m = match_vs_ref(ref, cons["primary_annotated"])
        u_corr, u_m = match_vs_ref(ref, cons["union"])
        _, i_m = match_vs_ref(ref, cons["intersection"])
        s_corr, s_m = match_vs_ref(ref, sec)
        for key, m in (("prim", p_m), ("sec", s_m), ("union", u_m), ("inter", i_m)):
            pooled_counts[key][0] += m["tp"]
            pooled_counts[key][1] += m["n_est"]
            pooled_counts[key][2] += m["n_ref"]

        p_grps = {}
        for grp in ("agreed", "primary_only"):
            idxs = [i for i, n in enumerate(cons["primary_annotated"]) if n["group"] == grp]
            c = int(p_corr[idxs].sum()) if idxs else 0
            p_grps[grp] = {"correct": c, "count": len(idxs), "rate": (c / len(idxs)) if idxs else None}
            pooled_p_groups[grp][0] += c
            pooled_p_groups[grp][1] += len(idxs)

        u_grps = {}
        for grp in ("agreed", "primary_only", "secondary_only"):
            idxs = [i for i, n in enumerate(cons["union"]) if n["group"] == grp]
            c = int(u_corr[idxs].sum()) if idxs else 0
            u_grps[grp] = {"correct": c, "count": len(idxs), "rate": (c / len(idxs)) if idxs else None}
            pooled_u_groups[grp][0] += c
            pooled_u_groups[grp][1] += len(idxs)

        sc_cons = np.array([n["conf"] for n in cons["primary_annotated"]], dtype=float)
        sc_sec = np.array([n["sec_conf"] for n in cons["primary_annotated"]], dtype=float)
        sc_vsec = np.array([
            (extract_pitch_votes(n) / 3.0) * (0.5 + 0.5 * n["sec_conf"])
            for n in cons["primary_annotated"]
        ], dtype=float)
        sc_s = np.array([n["conf"] for n in sec], dtype=float)

        p_cons_scores.extend(sc_cons.tolist())
        p_sec_scores.extend(sc_sec.tolist())
        p_votes_sec_scores.extend(sc_vsec.tolist())
        p_labels.extend(p_corr.tolist())
        s_scores.extend(sc_s.tolist())
        s_labels.extend(s_corr.tolist())

        drop_p_sec.append((ref, cons["primary_annotated"], sc_sec))
        drop_p_votes_sec.append((ref, cons["primary_annotated"], sc_vsec))

        per_song[sid] = {
            "name": it["name"],
            "prim": p_m,
            "sec": s_m,
            "union": u_m,
            "inter": i_m,
            "primary_groups": p_grps,
            "union_groups": u_grps,
            "auc_prim_sec_or_0": roc_auc(sc_sec, p_corr),
            "auc_prim_fused": roc_auc(sc_vsec, p_corr),
            "auc_sec_own": roc_auc(sc_s, s_corr),
        }
        if neo_window and sid == "neo":
            rw = slice_window_ref(ref, (30.0, 90.0))
            _, mpw = match_vs_ref(rw, slice_window_notes(cons["primary_annotated"], (30.0, 90.0)))
            _, muw = match_vs_ref(rw, slice_window_notes(cons["union"], (30.0, 90.0)))
            _, msw = match_vs_ref(rw, slice_window_notes(sec, (30.0, 90.0)))
            neo_30_90 = {"prim": mpw, "union": muw, "sec": msw}

    p_sec_arr = np.array(p_sec_scores)
    p_vsec_arr = np.array(p_votes_sec_scores)
    p_lbl_arr = np.array(p_labels)
    s_arr = np.array(s_scores)
    s_lbl_arr = np.array(s_labels)

    return {
        "label": label,
        "per_song": per_song,
        "neo_30_90": neo_30_90,
        "pooled": {
            "prim": prf_from_counts(*pooled_counts["prim"]),
            "sec": prf_from_counts(*pooled_counts["sec"]),
            "union": prf_from_counts(*pooled_counts["union"]),
            "inter": prf_from_counts(*pooled_counts["inter"]),
            "primary_groups": {
                g: {"correct": c, "count": n, "rate": (c / n) if n else None}
                for g, (c, n) in pooled_p_groups.items()
            },
            "union_groups": {
                g: {"correct": c, "count": n, "rate": (c / n) if n else None}
                for g, (c, n) in pooled_u_groups.items()
            },
            "auc_prim_sec_or_0": roc_auc(p_sec_arr, p_lbl_arr),
            "bins_prim_sec_or_0": binned_correctness(p_sec_arr, p_lbl_arr),
            "auc_prim_fused": roc_auc(p_vsec_arr, p_lbl_arr),
            "bins_prim_fused": binned_correctness(p_vsec_arr, p_lbl_arr),
            "auc_sec_own": roc_auc(s_arr, s_lbl_arr),
            "bins_sec_own": binned_correctness(s_arr, s_lbl_arr),
            "best_drop_prim_sec": best_drop_curve(drop_p_sec),
            "best_drop_prim_fused": best_drop_curve(drop_p_votes_sec),
        },
    }


def score_all() -> None:
    OUT_DIR.mkdir(parents=True, exist_ok=True)
    baseline = verify_baseline()
    print("=== Baseline Verification ===")
    print(f"  neo-split 30-90s F1 = {baseline.get('neo_split_30_90', {}).get('f', 0):.4f}, "
          f"whole F1 = {baseline.get('neo_split_whole', {}).get('f', 0):.4f}")
    print(f"  neo-guitar-pc 30-90s F1 = {baseline.get('neo_final_30_90', {}).get('f', 0):.4f}, "
          f"whole F1 = {baseline.get('neo_final_whole', {}).get('f', 0):.4f}")

    results: dict[str, Any] = {"baseline": baseline, "guitar": {}, "bass": {}}

    # ---------------- GUITAR (4 songs) ----------------
    guitar_refs = {s["id"]: load_ref_guitar(Path(s["ref"]), s["offset"]) for s in SONGS}
    guitar_raw_mus = {s["id"]: load_notes_json(Path(s["dir"]) / "notes" / "raw_muscriptor_medium_guitar.json") for s in SONGS}

    guitar_secondaries = {
        "basic_pitch": {s["id"]: load_notes_json(Path(s["dir"]) / "notes" / "raw_basic_pitch_guitar.json") for s in SONGS},
        "dettato_transcriber": {s["id"]: load_notes_json(DETTATO_OUT_DIR / f"{s['id']}_guitar_transcriber.json") for s in SONGS},
        "dettato_evidence": {s["id"]: load_notes_json(DETTATO_OUT_DIR / f"{s['id']}_guitar_evidence.json") for s in SONGS},
        "gaps": {s["id"]: load_notes_json(OUT_DIR / f"guitar_{s['id']}_gaps.json") for s in SONGS},
    }

    print("\n=== GUITAR (4 songs pooled) ===")
    for sec_name, sec_map in guitar_secondaries.items():
        key = f"mus_vs_{sec_name}"
        items = [
            {"id": s["id"], "name": s["name"], "ref": guitar_refs[s["id"]],
             "primary": guitar_raw_mus[s["id"]], "secondary": sec_map[s["id"]]}
            for s in SONGS
        ]
        res = eval_pair_set(items, key, neo_window=True)
        results["guitar"][key] = res
        p = res["pooled"]
        bd_s = p["best_drop_prim_sec"]["best"]
        bd_f = p["best_drop_prim_fused"]["best"]
        print(
            f"  {key:28s} | Prim={p['prim']['f']:.4f} Sec={p['sec']['f']:.4f} Union={p['union']['f']:.4f} "
            f"| Ag={p['primary_groups']['agreed']['rate']:.3f}({p['primary_groups']['agreed']['count']}) "
            f"Unc={p['primary_groups']['primary_only']['rate']:.3f}({p['primary_groups']['primary_only']['count']}) "
            f"SecOnly={p['union_groups']['secondary_only']['rate']:.3f} "
            f"| AUC(sec)={p['auc_prim_sec_or_0']:.4f} AUC(fused)={p['auc_prim_fused']:.4f} "
            f"| Drop(sec)={bd_s['f']:.4f}@{bd_s['threshold']:.2f} Drop(fused)={bd_f['f']:.4f}@{bd_f['threshold']:.2f}"
        )

    # ---------------- BASS (6 songs) ----------------
    bass_refs = {s["id"]: load_ref_bass(s) for s in BASS_SONGS}
    bass_audio = {s["id"]: load_audio_mono_16k(Path(s["audio"])) for s in BASS_SONGS}
    bass_mus_raw = {s["id"]: load_muscriptor_raw_events(MUS_BASS_DIR / f"notes_{s['id']}.json", "bass") for s in BASS_SONGS}
    bass_gaps_raw = {s["id"]: load_notes_json(OUT_DIR / f"bass_{s['id']}_gaps_raw.json") for s in BASS_SONGS}
    bass_filo_raw = {s["id"]: load_notes_json(OUT_DIR / f"bass_{s['id']}_filobass_raw.json") for s in BASS_SONGS}
    bass_dettato_raw = {s["id"]: load_notes_json(OUT_DIR / f"bass_{s['id']}_dettato.json") for s in BASS_SONGS}

    # Build variants with octave correction & lowest-simultaneous filter
    bass_variants: dict[str, dict[str, list[dict[str, Any]]]] = {
        "mus_raw": bass_mus_raw,
        "mus_oct2": {},
        "mus_oct2_mono": {},
        "mus_mono": {},
        "gaps_raw": bass_gaps_raw,
        "gaps_oct2": {},
        "gaps_oct2_mono": {},
        "filo_raw": bass_filo_raw,
        "filo_mono": {},
        "filo_oct2_mono": {},
        "dettato_raw": bass_dettato_raw,
        "dettato_mono": {},
        "dettato_oct2_mono": {},
    }
    oct_drops: dict[str, dict[str, int]] = {}
    for s in BASS_SONGS:
        sid = s["id"]
        aud, sr = bass_audio[sid]
        m_oct, m_d = apply_bass_octave_correction(bass_mus_raw[sid], aud, sr, ratio_thresh=0.02)
        g_oct, g_d = apply_bass_octave_correction(bass_gaps_raw[sid], aud, sr, ratio_thresh=0.02)
        f_oct, f_d = apply_bass_octave_correction(bass_filo_raw[sid], aud, sr, ratio_thresh=0.02)
        d_oct, d_d = apply_bass_octave_correction(bass_dettato_raw[sid], aud, sr, ratio_thresh=0.02)
        oct_drops[sid] = {"mus": m_d, "gaps": g_d, "filo": f_d, "dettato": d_d}

        bass_variants["mus_oct2"][sid] = m_oct
        bass_variants["mus_mono"][sid] = keep_lowest_simultaneous(bass_mus_raw[sid], 0.05)
        bass_variants["mus_oct2_mono"][sid] = keep_lowest_simultaneous(m_oct, 0.05)
        bass_variants["gaps_oct2"][sid] = g_oct
        bass_variants["gaps_oct2_mono"][sid] = keep_lowest_simultaneous(g_oct, 0.05)
        bass_variants["filo_mono"][sid] = keep_lowest_simultaneous(bass_filo_raw[sid], 0.05)
        bass_variants["filo_oct2_mono"][sid] = keep_lowest_simultaneous(f_oct, 0.05)
        bass_variants["dettato_mono"][sid] = keep_lowest_simultaneous(bass_dettato_raw[sid], 0.05)
        bass_variants["dettato_oct2_mono"][sid] = keep_lowest_simultaneous(d_oct, 0.05)

    print("\n=== BASS STANDALONE (6 songs: Ringing + 5 Slakh, 4807 ref notes) ===")
    standalone_summary = {}
    for vname, vmap in bass_variants.items():
        per_s = {}
        tp_sum = est_sum = ref_sum = oct_up_sum = oct_dn_sum = 0
        for s in BASS_SONGS:
            sid = s["id"]
            ref = bass_refs[sid]
            est = vmap[sid]
            _, m = match_vs_ref(ref, est)
            oe = count_octave_errors(ref, est)
            per_s[sid] = {**m, **oe}
            tp_sum += m["tp"]
            est_sum += m["n_est"]
            ref_sum += m["n_ref"]
            oct_up_sum += oe["oct_up_err"]
            oct_dn_sum += oe["oct_down_err"]
        pooled = {**prf_from_counts(tp_sum, est_sum, ref_sum), "oct_up_err": oct_up_sum, "oct_dn_err": oct_dn_sum}
        standalone_summary[vname] = {"per_song": per_s, "pooled": pooled}
        ring = per_s["ringing"]
        print(
            f"  {vname:18s} | Pool F1={pooled['f']:.4f} (P={pooled['p']:.3f} R={pooled['r']:.3f} "
            f"n={pooled['n_est']:5d} +12={oct_up_sum:4d} -12={oct_dn_sum:3d}) "
            f"| Ringing F1={ring['f']:.4f} (+12={ring['oct_up_err']:3d})"
        )
    results["bass"]["standalone"] = standalone_summary
    results["bass"]["octave_drops"] = oct_drops

    # Also check Slakh-only pooled vs Ringing separately for top models & second-opinion pairs
    print("\n=== BASS SECOND-OPINION CONSENSUS (6 songs pooled, MuScriptor raw & oct2 primary) ===")
    bass_consensus_res = {}
    for prim_name in ("mus_raw", "mus_oct2", "mus_oct2_mono"):
        for sec_name in ("gaps_oct2_mono", "filo_raw", "filo_mono", "dettato_raw", "dettato_mono"):
            key = f"{prim_name}_vs_{sec_name}"
            items = [
                {"id": s["id"], "name": s["name"], "ref": bass_refs[s["id"]],
                 "primary": bass_variants[prim_name][s["id"]], "secondary": bass_variants[sec_name][s["id"]]}
                for s in BASS_SONGS
            ]
            res = eval_pair_set(items, key, neo_window=False)
            bass_consensus_res[key] = res
            p = res["pooled"]
            bd = p["best_drop_prim_sec"]["best"]
            print(
                f"  {key:32s} | Prim={p['prim']['f']:.4f} Sec={p['sec']['f']:.4f} Union={p['union']['f']:.4f} "
                f"| Ag={p['primary_groups']['agreed']['rate']:.3f} Unc={p['primary_groups']['primary_only']['rate']:.3f} "
                f"SecOnly={p['union_groups']['secondary_only']['rate']:.3f} "
                f"| AUC(sec)={p['auc_prim_sec_or_0']:.4f} | BestDrop={bd['f']:.4f}@{bd['threshold']:.2f}"
            )
    results["bass"]["consensus"] = bass_consensus_res

    (OUT_DIR / "phase1_results.json").write_text(json.dumps(results, indent=2), encoding="utf-8")
    print(f"\nSaved full Phase 1 results to {OUT_DIR / 'phase1_results.json'}")


def main() -> None:
    parser = argparse.ArgumentParser()
    parser.add_argument("--run-bass-dettato", action="store_true")
    parser.add_argument("--run-gaps-filobass", action="store_true")
    parser.add_argument("--check-onnx-parity", action="store_true")
    parser.add_argument("--score", action="store_true")
    args = parser.parse_args()

    if args.run_bass_dettato:
        run_bass_dettato()
    if args.run_gaps_filobass:
        run_gaps_filobass()
    if args.check_onnx_parity:
        check_onnx_parity()
    if args.score:
        score_all()


if __name__ == "__main__":
    main()
