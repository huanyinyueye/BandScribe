"""Compare the BandScribe Basic Pitch ONNX path with Spotify's 0.4.0 decoder."""

from __future__ import annotations

import argparse
import contextlib
import io
import tempfile
from pathlib import Path

import numpy as np
import soundfile as sf
from basic_pitch import FilenameSuffix, build_icassp_2022_model_path
from basic_pitch.inference import Model, predict

from bandscribe.transcription.base import FAMILY_RANGE, to_mono
from bandscribe.transcription.basic_pitch import BasicPitchTranscriber


def main() -> None:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("stems", nargs="+", type=Path)
    parser.add_argument("--seconds", type=int)
    parser.add_argument("--instrument", choices=list(FAMILY_RANGE), default="guitar")
    args = parser.parse_args()
    lo, hi = FAMILY_RANGE[args.instrument]
    ref_model = Model(build_icassp_2022_model_path(FilenameSuffix.onnx))
    port = BasicPitchTranscriber()
    for path in args.stems:
        with sf.SoundFile(path) as source:
            sr = source.samplerate
            frames = sr * args.seconds if args.seconds else -1
            mono = to_mono(source.read(frames, dtype="float32", always_2d=True).T)
        with tempfile.TemporaryDirectory() as tmp:
            wav = Path(tmp) / "stem.wav"
            sf.write(wav, mono, sr, subtype="FLOAT")
            with contextlib.redirect_stdout(io.StringIO()):
                _, _, events = predict(
                    wav, ref_model, onset_threshold=port.onset_threshold,
                    frame_threshold=port.frame_threshold, minimum_note_length=port.minimum_note_ms,
                    maximum_frequency=440 * 2 ** ((hi + 0.5 - 69) / 12),
                    multiple_pitch_bends=False, melodia_trick=True,
                )
        reference = sorted((start, pitch, end, amp) for start, end, pitch, amp, _ in events
                           if lo <= pitch <= hi)
        notes = port.transcribe(mono, sr, args.instrument)
        actual = [(note.onset, note.pitch, note.offset, note.conf) for note in notes]
        np.testing.assert_allclose(actual, reference, rtol=0, atol=1e-12)
        print(f"{path}: {len(notes)} notes, times, pitches and amplitudes match", flush=True)


if __name__ == "__main__":
    main()
