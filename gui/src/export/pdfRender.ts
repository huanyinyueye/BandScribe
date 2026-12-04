// Headless PDF page used by `bandscribe-cli pdf`: the CLI serves the score and this page over localhost,
// opens it in the system's Edge in headless mode, and receives the finished PDF bytes by POST.
import * as alphaTab from '@coderline/alphatab';
import { canvasTextImage, layoutScore, pagesToPdf, parseGlyphFont } from './scorePdf';
import type { PdfNotation } from './scorePdf';
import { t } from '../shared/i18n';

const query = new URLSearchParams(location.search);
const status = document.getElementById('status');
const say = (text: string) => { if (status) status.textContent = text; };

async function render() {
  const scoreUrl = query.get('score');
  const resultUrl = query.get('result');
  if (!scoreUrl || !resultUrl) throw new Error(t('export.renderMissingParams'));
  const [bytes, font] = await Promise.all([
    fetch(scoreUrl).then((response) => response.ok ? response.arrayBuffer() : Promise.reject(new Error(t('export.renderScoreFailed', { status: response.status })))),
    fetch('/font/Bravura.svg').then((response) => response.ok ? response.text() : Promise.reject(new Error(t('export.pdfFontFailed')))),
  ]);
  const score = alphaTab.importer.ScoreLoader.loadScoreFromBytes(new Uint8Array(bytes), new alphaTab.Settings());
  const tracks = (query.get('tracks') ?? '').split(',').filter(Boolean).map(Number);
  const notation = (query.get('notation') ?? 'both') as PdfNotation;
  say(t('export.renderLayingOut'));
  const layout = layoutScore(alphaTab, score, parseGlyphFont(font), { tracks, notation, title: query.get('title') ?? '' });
  const result = await pagesToPdf(layout, canvasTextImage);
  const response = await fetch(resultUrl, {
    method: 'POST', body: new Uint8Array(result.bytes).buffer,
    headers: {
      'Content-Type': 'application/pdf', 'X-Pdf-Pages': String(result.pages),
      'X-Pdf-Image-Texts': String(result.imageTexts), 'X-Pdf-Dropped-Texts': String(result.droppedTexts),
    },
  });
  if (!response.ok) throw new Error(t('export.renderPostFailed', { status: response.status }));
  say(t('export.renderDone', { count: result.pages }));
}

render().catch((error: unknown) => {
  const message = error instanceof Error ? error.message : String(error);
  say(message);
  const errorUrl = query.get('error');
  if (errorUrl) void fetch(errorUrl, { method: 'POST', body: message });
});
