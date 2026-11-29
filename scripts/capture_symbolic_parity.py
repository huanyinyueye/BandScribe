"""Capture full-precision inputs and outputs of the Python symbolic stages."""

from __future__ import annotations

import json
import shutil
import sys
from dataclasses import asdict, is_dataclass
from pathlib import Path

import numpy as np

from bandscribe import pipeline, transcription
from bandscribe.analysis import beats
from bandscribe.attribution import instrument_id
from parity_pipeline import main


def capture(root: Path) -> None:
    root.mkdir(parents=True, exist_ok=True)

    def encode(value):
        if is_dataclass(value):
            return asdict(value)
        if isinstance(value, np.ndarray):
            return value.tolist()
        if isinstance(value, np.generic):
            return value.item()
        if isinstance(value, Path):
            return str(value)
        raise TypeError(f"unsupported parity value {type(value).__name__}")

    def save(name, value):
        path = root / (name + ".json")
        path.write_text(json.dumps(value, ensure_ascii=False, default=encode), encoding="utf-8")

    original_backend = transcription.get_transcriber
    original_beats = beats.track_beats
    original_activity = instrument_id.analyze_stems
    original_vote = pipeline._vote_and_attribute
    original_tab = pipeline._assign_tab
    original_score = pipeline._build_score
    beat_calls = 0

    def get_backend(backend):
        model = original_backend(backend)
        if hasattr(model, "transcribe_many"):
            transcribe_many = model.transcribe_many

            def traced(jobs, *args, **kwargs):
                result = transcribe_many(jobs, *args, **kwargs)
                save(f"jobs_{backend}", [
                    {"family": family, "notes": notes}
                    for (_, _, family), notes in zip(jobs, result, strict=True)
                ])
                return result

            model.transcribe_many = traced
        return model

    def track(audio, *args, **kwargs):
        nonlocal beat_calls
        result = original_beats(audio, *args, **kwargs)
        save(f"beat_model_{beat_calls}", result)
        beat_calls += 1
        return result

    def activity(stems, mix):
        result = original_activity(stems, mix)
        save("activity", result)
        return result

    def vote(run, raw, plan, mix_notes, stems, activity, confidence):
        save("vote_in", {
            "config": asdict(run.config), "raw": raw, "plan": plan,
            "mix_notes": mix_notes, "confidence": confidence,
        })
        leakage_families = [family for family in plan["pitched"] if family != "vocals"]
        if len(leakage_families) > 1:
            for family in leakage_families:
                stem = stems[family]
                stem.audio.T.astype("<f4", copy=False).tofile(root / f"power_{family}.f32")
            save("power_inputs", {
                family: {"rate": stems[family].sr, "channels": stems[family].audio.shape[0]}
                for family in leakage_families
            })
        notes, log = original_vote(run, raw, plan, mix_notes, stems, activity, confidence)
        save("vote_out", {"notes": notes, "log": log, "stats": run.manifest["consensus"]})
        return notes, log

    def tab(run, final, log):
        result = original_tab(run, final, log)
        save("tab_out", {"notes": final, "info": result, "log": log})
        return result

    def score(run, audio, beats_result, tempo_map, meter, final, tab_info):
        save("meter", meter)
        score, analysis = original_score(run, audio, beats_result, tempo_map, meter, final, tab_info)
        score.save(root / "score_before_qa.json")
        save("analysis", analysis)
        return score, analysis

    transcription.get_transcriber = get_backend
    beats.track_beats = track
    instrument_id.analyze_stems = activity
    pipeline._vote_and_attribute = vote
    pipeline._assign_tab = tab
    pipeline._build_score = score


if __name__ == "__main__":
    root = Path(sys.argv.pop(1))
    out = Path(sys.argv[2])
    capture(root)
    main()
    for filename in ("manifest.json", "score.json", "qa.json"):
        shutil.copyfile(out / filename, root / filename)
