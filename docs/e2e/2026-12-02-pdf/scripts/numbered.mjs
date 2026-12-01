// Strips a track to its top note per beat so it qualifies for numbered notation, then prints it numbered.
import * as alphaTab from '../../../../gui/node_modules/@coderline/alphatab/dist/alphaTab.mjs';
import fs from 'fs';
import { parseGlyphFont, layoutScore, pagesToPdf, availableNotations } from '../../../../gui/src/scorePdf.ts';

const settings = new alphaTab.Settings();
const score = alphaTab.importer.ScoreLoader.loadScoreFromBytes(new Uint8Array(fs.readFileSync(process.argv[2])), settings);
console.log('per track', score.tracks.map((t, i) => `${i}:${availableNotations(score, [i]).join('/')}`).join('  '));
const staff = score.tracks[0].staves[0];
for (const bar of staff.bars) {
  bar.voices.splice(1);
  for (const beat of bar.voices[0].beats) while (beat.notes.length > 1) beat.removeNote(beat.notes[0]);
}
console.log('vocals after reduce', availableNotations(score, [0]));
const font = parseGlyphFont(fs.readFileSync(new URL('../../../../gui/node_modules/@coderline/alphatab/dist/font/Bravura.svg', import.meta.url), 'utf8'));
const layout = layoutScore(alphaTab, score, font, { tracks: [0], notation: 'numbered', title: 'numbered' });
const result = await pagesToPdf(layout);
fs.writeFileSync(process.argv[3], result.bytes);
console.log('pages', result.pages);
