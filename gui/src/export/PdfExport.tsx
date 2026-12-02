import { useEffect, useMemo, useState } from 'react';
import * as alphaTab from '@coderline/alphatab';
import { I } from '../shared/icons';
import { PdfIcons } from './pdfIcons';
import './PdfExport.css';
import {
  availableNotations, canvasTextImage, downloadPdf, layoutScore, pagesToPdf, parseGlyphFont, pdfFilename, printPages,
} from './scorePdf';
import type { GlyphFont, PdfNotation } from './scorePdf';

const NOTATIONS: { mode: PdfNotation; title: string; icon: keyof typeof PdfIcons }[] = [
  { mode: 'both', title: '標準譜＋TAB', icon: 'staffTab' },
  { mode: 'score', title: '只有標準譜', icon: 'staff' },
  { mode: 'tab', title: '只有 TAB', icon: 'tab' },
  { mode: 'numbered', title: '簡譜（單聲部、無和弦的軌道才能用）', icon: 'numbered' },
];

let glyphFont: Promise<GlyphFont> | null = null;
function loadGlyphFont(): Promise<GlyphFont> {
  glyphFont ??= fetch('/font/Bravura.svg')
    .then((response) => response.ok ? response.text() : Promise.reject(new Error('無法載入音樂字型。')))
    .then(parseGlyphFont)
    .catch((error) => { glyphFont = null; throw error; });
  return glyphFont;
}

/**
 * PDF and print output of the loaded review score, for the export inspector.
 * `score` is the alphaTab score currently shown; it is copied, never changed.
 */
export default function PdfExport({ score, tracks, defaultTrack, title, disabled }: {
  score: alphaTab.model.Score | null;
  tracks: { index: number; name: string }[];
  defaultTrack: number | null;
  title: string;
  disabled?: boolean;
}) {
  const [target, setTarget] = useState<number | null>(defaultTrack);
  const [notation, setNotation] = useState<PdfNotation>('both');
  const [busy, setBusy] = useState<'' | 'pdf' | 'print'>('');
  const [error, setError] = useState('');
  const [done, setDone] = useState('');

  useEffect(() => setTarget(defaultTrack), [defaultTrack]);
  useEffect(() => { setError(''); setDone(''); }, [score, target, notation]);

  const selected = target != null && tracks.some((track) => track.index === target) ? [target] : [];
  const modes = useMemo(() => score ? availableNotations(score, selected) : ['both' as PdfNotation],
    [score, selected.join(',')]);  // eslint-disable-line react-hooks/exhaustive-deps
  const mode = modes.includes(notation) ? notation : 'both';
  const trackName = selected.length ? tracks.find((track) => track.index === selected[0])?.name : undefined;

  async function run(kind: 'pdf' | 'print') {
    if (!score || busy) return;
    setBusy(kind);
    setError('');
    setDone('');
    try {
      const font = await loadGlyphFont();
      // Let the busy state paint before the synchronous layout.
      await new Promise((resolve) => window.setTimeout(resolve, 30));
      const layout = layoutScore(alphaTab, score, font, { tracks: selected, notation: mode, title });
      if (kind === 'print') {
        await printPages(layout);
        setDone(`已送出列印，共 ${layout.pages.length} 頁。`);
        return;
      }
      const result = await pagesToPdf(layout, canvasTextImage);
      downloadPdf(result.bytes, pdfFilename(layout.title, trackName, selected[0]));
      setDone(`已產生 PDF，共 ${result.pages} 頁。`);
    } catch (failure) {
      setError(failure instanceof Error && failure.message ? failure.message : 'PDF 產生失敗。');
    } finally {
      setBusy('');
    }
  }

  const off = disabled || !score || !!busy;
  return <div className="al pdf-export">
    <label className="al">
      PDF 範圍
      <select value={target ?? ''} disabled={off} onChange={(event) => setTarget(event.target.value === '' ? null : Number(event.target.value))}>
        <option value="">整份樂譜</option>
        {tracks.map((track) => <option key={track.index} value={track.index}>{track.name || `軌道 ${track.index + 1}`}</option>)}
      </select>
    </label>
    <div className="seg glyphs" role="radiogroup" aria-label="PDF 記譜方式">
      {NOTATIONS.map(({ mode: value, title: hint, icon }) => {
        const Icon = PdfIcons[icon];
        const usable = modes.includes(value);
        return <button key={value} type="button" role="radio" aria-checked={mode === value} className={mode === value ? 'on' : ''}
          disabled={off || !usable} title={usable ? hint : `${hint}：這個範圍不適用`} aria-label={hint}
          onClick={() => setNotation(value)}><Icon /></button>;
      })}
    </div>
    <button type="button" className="btn block" disabled={off} onClick={() => void run('pdf')} title="A4 版面，含標題、速度、段落、反覆、和弦圖、歌詞與奏法">
      <PdfIcons.pdf />{busy === 'pdf' ? '正在排版 PDF…' : '下載 PDF'}
    </button>
    <button type="button" className="btn block" disabled={off} onClick={() => void run('print')} title="用系統列印對話框列印，或在其中另存成 PDF">
      <PdfIcons.print />{busy === 'print' ? '正在準備列印…' : '列印'}
    </button>
    {busy && <span className="al-state" role="status">大型樂譜需要幾秒鐘。</span>}
    {done && !busy && <span className="al-state" role="status"><I.ok />{done}</span>}
    {error && <div className="msg bad" role="alert"><I.error />{error}</div>}
  </div>;
}
