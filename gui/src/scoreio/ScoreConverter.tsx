import { lazy, Suspense, useEffect, useMemo, useRef, useState } from 'react';
import type * as alphaTab from '@coderline/alphatab';
import { exportMidi } from '../export/exportMidi';
import { normalizeSinglePassRepeat } from '../review/playbackRepeats';
import { api, ApiError, response, type CatalogScore, type PdfEngine } from '../shared/api';
import { WavyProgress } from '../shared/Loader';
import { t } from '../shared/i18n';
import { I } from '../shared/icons';
import { musicXmlFormats, readMusicXml } from './musicXml';
import ScoreCatalog from './ScoreCatalog';
import { maxEditableTracks, prepareEditableScore, type EditableScore } from './editableScoreImport';
import { PageLoading } from '../app/Loading';
import { askConfirm } from '../shared/Dialog';

const PdfPreview = lazy(() => import('./PdfPreview'));
export const REFERENCE_FORMATS = ['.gp', '.gpx', '.gp3', '.gp4', '.gp5', ...musicXmlFormats];
// MIDI is read by the server (internal/midiimport) and comes back as MusicXML for the same preview and import.
const MIDI_FORMATS = ['.mid', '.midi'];
const FORMATS = ['.pdf', ...REFERENCE_FORMATS, '.atex', '.alphatex', ...MIDI_FORMATS];
const midiToMusicXml = async (file: File) => (await response(`/api/scores/midi?${new URLSearchParams({ name: file.name })}`,
  { method: 'POST', body: file })).arrayBuffer();
const MAX_FILE_SIZE = 64 * 1024 * 1024;

function exportGuitarPro(score: alphaTab.model.Score, engine: typeof alphaTab) {
  const normalized = normalizeSinglePassRepeat(score, engine);
  return new Uint8Array(new engine.exporter.Gp7Exporter().export(normalized)).buffer;
}

function download(data: ArrayBuffer | Uint8Array, name: string) {
  const bytes = data instanceof Uint8Array ? new Uint8Array(data).buffer : data;
  const url = URL.createObjectURL(new Blob([bytes]));
  const link = document.createElement('a');
  link.href = url;
  link.download = name;
  document.body.appendChild(link);
  link.click();
  link.remove();
  window.setTimeout(() => URL.revokeObjectURL(url), 30_000);
}

function ScorePreview({ score, engine, onError }: {
  score: alphaTab.model.Score;
  engine: typeof alphaTab;
  onError: (message: string) => void;
}) {
  const host = useRef<HTMLDivElement>(null);
  const viewer = useRef<alphaTab.AlphaTabApi | null>(null);
  const [track, setTrack] = useState(0);
  useEffect(() => {
    if (!host.current) return;
    const view = new engine.AlphaTabApi(host.current, {
      core: { fontDirectory: '/font/' },
      display: { layoutMode: engine.LayoutMode.Page },
    });
    viewer.current = view;
    view.error.on(() => onError(t('scoreio.previewFailed')));
    return () => { viewer.current = null; view.destroy(); };
  }, [engine, onError]);
  useEffect(() => { viewer.current?.renderScore(score, [track]); }, [score, track]);
  return (
    <>
      <div className="actions">
        <label htmlFor="convert-track">{t('scoreio.previewTrack')}</label>
        <select id="convert-track" value={track} onChange={(event) => setTrack(Number(event.target.value))}>
          {score.tracks.map((entry, index) => <option value={index} key={index}>{entry.name || t('scoreio.trackN', { n: index + 1 })}</option>)}
        </select>
        <span className="muted">{t('scoreio.barCount', { n: score.masterBars.length, count: score.masterBars.length })}</span>
      </div>
      <div className="convert-paper"><div ref={host} /></div>
    </>
  );
}

