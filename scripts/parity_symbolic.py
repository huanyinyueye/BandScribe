"""Replay the captured symbolic stages and compare the Go score and four exports."""

from __future__ import annotations

import argparse
import json
import subprocess
from pathlib import Path
from types import SimpleNamespace
from zipfile import ZipFile

from bandscribe.analysis.sections import bar_features
from bandscribe.io.audio_load import load_audio


def differences(expected, actual, path="$"):
    if isinstance(expected, dict) and isinstance(actual, dict) and expected.keys() == actual.keys():
        for key in expected:
            yield from differences(expected[key], actual[key], f"{path}.{key}")
    elif isinstance(expected, list) and isinstance(actual, list) and len(expected) == len(actual):
        for index, (left, right) in enumerate(zip(expected, actual, strict=True)):
            yield from differences(left, right, f"{path}[{index}]")
    elif expected != actual:
        yield f"{path}: {str(expected)[:160]} != {str(actual)[:160]}"


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("capture", type=Path)
    parser.add_argument("out", type=Path)
    parser.add_argument("--audio", type=Path)
    args = parser.parse_args()
    args.out.mkdir(parents=True, exist_ok=True)

    def read(stem):
        return json.loads((args.capture / f"{stem}.json").read_text(encoding="utf-8"))

    def write(path, data):
        path.write_text(json.dumps(data, ensure_ascii=False, indent=1), encoding="utf-8")

    reference = read("score_before_qa")
    vote = read("vote_in")
    plan = vote.pop("plan")
    vote.update(plan)
    powers = {}
    if len(set(plan["pitched"]) - {"vocals"}) > 1:
        powers = {
            family: {**info, "path": str(args.capture / f"power_{family}.f32")}
            for family, info in read("power_inputs").items()
        }
    manifest = read("manifest")
    audio_path = args.audio or Path(manifest["audio"]["path"])
    audio = load_audio(audio_path)
    bars = [SimpleNamespace(**bar) for bar in read("meter")["bars"]]
    fixture = {
        **vote,
        **{key: value for key, value in read("beat_model_0").items() if key in ("beats", "downbeats")},
        "activity": read("activity"),
        "bar_features": bar_features(audio.mono(), audio.sr, bars).tolist(),
        "power_inputs": powers,
        "source_audio": reference["meta"]["source_audio"],
        "audio_title": audio_path.stem,
        "models": [{**model, "id": model_id} for model_id, model in manifest["models"].items()],
    }
    invocation = subprocess.run(
        ["go", "run", "./scripts/symbolic-parity", "--report", str(args.out / "report.html")],
        input=json.dumps(fixture).encode(),
        stdout=subprocess.PIPE, check=True,
    )
    actual = json.loads(invocation.stdout)
    go_score = args.out / "score.json"
    write(go_score, actual["score"])
    write(args.out / "analysis.json", actual["analysis"])
    write(args.out / "notes.json", actual["notes"])
    write(args.out / "attribution.json", actual["attribution"])
    write(args.out / "qa.json", actual["qa"])
    expected_qa = read("qa")
    for data in (expected_qa, actual["qa"]):
        data["report"] = Path(data["report"]).name
    failures = []
    for name, expected, result in (
        ("score before QA", reference, actual["score_before_qa"]),
        ("score after QA", read("score"), actual["score"]),
        ("QA", expected_qa, actual["qa"]),
        ("analysis", read("analysis"), actual["analysis"]),
        ("final notes", read("tab_out")["notes"], actual["notes"]),
        ("attribution", read("tab_out")["log"], actual["attribution"]),
        ("consensus stats", read("vote_out")["stats"], actual["stats"]),
    ):
        delta = list(differences(expected, result))
        print(f"{name}: {len(delta)} differences")
        failures.extend(delta)
        for diff in delta[:6]:
            print(f"  {diff}")
    failures.extend(actual["warnings"])
    for warning in actual["warnings"]:
        print(warning)

    executable = args.out / "bandscribe-export.exe"
    subprocess.run(["go", "build", "-o", str(executable), "./cmd/bandscribe-export"], check=True)
    paths = {}
    for label, source in (("python", args.capture / "score.json"), ("go", go_score)):
        command = [str(executable.resolve()), "--score", str(source)]
        paths[label] = {}
        for key, suffix in (("gp", "gp"), ("gp5", "gp5"), ("midi", "mid"), ("musicxml", "musicxml")):
            export = args.out / f"{label}.{suffix}"
            paths[label][key] = export
            command.extend((f"--{key}", str(export)))
        report = json.loads(subprocess.check_output(command))
        if not all(result["ok"] for result in report["results"]):
            raise RuntimeError(report)
    for key, left in paths["python"].items():
        right = paths["go"][key]
        if key == "gp":
            with ZipFile(left) as expected, ZipFile(right) as actual:
                equal = (expected.namelist() == actual.namelist()
                         and all(expected.read(name) == actual.read(name) for name in expected.namelist()))
        else:
            equal = left.read_bytes() == right.read_bytes()
        print(f"{key}: {'equal' if equal else 'different'}")
        if not equal:
            failures.append(key)
    return int(bool(failures))


if __name__ == "__main__":
    raise SystemExit(main())
