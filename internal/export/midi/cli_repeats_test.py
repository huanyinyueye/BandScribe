import json
import subprocess
import tempfile
import unittest
from pathlib import Path

import mido


class CLIRepeatsTest(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        directory = tempfile.TemporaryDirectory()
        cls.addClassCleanup(directory.cleanup)
        cls.output = Path(directory.name)
        cls.cli = cls.output / "bandscribe-export.exe"
        repo = Path(__file__).resolve().parents[3]
        subprocess.run(["go", "build", "-o", cls.cli, "./cmd/bandscribe-export"], cwd=repo, check=True)

    def export(self, bars, name, *, start=0, held_note=None):
        written = []
        for index, bar in enumerate(bars):
            written.append(dict(index=index, start_q=f"{start}/1", denominator=4, numerator=4, bpm=120) | bar)
            start += written[-1]["numerator"]
        tracks = []
        for kind, base in (("staff", 60), ("drums", 36)):
            notes = [
                dict(bar=index, pos_q="1/2", dur_q="1/1", pitch=base + index, velocity=90)
                for index in range(len(bars))
            ]
            if held_note and kind == "staff":
                notes.append(held_note)
            tracks.append(dict(id=kind, kind=kind, name=kind, notes=notes))
        source = self.output / f"{name}.json"
        result = self.output / f"{name}.mid"
        source.write_text(json.dumps(dict(schema_version=1, title=name, bars=written, tracks=tracks)), encoding="utf-8")
        completed = subprocess.run([self.cli, "--score", source, "--midi", result], capture_output=True, timeout=15)
        self.assertEqual(completed.returncode, 0, completed.stderr.decode(errors="replace"))
        report, = json.loads(completed.stdout)["results"]
        return report, result

    def test_playback_order_and_timing(self):
        opening = dict(repeat_start=True)
        closing = dict(repeat_count=2)
        cases = [
            ("linear", [{}, {}, {}], [0, 1, 2]),
            ("single pass", [opening, dict(repeat_count=1), {}], [0, 1, 2]),
            ("explicit", [{}, opening, closing, {}], [0, 1, 2, 1, 2, 3]),
            ("implicit", [{}, closing, {}], [0, 1, 0, 1, 2]),
            ("nested", [opening, opening, closing, closing], [0, 1, 2, 1, 2, 3] * 2),
            ("nested after implicit", [{}, closing, opening, opening, closing, closing, {}],
             [0, 1, 0, 1, 2, 3, 4, 3, 4, 5, 3, 4, 3, 4, 5, 6]),
            ("two closings", [opening, closing, {}, closing], [0, 1, 0, 1, 2, 3] * 2),
            ("first and second endings", [opening, dict(closing, alternate_endings=1),
                                         dict(alternate_endings=2), {}], [0, 1, 0, 2, 3]),
            ("shared ending", [opening, dict(alternate_endings=3), dict(repeat_count=3),
                               dict(alternate_endings=4), {}], [0, 1, 2, 0, 1, 2, 0, 3, 4]),
            ("three endings", [opening, dict(repeat_count=3, alternate_endings=1),
                               dict(repeat_count=3, alternate_endings=2), dict(alternate_endings=4), {}],
             [0, 1, 0, 2, 0, 3, 4]),
        ]
        for name, markers, indices in cases:
            with self.subTest(name=name):
                bars = [dict(marker, numerator=2 + index, bpm=90 + 10 * index, section=f"bar {index}")
                        for index, marker in enumerate(markers)]
                report, result = self.export(bars, name, start=1)
                self.assertTrue(report["ok"], report)
                midi = mido.MidiFile(result)
                self.assertEqual(midi.ticks_per_beat, 960)
                start = 960
                expected = []
                for index in indices:
                    expected.append((start, index))
                    start += bars[index]["numerator"] * 960
                conductor = list(self.events(midi.tracks[0]))
                self.assertEqual([(tick, msg.text) for tick, msg in conductor if msg.type == "marker"],
                                 [(tick, f"bar {index}") for tick, index in expected])
                self.assertEqual([(tick, msg.numerator) for tick, msg in conductor if msg.type == "time_signature"],
                                 [(tick, bars[index]["numerator"]) for tick, index in expected])
                self.assertEqual([(tick, msg.tempo) for tick, msg in conductor if msg.type == "set_tempo"],
                                 [(tick, mido.bpm2tempo(bars[index]["bpm"])) for tick, index in expected])
                for track, base, channel in zip(midi.tracks[1:], (60, 36), (0, 9), strict=True):
                    for kind, offset in (("note_on", 480), ("note_off", 1440)):
                        self.assertEqual([(tick, msg.note, msg.channel) for tick, msg in self.events(track)
                                          if msg.type == kind],
                                         [(tick + offset, base + index, channel) for tick, index in expected])
                print(f"{name}: {expected}")

    def test_sustain_follows_written_bars_only(self):
        bars = [dict(repeat_start=True), dict(repeat_count=2, alternate_endings=1), dict(alternate_endings=2)]
        held = dict(bar=0, pos_q="3/1", dur_q="2/1", pitch=71, velocity=90)
        report, result = self.export(bars, "sustain", held_note=held)
        self.assertTrue(report["ok"], report)
        self.assertEqual([(tick, msg.type) for tick, msg in self.events(mido.MidiFile(result).tracks[1])
                          if getattr(msg, "note", None) == 71],
                         [(2880, "note_on"), (4800, "note_off"), (10560, "note_on"), (11520, "note_off")])

    def test_excessive_repeat_reports_export_error(self):
        report, result = self.export([dict(repeat_count=(1 << 53) - 1)], "oversized")
        self.assertFalse(report["ok"], report)
        self.assertIn("repeat playback exceeds", report["error"])
        self.assertFalse(result.exists())

    @staticmethod
    def events(track):
        tick = 0
        for message in track:
            tick += message.time
            yield tick, message


if __name__ == "__main__":
    unittest.main(verbosity=2)
