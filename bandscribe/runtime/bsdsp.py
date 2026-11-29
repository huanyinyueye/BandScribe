"""ctypes bridge to ``bsdsp`` (native/bsdsp): the C++ DSP that replaces librosa and soxr.

The library is ``bin/bsdsp.dll`` (next to ``soxr.dll``) or ``BANDSCRIBE_BSDSP``. In a source checkout
with CMake it is rebuilt by ``native/bsdsp/build.ps1`` when a source file is newer than it.
"""

from __future__ import annotations

import ctypes
import os
import shutil
import subprocess
import threading
from pathlib import Path

import numpy as np

ROOT = Path(__file__).resolve().parent.parent.parent
SRC = ROOT / "native" / "bsdsp"
LIB = ROOT / "bin" / ("bsdsp.dll" if os.name == "nt" else "libbsdsp.so")
QUALITY = {"QQ": 0, "LQ": 1, "MQ": 2, "HQ": 4, "VHQ": 6}

_f32p = ctypes.POINTER(ctypes.c_float)
_lock = threading.Lock()
_lib: ctypes.CDLL | None = None


class DspError(RuntimeError):
    pass


def _stale(lib: Path) -> bool:
    if not lib.is_file():
        return True
    built = lib.stat().st_mtime
    sources = [SRC / "CMakeLists.txt", *(SRC / "src").glob("*"), *(SRC / "include").glob("*")]
    return any(p.stat().st_mtime > built for p in sources if p.is_file())


def _build() -> None:
    proc = subprocess.run(["powershell", "-NoProfile", "-ExecutionPolicy", "Bypass", "-File",
                           str(SRC / "build.ps1")], cwd=ROOT, capture_output=True, text=True,
                          encoding="utf-8", errors="replace", check=False)
    if proc.returncode != 0:
        raise DspError(f"building bsdsp failed: {(proc.stdout + proc.stderr).strip()[-800:]}")


def _load() -> ctypes.CDLL:
    global _lib
    with _lock:
        if _lib is not None:
            return _lib
        env = os.environ.get("BANDSCRIBE_BSDSP")
        path = Path(env) if env else LIB
        if not env and os.name == "nt" and shutil.which("cmake") and (SRC / "build.ps1").is_file() \
                and _stale(path):
            _build()
        if not path.is_file():
            raise DspError(f"{path} not found; run native/bsdsp/build.ps1")
        lib = ctypes.CDLL(str(path))
        i32, i64, f64 = ctypes.c_int32, ctypes.c_int64, ctypes.c_double
        lib.bsdsp_error.restype = ctypes.c_char_p
        lib.bsdsp_resample_capacity.argtypes = [i64, f64, f64]
        lib.bsdsp_resample_capacity.restype = i64
        lib.bsdsp_resample.argtypes = [_f32p, i64, i32, f64, f64, i32, _f32p, i64]
        lib.bsdsp_resample.restype = i64
        lib.bsdsp_pitch_shift.argtypes = [_f32p, i64, f64, f64, _f32p]
        lib.bsdsp_pitch_shift.restype = i32
        lib.bsdsp_stft_frames.argtypes = [i64, i32]
        lib.bsdsp_stft_frames.restype = i64
        lib.bsdsp_melspectrogram.argtypes = [_f32p, i64, f64, i32, i32, i32, _f32p]
        lib.bsdsp_melspectrogram.restype = i32
        lib.bsdsp_chroma_stft.argtypes = [_f32p, i64, f64, i32, i32, _f32p]
        lib.bsdsp_chroma_stft.restype = i32
        lib.bsdsp_chroma_cqt.argtypes = [_f32p, i64, f64, i32, _f32p]
        lib.bsdsp_chroma_cqt.restype = i32
        _lib = lib
        return lib


def _ptr(a: np.ndarray):
    return a.ctypes.data_as(_f32p)


def _check(lib: ctypes.CDLL, rc: int) -> int:
    if rc < 0:
        raise DspError(lib.bsdsp_error().decode("utf-8", "replace"))
    return rc


def _mono(y: np.ndarray) -> np.ndarray:
    y = np.ascontiguousarray(y, dtype=np.float32)
    if y.ndim != 1:
        raise ValueError("expected a mono signal")
    return y


def resample(x: np.ndarray, in_rate: float, out_rate: float, quality: str = "HQ") -> np.ndarray:
    """``soxr.resample``: 1-D mono or 2-D [frame, channel] float32."""
    lib = _load()
    data = np.ascontiguousarray(x, dtype=np.float32)
    if data.ndim not in (1, 2):
        raise ValueError("Input must be 1-D or 2-D array")
    frames = data.shape[0]
    channels = 1 if data.ndim == 1 else data.shape[1]
    if in_rate == out_rate:
        return data.copy()
    cap = _check(lib, lib.bsdsp_resample_capacity(frames, float(in_rate), float(out_rate)))
    out = np.zeros((cap, channels), dtype=np.float32)
    n = _check(lib, lib.bsdsp_resample(_ptr(data), frames, channels, float(in_rate), float(out_rate),
                                       QUALITY[quality.upper()], _ptr(out), cap))
    out = out[:n]
    return out[:, 0].copy() if data.ndim == 1 else out


def pitch_shift(y: np.ndarray, sr: float, n_steps: float) -> np.ndarray:
    """``librosa.effects.pitch_shift(y, sr=sr, n_steps=n_steps)``; the last axis is time."""
    lib = _load()
    data = np.ascontiguousarray(y, dtype=np.float32)
    flat = data.reshape(-1, data.shape[-1])
    out = np.empty_like(flat)
    for row, dst in zip(flat, out, strict=True):
        _check(lib, lib.bsdsp_pitch_shift(_ptr(row), row.shape[0], float(sr), float(n_steps), _ptr(dst)))
    return out.reshape(data.shape)


def melspectrogram(y: np.ndarray, sr: float, n_fft: int = 2048, hop_length: int = 512,
                   n_mels: int = 128) -> np.ndarray:
    """``librosa.feature.melspectrogram`` (power 2, Slaney mel) of a mono float32 signal."""
    lib = _load()
    y = _mono(y)
    out = np.empty((n_mels, lib.bsdsp_stft_frames(y.shape[0], hop_length)), dtype=np.float32)
    _check(lib, lib.bsdsp_melspectrogram(_ptr(y), y.shape[0], float(sr), n_fft, hop_length, n_mels, _ptr(out)))
    return out


def chroma_stft(y: np.ndarray, sr: float, n_fft: int = 2048, hop_length: int = 512) -> np.ndarray:
    """``librosa.feature.chroma_stft`` with estimated tuning, of a mono float32 signal."""
    lib = _load()
    y = _mono(y)
    out = np.empty((12, lib.bsdsp_stft_frames(y.shape[0], hop_length)), dtype=np.float32)
    _check(lib, lib.bsdsp_chroma_stft(_ptr(y), y.shape[0], float(sr), n_fft, hop_length, _ptr(out)))
    return out


def chroma_cqt(y: np.ndarray, sr: float, hop_length: int = 512) -> np.ndarray:
    """Constant-Q chromagram for the import-page key estimate."""
    lib = _load()
    y = _mono(y)
    frames = _check(lib, lib.bsdsp_stft_frames(y.shape[0], hop_length))
    out = np.empty((12, frames), dtype=np.float32)
    _check(lib, lib.bsdsp_chroma_cqt(_ptr(y), y.shape[0], float(sr), hop_length, _ptr(out)))
    return out
