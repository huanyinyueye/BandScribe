"""Temporary model process for separators without a native implementation."""

import json
import sys
from pathlib import Path

import numpy as np
import soundfile as sf

from bandscribe.separation import get_separator


def main() -> None:
    model_id, source, destination = sys.argv[1:]
    output = Path(destination)
    samples, rate = sf.read(source, dtype="float32", always_2d=True)
    result = get_separator(model_id).separate(np.ascontiguousarray(samples.T), rate)
    for name, stem in result.stems.items():
        sf.write(output / f"{name}.wav", stem.audio.T, stem.sr, subtype="FLOAT")
    payload = {
        "stems": list(result.stems),
        "files_sha256": result.files_sha256,
        "info": {
            "device": result.device,
            "batch_size": result.batch_size,
            "chunk_size": result.chunk_size,
            "peak_vram_gb": round(result.peak_vram_gb, 3),
            "seconds": round(result.seconds, 2),
            "oom_retries": result.oom_retries,
            "notes": result.notes,
        },
    }
    (output / "result.json").write_text(json.dumps(payload), encoding="utf-8")


if __name__ == "__main__":
    main()