export function useScoreImport() {
  const [file, setFile] = useState<File | null>(null);
  const [loadedScore, setLoadedScore] = useState<{
    score: alphaTab.model.Score; engine: typeof alphaTab; musicXml?: { completeTies: boolean };
  } | null>(null);
  const [recognized, setRecognized] = useState<{ bytes: ArrayBuffer; extension: string } | null>(null);
  const [pdfSupport, setPdfSupport] = useState<'checking' | 'available' | 'missing' | 'installing' | 'error'>('checking');
  const [engine, setEngine] = useState<PdfEngine | null>(null);
  const [pdfCheckAttempt, setPdfCheckAttempt] = useState(0);
  const [pdfPage, setPdfPage] = useState(1);
  // Set when the score came from 開啟樂譜: go straight to the review if it converts cleanly.
  const [autoCreate, setAutoCreate] = useState<File | null>(null);
  const [reading, setReading] = useState(false);
  const [recognizing, setRecognizing] = useState(false);
  const [attaching, setAttaching] = useState(false);
  const [creating, setCreating] = useState(false);
  const [created, setCreated] = useState<{ file: File; id: string } | null>(null);
  const [createError, setCreateError] = useState('');
  const [attachError, setAttachError] = useState('');
  const [error, setError] = useState('');
  const [notice, setNotice] = useState('');
  const request = useRef<AbortController | null>(null);
  const catalogRequest = useRef<AbortController | null>(null);
  const pdf = !!file && /\.pdf$/i.test(file.name);
  const name = file?.name.replace(/\.[^.]+$/, '') ?? 'score';

  const retryPdfSupport = () => {
    setPdfSupport('checking');
    setPdfCheckAttempt((attempt) => attempt + 1);
  };
  useEffect(() => {
    if (!pdf) return;
    const controller = new AbortController();
    let timer = 0;
    const check = () => api.pdfSupport(controller.signal).then((status) => {
      if (controller.signal.aborted) return;
      setEngine(status);
      setPdfSupport(status.available ? 'available' : status.installing ? 'installing' : 'missing');
      // Follow a running download until the engine is ready or the download fails.
      if (status.installing) timer = window.setTimeout(check, 700);
    }).catch(() => {
      if (!controller.signal.aborted) setPdfSupport('error');
    });
    void check();
    return () => { controller.abort(); window.clearTimeout(timer); };
  }, [pdf, pdfCheckAttempt]);
  const installEngine = async () => {
    try {
      setEngine(await api.installPdfEngine());
      retryPdfSupport();
    } catch { setPdfSupport('error'); }
  };
  useEffect(() => () => { request.current?.abort(); catalogRequest.current?.abort(); }, []);

  const selectPdf = (next: File) => {
    retryPdfSupport();
    setFile(next);
    setPdfPage(1);
    setLoadedScore(null);
    setRecognized(null);
    setAttachError('');
  };

  const openCatalog = async (entry: CatalogScore) => {
    if (reading || recognizing || attaching || catalogRequest.current) return;
    const controller = new AbortController();
    catalogRequest.current = controller;
    setReading(true);
    setError('');
    setNotice('');
    try {
      const blob = await api.catalogPdf(entry.id, controller.signal);
      if (blob.size > MAX_FILE_SIZE) throw new Error(t('scoreio.fileTooLarge'));
      selectPdf(new File([blob], `${entry.title.replace(/[\\/:*?"<>|]/g, '-')}.pdf`, { type: 'application/pdf' }));
    } catch (failure) {
      if (!controller.signal.aborted) setError(failure instanceof Error ? failure.message : t('scoreio.catalogPdfFailed'));
    } finally {
      catalogRequest.current = null;
      if (!controller.signal.aborted) setReading(false);
    }
  };

  const open = async (next?: File, auto = false) => {
    if (!next || reading || recognizing || attaching) return;
    setAutoCreate(auto ? next : null);
    setError('');
    setNotice('');
    const extension = next.name.slice(next.name.lastIndexOf('.')).toLowerCase();
    if (!FORMATS.includes(extension)) {
      setError(t('scoreio.unsupportedFormat'));
      return;
    }
    if (next.size > MAX_FILE_SIZE) {
      setError(t('scoreio.fileTooLarge'));
      return;
    }
    setAttachError('');
    if (extension === '.pdf') {
      selectPdf(next);
      return;
    }
    setReading(true);
    try {
      const engine = await import('@coderline/alphatab');
      const midi = MIDI_FORMATS.includes(extension);
      const musicXml = midi ? readMusicXml(await midiToMusicXml(next), engine)
        : musicXmlFormats.includes(extension) ? readMusicXml(await next.arrayBuffer(), engine) : undefined;
      const parsed = musicXml?.score ?? (extension === '.atex' || extension === '.alphatex'
        ? engine.importer.ScoreLoader.loadAlphaTex(await next.text())
        : engine.importer.ScoreLoader.loadScoreFromBytes(new Uint8Array(await next.arrayBuffer())));
      if (!parsed.tracks.length || !parsed.masterBars.length) throw new Error(t('scoreio.scoreEmpty'));
      setFile(next);
      setLoadedScore({ score: parsed, engine, musicXml });
      setRecognized(null);
      if (midi) setNotice(t('arrange.midiNotice', { tracks: parsed.tracks.length, bars: parsed.masterBars.length }));
    } catch (failure) {
      setError(failure instanceof ApiError ? failure.message : t('scoreio.readFailed'));
    } finally {
      setReading(false);
    }
  };

  const recognize = async () => {
    if (!file || reading || request.current || attaching) return;
    const controller = new AbortController();
    request.current = controller;
    setRecognizing(true);
    setError('');
    setNotice('');
    try {
      const result = await api.recognizePdf(file, controller.signal);
      const engine = await import('@coderline/alphatab');
      controller.signal.throwIfAborted();
      const musicXml = readMusicXml(result.bytes, engine);
      const { score } = musicXml;
      if (!score.tracks.length || !score.masterBars.length) throw new Error(t('scoreio.noTracksOrBars'));
      setLoadedScore({ score, engine, musicXml });
      setRecognized(result);
      setNotice(t('scoreio.recognizeDone'));
    } catch (failure) {
      if (controller.signal.aborted) setNotice(t('scoreio.recognizeStopped'));
      else setError(failure instanceof Error ? failure.message : t('scoreio.recognizeFailed'));
    } finally {
      request.current = null;
      setRecognizing(false);
    }
  };

  const attach = async (upload: (file: File) => Promise<void>) => {
    if (!file || !loadedScore || recognizing || reading || attaching) return;
    setAttaching(true);
    setAttachError('');
    try {
      const extension = file.name.slice(file.name.lastIndexOf('.')).toLowerCase();
      const reference = recognized
        ? new File([recognized.bytes], `${name}${recognized.extension}`)
        : REFERENCE_FORMATS.includes(extension) ? file
          : new File([exportGuitarPro(loadedScore.score, loadedScore.engine)], `${name}.gp`);
      await upload(reference);
    } catch (failure) {
      const detail = failure instanceof Error ? failure.message : String(failure);
      setAttachError(t('scoreio.attachFailed', { detail }));
    } finally {
      setAttaching(false);
    }
  };

  const createProject = async (score: EditableScore, open: (id: string) => Promise<void>) => {
    if (!file || reading || recognizing || creating) return;
    setCreating(true);
    setCreateError('');
    try {
      const project = await api.createScoreProject(file, score, recognized);
      setCreated({ file, id: project.id });
      await open(project.id);
    } catch (failure) {
      setCreateError(failure instanceof Error ? failure.message : String(failure));
    } finally {
      setCreating(false);
    }
  };

  return {
    file, loadedScore, recognized, pdf, name, pdfSupport, engine, installEngine, pdfPage, setPdfPage, reading, recognizing, attaching,
    error, setError, attachError, notice, retryPdfSupport, open, openCatalog, recognize, stop: () => request.current?.abort(), attach,
    creating, created: created?.file === file ? created.id : null, createError, createProject,
    autoCreate: autoCreate && autoCreate === file ? autoCreate : null, clearAutoCreate: () => setAutoCreate(null),
  };
}

