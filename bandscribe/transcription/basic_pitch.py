"""Spotify Basic Pitch through ONNX Runtime, following the Basic Pitch 0.4.0 decoder."""

from __future__ import annotations

import math
import time

import numpy as np
from scipy.signal import argrelmax

from bandscribe.models.download import ensure_model
from bandscribe.runtime import bsdsp
from bandscribe.transcription.base import (
    FAMILY_RANGE,
    Note,
    Transcriber,
    TranscriberUnavailable,
    sort_notes,
    to_mono,
)

MODEL_ID = "basic_pitch"
SAMPLE_RATE = 22050
FRAME_HOP = 256
WINDOW_SAMPLES = SAMPLE_RATE * 2 - FRAME_HOP
TRIM_FRAMES = 15
WINDOW_HOP = WINDOW_SAMPLES - 2 * TRIM_FRAMES * FRAME_HOP
WINDOW_FRAMES = 2 * (SAMPLE_RATE // FRAME_HOP)
FIRST_PITCH = 21
ENERGY_TOLERANCE = 11
OUTPUT_NAMES = ["StatefulPartitionedCall:1", "StatefulPartitionedCall:2"]


def _activations(model, audio: np.ndarray, sr: int) -> tuple[np.ndarray, np.ndarray]:
    samples = bsdsp.resample(audio, sr, SAMPLE_RATE)
    length = math.ceil(len(audio) * SAMPLE_RATE / sr)
    total_frames = int(length * ((SAMPLE_RATE // FRAME_HOP) / SAMPLE_RATE))
    lead = TRIM_FRAMES * FRAME_HOP
    padded = np.zeros(lead + length + WINDOW_SAMPLES, dtype=np.float32)
    padded[lead:lead + len(samples)] = samples
    frames, onsets = [], []
    for start in range(0, lead + length, WINDOW_HOP):
        window = padded[start:start + WINDOW_SAMPLES].reshape(1, WINDOW_SAMPLES, 1)
        frame, onset = model.run(OUTPUT_NAMES, {"serving_default_input_2:0": window})
        frames.append(frame[0, TRIM_FRAMES:-TRIM_FRAMES])
        onsets.append(onset[0, TRIM_FRAMES:-TRIM_FRAMES])
    return np.concatenate(frames)[:total_frames], np.concatenate(onsets)[:total_frames]


def _frame_time(frame: int) -> float:
    correction = (FRAME_HOP / SAMPLE_RATE) * (WINDOW_FRAMES - WINDOW_SAMPLES / FRAME_HOP)
    return frame * FRAME_HOP / SAMPLE_RATE - (frame // WINDOW_FRAMES) * (correction + 0.0018)


def _decode(frames: np.ndarray, onsets: np.ndarray, onset_threshold: float,
            frame_threshold: float, minimum_frames: int, max_pitch: int):
    count, bins = frames.shape
    if count < 3:
        return
    max_hz = 440 * 2 ** ((max_pitch + 0.5 - 69) / 12)
    max_midi = 69 + 12 * np.log2(max_hz / 440)
    cutoff = int(np.rint(max_midi - FIRST_PITCH))
    frames[:, cutoff:] = 0
    onsets[:, cutoff:] = 0
    rise = np.zeros_like(frames, dtype=np.float64)
    amplitudes = frames.astype(np.float64)
    rise[2:] = np.maximum(0, np.minimum(amplitudes[2:] - amplitudes[1:-1],
                                       amplitudes[2:] - amplitudes[:-2]))
    if peak_rise := rise.max():
        onsets = np.maximum(onsets, onsets.max() * rise / peak_rise)
    times, pitches = argrelmax(onsets, axis=0)
    active = onsets[times, pitches] >= onset_threshold
    energy = amplitudes
    for start, pitch in zip(times[active][::-1], pitches[active][::-1], strict=True):
        end, gap = start + 1, 0
        while end < count - 1 and gap < ENERGY_TOLERANCE:
            gap = gap + 1 if energy[end, pitch] < frame_threshold else 0
            end += 1
        end -= gap
        if end - start > minimum_frames:
            energy[start:end, max(0, pitch - 1):pitch + 2] = 0
            yield start, end, pitch + FIRST_PITCH, frames[start:end, pitch].mean()

    candidates = np.flatnonzero(energy.ravel() > frame_threshold)
    order = np.argsort(-energy.ravel()[candidates], kind="stable")
    for index in candidates[order]:
        centre, pitch = divmod(index, bins)
        if energy[centre, pitch] <= frame_threshold:
            continue
        energy[centre, pitch] = 0
        neighbours = slice(max(0, pitch - 1), pitch + 2)
        ends = []
        for direction in (1, -1):
            cursor, gap = centre + direction, 0
            while 0 < cursor < count - 1 and gap < ENERGY_TOLERANCE:
                gap = gap + 1 if energy[cursor, pitch] < frame_threshold else 0
                energy[cursor, neighbours] = 0
                cursor += direction
            ends.append(cursor - direction * (1 + gap))
        end, start = ends
        if end - start > minimum_frames:
            yield start, end, pitch + FIRST_PITCH, frames[start:end, pitch].mean()


class BasicPitchTranscriber(Transcriber):
    name = MODEL_ID

    def __init__(self, onset_threshold: float = 0.5, frame_threshold: float = 0.3,
                 minimum_note_ms: float = 58.0) -> None:
        self.onset_threshold = onset_threshold
        self.frame_threshold = frame_threshold
        self.minimum_note_ms = minimum_note_ms
        self._model = None
        self.model_sha256: str | None = None

    def _load(self):
        if self._model is None:
            import onnxruntime as ort

            try:
                path, self.model_sha256 = ensure_model(MODEL_ID)["nmp.onnx"]
            except (OSError, RuntimeError) as exc:
                raise TranscriberUnavailable(f"Basic Pitch: {exc}") from exc
            self._model = ort.InferenceSession(str(path), providers=["CPUExecutionProvider"])
        return self._model

    def transcribe(self, audio: np.ndarray, sr: int, instrument: str) -> list[Note]:
        if instrument == "drums":
            raise ValueError("Basic Pitch is a pitched-note model; it cannot transcribe drums")
        model = self._load()
        started = time.perf_counter()
        family = instrument if instrument in FAMILY_RANGE else "other"
        lo, hi = FAMILY_RANGE[family]
        frames, onsets = _activations(model, to_mono(audio), sr)
        minimum_frames = round(self.minimum_note_ms / 1000 * (SAMPLE_RATE / FRAME_HOP))
        events = _decode(frames, onsets, self.onset_threshold, self.frame_threshold,
                         minimum_frames, hi)
        notes = []
        for start, end, pitch, amplitude in events:
            if not lo <= pitch <= hi:
                continue
            amp = float(min(1.0, max(0.0, amplitude)))
            notes.append(Note(_frame_time(start), _frame_time(end), int(pitch),
                              velocity=int(min(127, max(1, round(amp * 127)))), conf=amp,
                              sources=(MODEL_ID,), instrument=family))
        self.last_run = {"device": "cpu (onnxruntime)", "peak_vram_gb": 0.0, "oom_retries": 0,
                         "seconds": round(time.perf_counter() - started, 2), "jobs": 1}
        return sort_notes(notes)
