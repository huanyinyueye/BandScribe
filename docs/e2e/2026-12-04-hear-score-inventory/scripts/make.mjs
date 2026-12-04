// node make.mjs <score file> <out.pdf> <notation> <tracks comma|all> <title>
import * as alphaTab from '../../../../gui/node_modules/@coderline/alphatab/dist/alphaTab.mjs';
import fs from 'fs';
import { parseGlyphFont, layoutScore, pagesToPdf, availableNotations, pageToSvg } from '../../../../gui/src/export/scorePdf.ts';

const [file, out, notation = 'both', trackArg = 'all', title = 'Untitled'] = process.argv.slice(2);
const settings = new alphaTab.Settings();
const score = alphaTab.importer.ScoreLoader.loadScoreFromBytes(new Uint8Array(fs.readFileSync(file)), settings);
const font = parseGlyphFont(fs.readFileSync(new URL('../../../../gui/node_modules/@coderline/alphatab/dist/font/Bravura.svg', import.meta.url), 'utf8'));
const tracks = trackArg === 'all' ? [] : trackArg.split(',').map(Number);
console.log('available', availableNotations(score, tracks));
const t0 = performance.now();
const layout = layoutScore(alphaTab, score, font, { tracks, notation, title });
const t1 = performance.now();
const result = await pagesToPdf(layout);
const t2 = performance.now();
fs.writeFileSync(out, result.bytes);
fs.writeFileSync(out.replace(/\.pdf$/, '.p1.svg'), pageToSvg(layout.pages[0]));
console.log(JSON.stringify({ pages: result.pages, bytes: result.bytes.length, ops: layout.pages.reduce((s, p) => s + p.ops.length, 0),
  dropped: result.droppedTexts, layoutMs: Math.round(t1 - t0), pdfMs: Math.round(t2 - t1) }));