export function ScoreConverter({ session, reviewProject, onAttachReference, onOpenCreated }: {
  session: ReturnType<typeof useScoreImport>;
  reviewProject: { name: string; reference: string | null } | null;
  onAttachReference: (file: File) => Promise<void>;
  onOpenCreated: (id: string) => Promise<void>;
}) {
  const {
    file, loadedScore, recognized, pdf, name, pdfSupport, engine, installEngine, pdfPage, setPdfPage, reading, recognizing, attaching,
    error, setError, attachError, notice, retryPdfSupport, open, openCatalog, recognize, stop, attach,
    creating, created, createError, createProject, autoCreate, clearAutoCreate,
  } = session;
  const [over, setOver] = useState(false);
  const [converting, setConverting] = useState(false);
  const input = useRef<HTMLInputElement>(null);
  const preview = useRef<HTMLDivElement>(null);
  const strict = useMemo(() => loadedScore
    ? prepareEditableScore(loadedScore.score, name, loadedScore.engine.model.Clef)
    : null, [loadedScore, name]);
  const canRecover = loadedScore?.musicXml && strict?.tracks?.some((entry) => 'reason' in entry);
  const [recovery, setRecovery] = useState<{ source: typeof loadedScore; splitVoices: boolean } | null>(null);
  const recover = !!canRecover && recovery?.source === loadedScore;
  const repaired = useMemo(() => recover && loadedScore
    ? prepareEditableScore(loadedScore.score, name, loadedScore.engine.model.Clef, { recover: true })
    : strict, [loadedScore, name, recover, strict]);
  const canSplitVoices = recover && repaired?.tracks?.some((entry) => 'reason' in entry && entry.canSplitVoices);
  const splitVoices = !!canSplitVoices && recovery?.splitVoices === true;
  const editable = useMemo(() => {
    if (!splitVoices || !loadedScore?.musicXml) return repaired;
    if (!loadedScore.musicXml.completeTies) return { error: t('scoreio.tiesIncomplete') } as const;
    return prepareEditableScore(loadedScore.score, name, loadedScore.engine.model.Clef, { recover: true, splitVoices: true });
  }, [loadedScore, name, splitVoices, repaired]);
  const [choice, setChoice] = useState<{ source: typeof editable; tracks: Set<number> } | null>(null);
  const candidates = editable && 'tracks' in editable ? editable.tracks : undefined;
  const available = candidates?.flatMap((entry, index) => 'track' in entry ? [index] : []) ?? [];
  const hasCompanions = candidates?.some((entry) => 'track' in entry && entry.companionOf);
  const exceedsSplitLimit = hasCompanions && available.length > maxEditableTracks;
  const selected = choice?.source === editable ? choice.tracks
    : new Set(exceedsSplitLimit ? [] : available.slice(0, maxEditableTracks));
  const busy = reading || recognizing || attaching || creating || converting;
  // 開啟樂譜: when every track converts as is, skip the track picker and open the review.
  useEffect(() => {
    if (!autoCreate || !loadedScore || busy) return;
    clearAutoCreate();
    if (!editable || !('tracks' in editable) || !editable.select || !candidates || available.length === 0 ||
        available.length !== candidates.length || available.length > maxEditableTracks) return;
    void createProject(editable.select(new Set(available)), onOpenCreated);
  }, [autoCreate, loadedScore, busy, editable, candidates, available, clearAutoCreate, createProject, onOpenCreated]);
  const convertible = !pdf && !loadedScore?.musicXml && strict?.tracks?.length === available.length &&
    available.length > 0 && available.length <= maxEditableTracks && strict?.select;

  const save = async (format: 'gp' | 'mid' | 'musicxml') => {
    if (!loadedScore) return;
    const { score, engine } = loadedScore;
    setError('');
    try {
      if (format === 'gp') {
        download(exportGuitarPro(score, engine), `${t('scoreio.convertedName', { name })}.gp`);
      } else if (format === 'mid') {
        download(exportMidi(score, engine), `${t('scoreio.convertedName', { name })}.mid`);
      } else if (convertible) {
        setConverting(true);
        const bytes = await api.convertScoreMusicXML(convertible(new Set(available)));
        download(bytes, `${t('scoreio.convertedName', { name })}.musicxml`);
      }
    } catch (failure) {
      setError(failure instanceof Error ? failure.message : t('scoreio.saveFailed'));
    } finally {
      if (format === 'musicxml') setConverting(false);
    }
  };

  return (
    <>
      <div className="view-h"><h1>{t('scoreio.title')}</h1></div>
      <p className="start-intro">{t('scoreio.intro')}</p>
      <button className={`drop convert-drop ${over ? 'over' : ''}`} type="button" disabled={busy}
        onClick={() => input.current?.click()}
        onDragOver={(event) => { event.preventDefault(); setOver(true); }}
        onDragLeave={() => setOver(false)}
        onDrop={(event) => { event.preventDefault(); setOver(false); if (!busy) void open(event.dataTransfer.files[0]); }}>
        <I.score size={24} />
        <span className="drop-main">{reading ? t('scoreio.reading') : t('scoreio.dropHint')}</span>
        <span className="drop-sub">PDF · Guitar Pro · MusicXML / MXL · MIDI · alphaTex</span>
      </button>
      <input ref={input} type="file" accept={FORMATS.join(',')} hidden aria-label={t('scoreio.title')}
        onChange={(event) => { void open(event.currentTarget.files?.[0]); event.currentTarget.value = ''; }} />
      <ScoreCatalog disabled={busy} onOpen={openCatalog} />
      {error && <p className="msg bad" role="alert"><I.error />{error}</p>}
      {notice && <p className="note" role="status">{notice}</p>}
      {recognized && !recognizing && <button className="btn" onClick={() => {
        preview.current?.focus();
        preview.current?.scrollIntoView({ block: 'start' });
      }}>{t('scoreio.showRecognized')}</button>}
      {file && pdf && (
        <section className="sec setup-section">
          <h2>{file.name}</h2>
          <p>{t('scoreio.pdfIntro')}</p>
          {pdfSupport === 'missing' && <>
            <p className="note">{t('scoreio.engineIntro', { version: engine?.version ?? '', mb: Math.round((engine?.total ?? 85e6) / 1e6) })}</p>
            {engine?.error && <p className="msg bad" role="alert"><I.error />{engine.error}</p>}
            <div className="actions">
              <button className="btn primary" type="button" onClick={() => void installEngine()}><I.download />{t('scoreio.downloadEngine')}</button>
            </div>
          </>}
          {pdfSupport === 'installing' && engine && (
            <div className="engine-progress" role="status">
              <WavyProgress value={engine.total ? Math.min(1, engine.received / engine.total) : 0} label={t('scoreio.downloadEngine')} />
              <span className="note">{engine.received < engine.total
                ? t('scoreio.downloadingEngine', { received: (engine.received / 1e6).toFixed(0), total: (engine.total / 1e6).toFixed(0) })
                : t('scoreio.unpacking')}</span>
            </div>
          )}
          {pdfSupport === 'error' && <p className="msg bad" role="alert"><I.error />{t('scoreio.engineCheckFailed')}</p>}
          {pdfSupport === 'error' && <button className="btn" type="button" onClick={retryPdfSupport}>{t('scoreio.checkAgain')}</button>}
          {pdfSupport === 'checking' && <p className="note" role="status">{t('scoreio.checkingEngine')}</p>}
          {pdfSupport === 'available' && <div className="actions">
            <button className="btn primary" disabled={busy} onClick={() => void recognize()}>
              <I.score />{recognizing ? t('scoreio.recognizing') : recognized ? t('scoreio.recognizeAgain') : t('scoreio.recognize')}
            </button>
            {recognizing && <button className="btn" onClick={stop}>{t('scoreio.stopRecognize')}</button>}
          </div>}
          {recognizing && <p className="note" role="status">{t('scoreio.recognizeBackground')}</p>}
          <Suspense fallback={<PageLoading text={t('scoreio.openingPdf')} />}>
            <PdfPreview key={file.name + file.lastModified + file.size} file={file} page={pdfPage} onPageChange={setPdfPage} />
          </Suspense>
        </section>
      )}
      {loadedScore && (
        <section className="sec setup-section">
          <div className="convert-header"><I.score /><h2>{pdf ? t('scoreio.recognizedTitle') : file?.name}</h2></div>
          <div className="actions">
            {recognized && <button className="btn" onClick={() => download(recognized.bytes, name + recognized.extension)}>
              <I.download />{t('scoreio.downloadMusicXml')}
            </button>}
            {convertible && <button className="btn" disabled={busy} onClick={() => void save('musicxml')}>
              <I.download />{converting ? t('scoreio.convertingMusicXml') : t('scoreio.downloadMusicXml')}
            </button>}
            <button className="btn" disabled={busy} onClick={() => void save('gp')}><I.download />{t('scoreio.downloadGp')}</button>
            <button className="btn" disabled={busy} onClick={() => void save('mid')}><I.download />{t('scoreio.downloadMidi')}</button>
          </div>
          <p className="note">{t('scoreio.formatNote')}</p>
          {editable && <div className="sec">
            <h3>{t('scoreio.createTitle')}</h3>
            {canRecover && <label>
              <input type="checkbox" checked={recover} disabled={busy}
                onChange={(event) => setRecovery(event.currentTarget.checked
                  ? { source: loadedScore, splitVoices: false } : null)} /> {t('scoreio.tryRepair')}
            </label>}
            {canSplitVoices && <div>
              <label>
                <input type="checkbox" checked={splitVoices} disabled={busy}
                  onChange={(event) => setRecovery({ source: loadedScore, splitVoices: event.currentTarget.checked })} />
                {t('scoreio.splitVoices')}
              </label>
            </div>}
            {!editable.tracks ? <p className="note">{editable.error}</p> : <>
              <p className="note">{t('scoreio.pickTracks')}</p>
              {editable.splitStaves && <p className="note">{hasCompanions
                ? t('scoreio.splitStavesCompanions')
                : t('scoreio.splitStaves')}</p>}
              <div aria-label={t('scoreio.tracksGroup')} role="group">
                {editable.tracks.map((entry, index) => <div key={index}>
                  {'track' in entry ? <label>
                    <input type="checkbox" checked={selected.has(index)} disabled={busy} onChange={(event) => {
                      const tracks = new Set(selected);
                      if (event.currentTarget.checked) tracks.add(index);
                      else tracks.delete(index);
                      setChoice({ source: editable, tracks });
                    }} /> {entry.name}
                  </label> : <p className="note">{t('scoreio.trackUnsupported', { name: entry.name, reason: entry.reason })}</p>}
                </div>)}
              </div>
              {recover && (hasCompanions || editable.meterChanges.length > 0 || editable.tracks.some((entry, index) =>
                'track' in entry && entry.remappedBars?.length && selected.has(index))) && (
                <div aria-label={t('scoreio.repairPreview')} role="group">
                  <p className="note">{t('scoreio.repairNote')}</p>
                  {hasCompanions && <p className="note">{t('scoreio.companionNote')}</p>}
                  <ul>
                    {editable.meterChanges.map(({ bar, original, effective }) =>
                      <li key={bar}>{t('scoreio.meterChange', { bar, original, effective })}</li>)}
                    {editable.tracks.map((entry, index) => 'track' in entry && selected.has(index) &&
                      !!entry.remappedBars?.length && <li key={entry.track.id}>
                        {t('scoreio.mergedVoices', { name: entry.name, bars: entry.remappedBars.map((bar) => {
                          const { numerator, denominator } = editable.bars[bar - 1];
                          return t('scoreio.mergedBar', { bar, meter: `${numerator}/${denominator}` });
                        }).join(t('scoreio.listSep')) })}
                      </li>)}
                    {editable.tracks.map((entry, index) => 'track' in entry && entry.companionOf &&
                      <li key={entry.track.id}>{t(selected.has(index) ? 'scoreio.companionTrack' : 'scoreio.companionTrackUnselected', { name: entry.name })}</li>)}
                  </ul>
                </div>
              )}
              {available.length > 0 && <>
                <p className="note">{t(editable.pickup ? 'scoreio.editableNotePickup' : 'scoreio.editableNote')}</p>
                <div className="actions">
                  <button className="btn primary" disabled={busy || selected.size === 0 || selected.size > maxEditableTracks}
                    onClick={() => void createProject(editable.select(selected), onOpenCreated)}>
                    <I.edit />{creating ? t('scoreio.creatingProject') : t('scoreio.createAndReview')}
                  </button>
                  {created && <button className="btn" disabled={busy}
                    onClick={() => void onOpenCreated(created).catch((error: Error) => setError(error.message))}>{t('scoreio.openCreated')}</button>}
                </div>
                {available.length > maxEditableTracks && <p className="note">{exceedsSplitLimit
                  ? t('scoreio.maxTracksSplit', { max: maxEditableTracks, n: available.length })
                  : t('scoreio.maxTracks', { max: maxEditableTracks })}</p>}
              </>}
            </>}
            {createError && <p className="msg bad" role="alert"><I.error />{createError}</p>}
          </div>}
          {reviewProject && (
            <>
              <p className="note">{t('scoreio.attachNote', { name: reviewProject.name })}</p>
              <button className="btn" disabled={busy} onClick={async () => {
                if (reviewProject.reference && !await askConfirm({ title: t('scoreio.replaceRefTitle'),
                  body: t('scoreio.replaceRefBody', { name: reviewProject.name, reference: reviewProject.reference }), confirm: t('scoreio.replace') })) return;
                void attach(onAttachReference);
              }}><I.score />{attaching ? t('scoreio.attaching') : t('scoreio.attachAndReview')}</button>
              {attachError && <p className="msg bad" role="alert"><I.error />{attachError}</p>}
            </>
          )}
          <div ref={preview} tabIndex={-1} role="region" aria-label={t('scoreio.scorePreview')}>
            <ScorePreview key={name} score={loadedScore.score} engine={loadedScore.engine} onError={setError} />
          </div>
        </section>
      )}
      <p className="note"><I.info />{t('scoreio.rightsNote')}</p>
    </>
  );
}
