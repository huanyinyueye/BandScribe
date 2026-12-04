import { useEffect, useMemo, useState } from 'react';
import { createPortal } from 'react-dom';
import * as alphaTab from '@coderline/alphatab';
import { t, type Key } from '../shared/i18n';
import { I } from '../shared/icons';
import { PdfIcons } from './pdfIcons';
import './PdfExport.css';
import {
  availableNotations, canvasTextImage, downloadPdf, layoutScore, pageToSvg, pagesToPdf, parseGlyphFont, pdfFilename, printPages,
} from './scorePdf';
import type { GlyphFont, PdfNotation, ScorePages } from './scorePdf';

const PREVIEW_PAGES = 8;
const svgUrl = (svg: string) => `data:image/svg+xml;charset=utf-8,${encodeURIComponent(svg)}`;
const megabytes = (bytes: number) => bytes >= 1 << 20 ? `${(bytes / (1 << 20)).toFixed(1)} MB` : `${Math.max(1, Math.round(bytes / 1024))} KB`;

const NOTATIONS: { mode: PdfNotation; title: Key; icon: keyof typeof PdfIcons }[] = [
  { mode: 'both', title: 'export.pdfBoth', icon: 'staffTab' },
  { mode: 'score', title: 'export.pdfScore', icon: 'staff' },
  { mode: 'tab', title: 'export.pdfTab', icon: 'tab' },
  { mode: 'numbered', title: 'export.pdfNumbered', icon: 'numbered' },
];

