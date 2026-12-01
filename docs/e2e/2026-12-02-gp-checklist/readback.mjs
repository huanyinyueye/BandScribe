// usage: node readback.mjs <alphaTab.mjs> <score file> <first bar> <last bar>
// Prints the notation marks alphaTab reads back from an exported score (bars are zero-based).
import fs from 'node:fs';
import { pathToFileURL } from 'node:url';
const [lib, file, firstArg, lastArg, outFile] = process.argv.slice(2);
const alphaTab = await import(pathToFileURL(lib).href);
const settings = new alphaTab.Settings();
settings.core.logLevel = alphaTab.LogLevel.None;
const score = alphaTab.importer.ScoreLoader.loadScoreFromBytes(new Uint8Array(fs.readFileSync(file)), settings);
const first = Number(firstArg), last = Number(lastArg);
const dyn = ['PPP', 'PP', 'P', 'MP', 'MF', 'F', 'FF', 'FFF'];
const fingers = ['thumb', 'index', 'middle', 'ring', 'little'];
const directionNames = ['Fine', 'Segno', 'SegnoSegno', 'Coda', 'DoubleCoda', 'DaCapo', 'DaCapoAlCoda', 'DaCapoAlDoubleCoda',
  'DaCapoAlFine', 'DaSegno', 'DaSegnoAlCoda', 'DaSegnoAlDoubleCoda', 'DaSegnoAlFine', 'DaSegnoSegno', 'DaSegnoSegnoAlCoda',
  'DaSegnoSegnoAlDoubleCoda', 'DaSegnoSegnoAlFine', 'DaCoda', 'DaDoubleCoda'];
const out = { file: file.split(/[\\/]/).pop(), bars: score.masterBars.length, masterBars: [], tracks: [] };
score.masterBars.forEach((mb, index) => {
  const entry = { bar: index };
  if (mb.directions && mb.directions.size) entry.directions = [...mb.directions].map((d) => directionNames[d]);
  if (mb.fermata && mb.fermata.size) entry.fermatas = [...mb.fermata].map(([offset, f]) => ({ offsetTicks: offset, type: ['Short', 'Medium', 'Long'][f.type] }));
  const texts = mb.tempoAutomations.filter((a) => a.text).map((a) => ({ text: a.text, linear: a.isLinear, bpm: a.value }));
  if (texts.length) entry.tempoText = texts;
  if (Object.keys(entry).length > 1) out.masterBars.push(entry);
});
for (const track of score.tracks) {
  const t = { name: track.name, beats: [] };
  const previousDynamic = {};
  for (const staff of track.staves) {
    for (const bar of staff.bars) {
      for (const voice of bar.voices) {
        for (const beat of voice.beats) {
          const changed = beat.dynamics !== previousDynamic[voice.index];
          previousDynamic[voice.index] = beat.dynamics;
          if (bar.index < first || bar.index > last) continue;
          const marks = {};
          if (!beat.isRest) marks.dynamic = dyn[beat.dynamics];
          if (beat.crescendo) marks.hairpin = ['', 'Crescendo', 'Decrescendo'][beat.crescendo];
          if (beat.text && beat.text !== '?') marks.text = beat.text;
          if (beat.graceType) marks.grace = ['', 'OnBeat', 'BeforeBeat', 'BendGrace'][beat.graceType];
          const notes = [];
          for (const note of beat.notes) {
            const n = {};
            if (note.accentuated === 3) n.tenuto = true;
            if (note.leftHandFinger >= 0) n.left = fingers[note.leftHandFinger];
            if (note.rightHandFinger >= 0) n.right = fingers[note.rightHandFinger];
            if (Object.keys(n).length) notes.push({ value: note.realValue, ...n });
          }
          if (notes.length) marks.notes = notes;
          if (beat.graceType) marks.graceValues = beat.notes.map((n) => n.realValue);
          if (Object.keys(marks).length) t.beats.push({ bar: bar.index, voice: voice.index, start: beat.playbackStart, ...marks });
        }
      }
    }
  }
  out.tracks.push(t);
}
fs.writeFileSync(outFile, JSON.stringify(out, null, 1));
