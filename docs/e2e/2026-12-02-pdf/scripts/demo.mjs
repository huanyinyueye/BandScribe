// Adds lyrics (CJK + Latin), chord diagrams, a repeat and guitar techniques to a copy of the project score,
// because the Go GP writer does not write these yet. Writes demo.gp for the PDF checks.
import * as at from '../../../../gui/node_modules/@coderline/alphatab/dist/alphaTab.mjs';
import fs from 'fs';

const settings = new at.Settings();
const score = at.importer.ScoreLoader.loadScoreFromBytes(new Uint8Array(fs.readFileSync(process.argv[2])), settings);
score.title = 'Trust in you';
score.artist = 'BandScribe 測試';
const vocals = score.tracks[0].staves[0];
const guitar = score.tracks[1].staves[0];
const words = ['Trust', 'in', 'you', '信', 'じ', 'て', '星', 'の', '歌', 'hello', 'a', 'gain'];
let w = 0;
for (const bar of vocals.bars.slice(16, 24)) for (const beat of bar.voices[0].beats) {
  if (beat.notes.length && w < words.length) beat.lyrics = [words[w++]];
}
const strings = guitar.tuning.length;
const chordDefs = { Am: [0, 1, 2, 2, 0, -1], E: [0, 0, 1, 2, 2, 0], D: [2, 3, 2, 0, -1, -1] };
for (const [name, frets] of Object.entries(chordDefs)) {
  const chord = new at.model.Chord();
  chord.name = name;
  chord.strings = [...frets, ...Array(Math.max(0, strings - frets.length)).fill(-1)].slice(0, strings);
  chord.showDiagram = true;
  chord.showName = true;
  guitar.addChord(name, chord);
}
score.stylesheet.globalDisplayChordDiagramsOnTop = true;
const names = Object.keys(chordDefs);
guitar.bars.slice(16, 22).forEach((bar, i) => {
  const beat = bar.voices[0].beats.find((b) => b.notes.length);
  if (beat) beat.chordId = names[i % names.length];
});
score.masterBars[18].isRepeatStart = true;
score.masterBars[20].repeatCount = 2;
let n = 0;
for (const bar of guitar.bars.slice(16, 24)) for (const beat of bar.voices[0].beats) for (const note of beat.notes) {
  switch (n++ % 6) {
    case 0: note.isPalmMute = true; break;
    case 1: note.vibrato = at.model.VibratoType.Slight; break;
    case 2: note.isLetRing = true; break;
    case 3: note.harmonicType = at.model.HarmonicType.Natural; break;
    case 4: note.addBendPoint(new at.model.BendPoint(0, 0)); note.addBendPoint(new at.model.BendPoint(30, 4)); note.addBendPoint(new at.model.BendPoint(60, 4)); break;
    case 5: note.slideOutType = at.model.SlideOutType.Shift; break;
  }
}
score.finish(settings);
fs.writeFileSync(process.argv[3], new at.exporter.Gp7Exporter().export(score, settings));
const back = at.importer.ScoreLoader.loadScoreFromBytes(new Uint8Array(fs.readFileSync(process.argv[3])), settings);
const st = back.tracks[1].staves[0];
console.log('written', process.argv[3], 'chords', st.chords.size, 'repeatStart', back.masterBars[18].isRepeatStart, 'repeatCount', back.masterBars[20].repeatCount,
  'lyrics', back.tracks[0].staves[0].bars.flatMap((b) => b.voices[0].beats.flatMap((x) => x.lyrics ?? [])).join(' '));