let glyphFont: Promise<GlyphFont> | null = null;
function loadGlyphFont(): Promise<GlyphFont> {
  glyphFont ??= fetch('/font/Bravura.svg')
    .then((response) => response.ok ? response.text() : Promise.reject(new Error(t('export.pdfFontFailed'))))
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
  const [busy, setBusy] = useState<'' | 'pdf' | 'print' | 'preview'>('');
  const [error, setError] = useState('');
  const [done, setDone] = useState('');
  const [warnings, setWarnings] = useState<string[]>([]);
  // The printed title and subtitle; empty title falls back to the score's own.
  const [heading, setHeading] = useState('');
  const [subtitle, setSubtitle] = useState('');
  const [preview, setPreview] = useState<{ pages: string[]; total: number } | null>(null);
  const [zoomed, setZoomed] = useState<number | null>(null);

  useEffect(() => setTarget(defaultTrack), [defaultTrack]);
  useEffect(() => { setError(''); setDone(''); setWarnings([]); setPreview(null); }, [score, target, notation, heading, subtitle]);
  useEffect(() => {
    if (!score) return;
    const own = score.title.trim();
    setHeading(own && own.toLowerCase() !== 'input' ? own : title);
    setSubtitle(score.subTitle || score.artist || '');
  }, [score, title]);

  const selected = target != null && tracks.some((track) => track.index === target) ? [target] : [];
  const modes = useMemo(() => score ? availableNotations(score, selected) : ['both' as PdfNotation],
    [score, selected.join(',')]);  // eslint-disable-line react-hooks/exhaustive-deps
  const mode = modes.includes(notation) ? notation : 'both';
  const trackName = selected.length ? tracks.find((track) => track.index === selected[0])?.name : undefined;

  const layoutNow = async (): Promise<ScorePages> => {
    const font = await loadGlyphFont();
    // Let the busy state paint before the synchronous layout.
    await new Promise((resolve) => window.setTimeout(resolve, 30));
    return layoutScore(alphaTab, score!, font, { tracks: selected, notation: mode, title, titleOverride: heading, subtitle });
  };
  const missingNote = (layout: ScorePages) => layout.missingGlyphs
    ? [t('export.pdfMissingGlyphs', { count: layout.missingGlyphs })] : [];

  async function run(kind: 'pdf' | 'print' | 'preview') {
    if (!score || busy) return;
    setBusy(kind);
    setError('');
    setDone('');
    setWarnings([]);
    try {
      const layout = await layoutNow();
      if (kind === 'preview') {
        setPreview({ pages: layout.pages.slice(0, PREVIEW_PAGES).map((page) => svgUrl(pageToSvg(page))), total: layout.pages.length });
        setWarnings(missingNote(layout));
        return;
      }
      if (kind === 'print') {
        await printPages(layout);
        setDone(t('export.pdfPrinted', { count: layout.pages.length }));
        setWarnings(missingNote(layout));
        return;
      }
      const result = await pagesToPdf(layout, canvasTextImage);
      downloadPdf(result.bytes, pdfFilename(layout.title, trackName, selected[0]));
      setDone(t('export.pdfCreated', { count: result.pages, size: megabytes(result.bytes.length) }));
      setWarnings([
        ...missingNote(layout),
        ...(result.imageTexts ? [t('export.pdfImageTexts', { count: result.imageTexts })] : []),
        ...(result.droppedTexts ? [t('export.pdfDroppedTexts', { count: result.droppedTexts })] : []),
      ]);
    } catch (failure) {
      setError(failure instanceof Error && failure.message ? failure.message : t('export.pdfFailed'));
    } finally {
      setBusy('');
    }
  }

  const off = disabled || !score || !!busy;
  return <div className="al pdf-export">
    <label className="al">
      {t('export.pdfRange')}
      <select value={target ?? ''} disabled={off} onChange={(event) => setTarget(event.target.value === '' ? null : Number(event.target.value))}>
        <option value="">{t('export.pdfWholeScore')}</option>
        {tracks.map((track) => <option key={track.index} value={track.index}>{track.name || t('export.pdfTrackN', { n: track.index + 1 })}</option>)}
      </select>
    </label>
    <label className="al">
      {t('export.pdfTitle')}
      <input value={heading} disabled={off} onChange={(event) => setHeading(event.target.value)} placeholder={title} />
    </label>
    <label className="al">
      {t('export.pdfSubtitle')}
      <input value={subtitle} disabled={off} onChange={(event) => setSubtitle(event.target.value)} placeholder={t('export.pdfSubtitlePlaceholder')} />
    </label>
    <div className="seg glyphs" role="radiogroup" aria-label={t('export.pdfNotation')}>
      {NOTATIONS.map(({ mode: value, title, icon }) => {
        const hint = t(title);
        const Icon = PdfIcons[icon];
        const usable = modes.includes(value);
        return <button key={value} type="button" role="radio" aria-checked={mode === value} className={mode === value ? 'on' : ''}
          disabled={off || !usable} title={usable ? hint : t('export.pdfNotationUnavailable', { hint })} aria-label={hint}
          onClick={() => setNotation(value)}><Icon /></button>;
      })}
    </div>
    <button type="button" className="btn block" disabled={off} onClick={() => void run('preview')} title={t('export.pdfPreviewTip')}>
      <I.eye />{busy === 'preview' ? t('export.pdfLayingOut') : t('export.pdfPreview')}
    </button>
    {preview && (
      <div className="pdf-pages" aria-label={t('export.pdfPagesPreview')}>
        {preview.pages.map((url, index) => (
          <button type="button" key={index} className="pdf-thumb" onClick={() => setZoomed(index)} title={t('export.pdfPageN', { n: index + 1 })}>
            <img src={url} alt={t('export.pdfPageN', { n: index + 1 })} /><span>{index + 1}</span>
          </button>
        ))}
        {preview.total > preview.pages.length && <span className="pdf-more">{t('export.pdfMorePages', { count: preview.total - preview.pages.length })}</span>}
      </div>
    )}
    {preview && zoomed != null && createPortal(
      <div className="pdf-zoom" role="dialog" aria-label={t('export.pdfPageN', { n: zoomed + 1 })} onClick={() => setZoomed(null)}>
        <img src={preview.pages[zoomed]} alt={t('export.pdfPageN', { n: zoomed + 1 })} />
        <span className="pdf-zoom-n">{zoomed + 1} / {preview.total}</span>
      </div>, document.body)}
    <button type="button" className="btn block" disabled={off} onClick={() => void run('pdf')} title={t('export.pdfDownloadTip')}>
      <PdfIcons.pdf />{busy === 'pdf' ? t('export.pdfLayingOutPdf') : t('export.pdfDownload')}
    </button>
    <button type="button" className="btn block" disabled={off} onClick={() => void run('print')} title={t('export.pdfPrintTip')}>
      <PdfIcons.print />{busy === 'print' ? t('export.pdfPreparingPrint') : t('export.pdfPrint')}
    </button>
    {busy && <span className="al-state" role="status">{t('export.pdfLargeNote')}</span>}
    {done && !busy && <span className="al-state" role="status"><I.ok />{done}</span>}
    {!busy && warnings.map((text) => <div key={text} className="msg warn" role="status"><I.warn />{text}</div>)}
    {error && <div className="msg bad" role="alert"><I.error />{error}</div>}
  </div>;
}
