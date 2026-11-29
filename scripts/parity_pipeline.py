"""Run the guitar transcription pipeline for DSP parity and retain its stage artifacts."""

from __future__ import annotations

import argparse
import json
import shutil
import subprocess
import tempfile
from pathlib import Path

from bandscribe.config import PipelineConfig
from bandscribe.pipeline import run_pipeline


def main() -> None:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("audio", type=Path)
    parser.add_argument("out", type=Path)
    parser.add_argument("--stems-from", type=Path)
    parser.add_argument("--instruments", nargs="+", default=["guitar"])
    variant = parser.add_mutually_exclusive_group()
    variant.add_argument("--legacy-dsp", action="store_true")
    variant.add_argument("--rubberband", type=Path, metavar="RUBBERBAND_R3_EXE")
    args = parser.parse_args()

    if args.legacy_dsp:
        import librosa
        import soxr

        from bandscribe.runtime import bsdsp
        bsdsp.resample = soxr.resample
        bsdsp.pitch_shift = lambda y, sr, n_steps: librosa.effects.pitch_shift(
            y, sr=sr, n_steps=n_steps)
        bsdsp.melspectrogram = lambda audio, sr, n_fft=2048, hop_length=512, n_mels=128: (
            librosa.feature.melspectrogram(
                y=audio, sr=sr, n_fft=n_fft, hop_length=hop_length, n_mels=n_mels))
        bsdsp.chroma_stft = lambda audio, sr, n_fft=2048, hop_length=512: (
            librosa.feature.chroma_stft(y=audio, sr=sr, n_fft=n_fft, hop_length=hop_length))
        bsdsp.chroma_cqt = lambda audio, sr, hop_length=512: (
            librosa.feature.chroma_cqt(y=audio, sr=sr, hop_length=hop_length))

    if args.rubberband:
        import numpy as np
        import soundfile as sf

        from bandscribe.transcription import pitch_ensemble

        def shifted_audio(audio: np.ndarray, sr: int, semitones: int) -> np.ndarray:
            with tempfile.TemporaryDirectory(prefix="bandscribe-rubberband-") as tmp:
                source = Path(tmp) / "input.wav"
                target = Path(tmp) / "shifted.wav"
                sf.write(source, audio.T, sr, subtype="FLOAT")
                subprocess.run(
                    [str(args.rubberband.resolve()), "-q", "-p", str(semitones), str(source),
                     str(target)],
                    check=True,
                )
                shifted, rate = sf.read(target, dtype="float32")
            if rate != sr or shifted.shape != audio.T.shape:
                raise ValueError("rubberband changed the audio length, channels or sample rate")
            return np.ascontiguousarray(shifted.T)

        pitch_ensemble.shifted_audio = shifted_audio

    if args.stems_from:
        shutil.copytree(args.stems_from / "stems", args.out / "stems", dirs_exist_ok=True)

    def progress(stage: str, fraction: float, message: str) -> None:
        print(f"[{stage}] {fraction:.0%} {message}", flush=True)

    config = PipelineConfig.from_defaults(
        "balanced", instruments=args.instruments, guitar_tuning="guitar_drop_d",
        reuse_cache=args.stems_from is not None)
    run_pipeline(args.audio, config, args.out, progress)
    manifest = json.loads((args.out / "manifest.json").read_text(encoding="utf-8"))
    if manifest["status"] != "done" or not manifest["summary"]["tracks"].get("guitar"):
        raise SystemExit("guitar pipeline did not produce a score")
    for backend in config.pitched_transcribers:
        if not manifest["transcription"].get(backend, {}).get("notes", {}).get("guitar"):
            raise SystemExit(f"guitar pipeline did not produce notes from {backend}")
    for export in config.exports:
        if not manifest["exports"].get(export, {}).get("path"):
            raise SystemExit(f"guitar pipeline did not produce {export}")


if __name__ == "__main__":
    main()
