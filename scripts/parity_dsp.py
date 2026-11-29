"""Compare bsdsp (native/bsdsp) with librosa 0.11 / python-soxr on real and edge-case signals.

Needs the dev environment (librosa, soxr). Prints one line per case and exits 1 when a case is
outside its tolerance. Errors are relative to the reference's peak magnitude.

    .venv/Scripts/python scripts/parity_dsp.py [path/to/stem.wav]
"""

from __future__ import annotations

import sys
import time
from pathlib import Path

import librosa
import numpy as np
import soundfile as sf
import soxr

from bandscribe.runtime import bsdsp

ROOT = Path(__file__).resolve().parent.parent
DEFAULT_STEM = ROOT / "out" / "neo-guitar-pc" / "stems" / "guitar.wav"
TOL = {"resample": 1e-6, "pitch_shift": 1e-4, "mel": 1e-5, "chroma": 1e-4, "chroma_cqt": 1e-4}
failures: list[str] = []


def rel(a: np.ndarray, b: np.ndarray) -> float:
    if a.shape != b.shape:
        return float("inf")
    peak = float(np.abs(b).max()) if b.size else 0.0
    return float(np.abs(a.astype(np.float64) - b).max() / peak) if peak > 0 else float(np.abs(a).max(initial=0))


def report(kind: str, name: str, ours: np.ndarray, ref: np.ndarray, extra: str = "") -> None:
    err = rel(ours, ref)
    exact = ours.shape == ref.shape and np.array_equal(ours, ref)
    ok = err <= TOL[kind]
    if not ok:
        failures.append(f"{kind} {name}")
    shape = f"{ours.shape} vs {ref.shape}" if ours.shape != ref.shape else str(ours.shape)
    print(f"{'ok ' if ok else 'BAD'} {kind:11s} {name:34s} rel={err:.2e} exact={exact} {shape} {extra}")


def signals(stem: Path) -> dict[str, tuple[np.ndarray, int]]:
    rng = np.random.default_rng(7)
    sr = 44100
    t = np.arange(sr * 3) / sr
    out = {
        "sine 440 Hz 3 s": (np.sin(2 * np.pi * 440 * t).astype(np.float32) * 0.5, sr),
        "noise 2.5 s": (rng.standard_normal(int(sr * 2.5)).astype(np.float32) * 0.1, sr),
        "chirp odd length": (np.sin(2 * np.pi * (100 + 2000 * t[:sr + 777]) * t[:sr + 777])
                             .astype(np.float32), sr),
        "silence 1 s": (np.zeros(sr, np.float32), sr),
        "short 1000 samples": (rng.standard_normal(1000).astype(np.float32), sr),
        "short 300 samples": (rng.standard_normal(300).astype(np.float32), sr),
        "one sample": (np.array([0.25], np.float32), sr),
        "noise sr 22050": (rng.standard_normal(22050 * 2).astype(np.float32) * 0.1, 22050),
    }
    if stem.is_file():
        a, ssr = sf.read(stem, dtype="float32", always_2d=True)
        intro = np.ascontiguousarray(a[:60 * ssr].T)
        clip = np.ascontiguousarray(a[30 * ssr:90 * ssr].T)
        out["stem first 60 s stereo"] = (intro, ssr)
        out["stem 60 s mono"] = (clip.mean(axis=0), ssr)
        out["stem 60 s stereo"] = (clip, ssr)
    return out


def main() -> int:
    stem = Path(sys.argv[1]) if len(sys.argv) > 1 else DEFAULT_STEM
    sigs = signals(stem)

    for name, (y, sr) in sigs.items():
        frames = np.ascontiguousarray(y.T) if y.ndim == 2 else y
        for in_rate, out_rate, q in ((sr, 48000, "VHQ"), (48000, sr, "VHQ"), (sr, sr * 0.917, "HQ")):
            report("resample", f"{name} {in_rate:g}->{out_rate:g} {q}",
                   bsdsp.resample(frames, in_rate, out_rate, q), soxr.resample(frames, in_rate, out_rate, q))

    for name, (y, sr) in sigs.items():
        for steps in ((-1, 1, 2, 0) if "stem" in name else (-1, 1)):
            t0 = time.perf_counter()
            ref = librosa.effects.pitch_shift(y, sr=sr, n_steps=steps)
            t1 = time.perf_counter()
            ours = bsdsp.pitch_shift(y, sr, steps)
            t2 = time.perf_counter()
            report("pitch_shift", f"{name} {steps:+d}", ours, ref,
                   f"librosa {t1 - t0:.2f}s bsdsp {t2 - t1:.2f}s")

    for name, (y, sr) in sigs.items():
        if y.ndim != 1 or y.shape[0] < 2048:
            continue
        for n_fft, hop, n_mels in ((4096, 2048, 8), (2048, 512, 128)):
            report("mel", f"{name} {n_fft}/{hop}/{n_mels}",
                   bsdsp.melspectrogram(y, sr, n_fft, hop, n_mels),
                   librosa.feature.melspectrogram(y=y, sr=sr, n_fft=n_fft, hop_length=hop, n_mels=n_mels))
            ref = librosa.feature.chroma_stft(y=y, sr=sr, n_fft=n_fft, hop_length=hop)
            tuning = librosa.estimate_tuning(S=np.abs(librosa.stft(y, n_fft=n_fft, hop_length=hop)) ** 2,
                                             sr=sr, bins_per_octave=12)
            report("chroma", f"{name} {n_fft}/{hop}", bsdsp.chroma_stft(y, sr, n_fft, hop), ref,
                   f"tuning {tuning:+.2f}")
        report("chroma_cqt", name, bsdsp.chroma_cqt(y, sr), librosa.feature.chroma_cqt(y=y, sr=sr))

    print(f"\n{len(failures)} failures" + (": " + ", ".join(failures) if failures else ""))
    return 1 if failures else 0


if __name__ == "__main__":
    raise SystemExit(main())
