// node verify.mjs <file.pdf> [png page numbers comma]
import fs from 'fs';
import { getDocument } from '../../../../gui/node_modules/pdfjs-dist/legacy/build/pdf.mjs';
import { createCanvas } from '../../../../gui/node_modules/@napi-rs/canvas/index.js';

const [file, pngPages = ''] = process.argv.slice(2);
const doc = await getDocument({ data: new Uint8Array(fs.readFileSync(file)),
  standardFontDataUrl: new URL('../../../../gui/node_modules/pdfjs-dist/standard_fonts/', import.meta.url).pathname.replace(/^\/([A-Z]:)/, '$1') }).promise;
const meta = await doc.getMetadata();
const page1 = await doc.getPage(1);
const view = page1.view;
const texts = [];
for (let n = 1; n <= doc.numPages; n++) {
  const page = await doc.getPage(n);
  const content = await page.getTextContent();
  texts.push(content.items.map((item) => item.str).join(' '));
}
const all = texts.join('\n');
const sections = [...new Set(all.match(/Section \d+/g) ?? [])];
console.log(JSON.stringify({
  pages: doc.numPages, size_pt: [view[2], view[3]], title_meta: meta.info.Title,
  page1_text_head: texts[0].slice(0, 200),
  tempo_marks: (all.match(/= ?\d+/g) ?? []).slice(0, 5),
  sections_found: sections.length, first_sections: sections.slice(0, 5),
  footer_last: texts[texts.length - 1].slice(-60),
}, null, 1));
for (const n of pngPages.split(',').filter(Boolean).map(Number)) {
  const page = await doc.getPage(n);
  const viewport = page.getViewport({ scale: 2 });
  const canvas = createCanvas(viewport.width, viewport.height);
  await page.render({ canvas, viewport }).promise;
  fs.writeFileSync(file.replace(/\.pdf$/, `.page${n}.png`), canvas.toBuffer('image/png'));
}
