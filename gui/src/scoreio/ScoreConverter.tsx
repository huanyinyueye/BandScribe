import { lazy, Suspense, useEffect, useMemo, useRef, useState } from 'react';
import type * as alphaTab from '@coderline/alphatab';
import { exportMidi } from '../export/exportMidi';
import { normalizeSinglePassRepeat } from '../review/playbackRepeats';
import { api, type CatalogScore } from '../shared/api';
import { I } from '../shared/icons';
import { musicXmlFormats, readMusicXml } from './musicXml';
import ScoreCatalog from './ScoreCatalog';
import { maxEditableTracks, prepareEditableScore, type EditableScore } from './editableScoreImport';
import { PageLoading } from '../app/Loading';
import { askConfirm } from '../shared/Dialog';

const PdfPreview = lazy(() => import('./PdfPreview'));
export const REFERENCE_FORMATS = ['.gp', '.gpx', '.gp3', '.gp4', '.gp5', ...musicXmlFormats];
const FORMATS = ['.pdf', ...REFERENCE_FORMATS, '.atex', '.alphatex'];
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
    view.error.on(() => onError('無法顯示樂譜預覽。'));
    return () => { viewer.current = null; view.destroy(); };
  }, [engine, onError]);
  useEffect(() => { viewer.current?.renderScore(score, [track]); }, [score, track]);
  return (
    <>
      <div className="actions">
        <label htmlFor="convert-track">預覽音軌</label>
        <select id="convert-track" value={track} onChange={(event) => setTrack(Number(event.target.value))}>
          {score.tracks.map((entry, index) => <option value={index} key={index}>{entry.name || `音軌 ${index + 1}`}</option>)}
        </select>
        <span className="muted">{score.masterBars.length} 小節</span>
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
  const [pdfSupport, setPdfSupport] = useState<'checking' | 'available' | 'missing' | 'error'>('checking');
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
    api.pdfSupport(controller.signal).then(({ available }) => {
      if (!controller.signal.aborted) setPdfSupport(available ? 'available' : 'missing');
    }).catch(() => {
      if (!controller.signal.aborted) setPdfSupport('error');
    });
    return () => controller.abort();
  }, [pdf, pdfCheckAttempt]);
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
      if (blob.size > MAX_FILE_SIZE) throw new Error('檔案上限為 64 MiB。');
      selectPdf(new File([blob], `${entry.title.replace(/[\\/:*?"<>|]/g, '-')}.pdf`, { type: 'application/pdf' }));
    } catch (failure) {
      if (!controller.signal.aborted) setError(failure instanceof Error ? failure.message : '無法開啟譜庫的 PDF。');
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
      setError('這個格式無法匯入。請選擇 PDF、Guitar Pro、MusicXML 或 alphaTex 樂譜。');
      return;
    }
    if (next.size > MAX_FILE_SIZE) {
      setError('檔案上限為 64 MiB。');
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
      const musicXml = musicXmlFormats.includes(extension) ? readMusicXml(await next.arrayBuffer(), engine) : undefined;
      const parsed = musicXml?.score ?? (extension === '.atex' || extension === '.alphatex'
        ? engine.importer.ScoreLoader.loadAlphaTex(await next.text())
        : engine.importer.ScoreLoader.loadScoreFromBytes(new Uint8Array(await next.arrayBuffer())));
      if (!parsed.tracks.length || !parsed.masterBars.length) throw new Error('樂譜沒有可用的內容。');
      setFile(next);
      setLoadedScore({ score: parsed, engine, musicXml });
      setRecognized(null);
    } catch {
      setError('無法讀取樂譜。請確認檔案格式與副檔名相符，而且檔案完整。');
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
      if (!score.tracks.length || !score.masterBars.length) throw new Error('找不到可讀取的音軌或小節。');
      setLoadedScore({ score, engine, musicXml });
      setRecognized(result);
      setNotice('辨識完成。請比對原譜與辨識結果。');
    } catch (failure) {
      if (controller.signal.aborted) setNotice('已停止辨識。');
      else setError(failure instanceof Error ? failure.message : 'PDF 辨識失敗。');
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
      setAttachError(`無法加入參考譜。${detail}`);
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
    file, loadedScore, recognized, pdf, name, pdfSupport, pdfPage, setPdfPage, reading, recognizing, attaching,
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
    file, loadedScore, recognized, pdf, name, pdfSupport, pdfPage, setPdfPage, reading, recognizing, attaching,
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
    if (!loadedScore.musicXml.completeTies) return { error: '無法完整接續 MusicXML 原始延音線，已停止拆軌。' } as const;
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
        download(exportGuitarPro(score, engine), `${name}-轉檔.gp`);
      } else if (format === 'mid') {
        download(exportMidi(score, engine), `${name}-轉檔.mid`);
      } else if (convertible) {
        setConverting(true);
        const bytes = await api.convertScoreMusicXML(convertible(new Set(available)));
        download(bytes, `${name}-轉檔.musicxml`);
      }
    } catch (failure) {
      setError(failure instanceof Error ? failure.message : '無法產生這個格式的檔案。');
    } finally {
      if (format === 'musicxml') setConverting(false);
    }
  };

  return (
    <>
      <div className="view-h"><h1>匯入樂譜</h1></div>
      <p className="start-intro">在本機預覽、轉檔，或辨識 PDF 五線譜。這裡可以直接使用，無須下載音訊模型。</p>
      <button className={`drop convert-drop ${over ? 'over' : ''}`} type="button" disabled={busy}
        onClick={() => input.current?.click()}
        onDragOver={(event) => { event.preventDefault(); setOver(true); }}
        onDragLeave={() => setOver(false)}
        onDrop={(event) => { event.preventDefault(); setOver(false); if (!busy) void open(event.dataTransfer.files[0]); }}>
        <I.score size={24} />
        <span className="drop-main">{reading ? '正在讀取…' : '拖入樂譜，或點擊選擇檔案'}</span>
        <span className="drop-sub">PDF · Guitar Pro · MusicXML / MXL · alphaTex</span>
      </button>
      <input ref={input} type="file" accept={FORMATS.join(',')} hidden aria-label="匯入樂譜"
        onChange={(event) => { void open(event.currentTarget.files?.[0]); event.currentTarget.value = ''; }} />
      <ScoreCatalog disabled={busy} onOpen={openCatalog} />
      {error && <p className="msg bad" role="alert"><I.error />{error}</p>}
      {notice && <p className="note" role="status">{notice}</p>}
      {recognized && !recognizing && <button className="btn" onClick={() => {
        preview.current?.focus();
        preview.current?.scrollIntoView({ block: 'start' });
      }}>查看辨識譜面</button>}
      {file && pdf && (
        <section className="sec setup-section">
          <h2>{file.name}</h2>
          <p>PDF 辨識適合清楚的印刷五線譜。掃描品質、手寫譜與六線譜會影響辨識結果。</p>
          {pdfSupport === 'missing' && (
            <p className="note">要把 PDF 轉成可編輯樂譜，請將 Audiveris 安裝在預設位置。
              <a href="https://github.com/Audiveris/audiveris/releases/latest" target="_blank" rel="noreferrer">下載 Audiveris Windows Console 版</a>
            </p>
          )}
          {pdfSupport === 'error' && <p className="msg bad" role="alert"><I.error />無法確認 Audiveris 是否可用。請重新檢查。</p>}
          {(pdfSupport === 'missing' || pdfSupport === 'error') && (
            <button className="btn" type="button" onClick={retryPdfSupport}>重新檢查</button>
          )}
          {pdfSupport === 'checking' && <p className="note" role="status">正在檢查 Audiveris…</p>}
          {pdfSupport === 'available' && <div className="actions">
            <button className="btn primary" disabled={busy} onClick={() => void recognize()}>
              <I.score />{recognizing ? '正在辨識五線譜…' : recognized ? '重新辨識 PDF' : '辨識 PDF'}
            </button>
            {recognizing && <button className="btn" onClick={stop}>停止辨識</button>}
          </div>}
          {recognizing && <p className="note" role="status">切換頁面後會繼續辨識。回到「匯入樂譜」即可查看進度與結果。</p>}
          <Suspense fallback={<PageLoading text="正在開啟 PDF" />}>
            <PdfPreview key={file.name + file.lastModified + file.size} file={file} page={pdfPage} onPageChange={setPdfPage} />
          </Suspense>
        </section>
      )}
      {loadedScore && (
        <section className="sec setup-section">
          <div className="convert-header"><I.score /><h2>{pdf ? '辨識結果' : file?.name}</h2></div>
          <div className="actions">
            {recognized && <button className="btn" onClick={() => download(recognized.bytes, name + recognized.extension)}>
              <I.download />下載 MusicXML
            </button>}
            {convertible && <button className="btn" disabled={busy} onClick={() => void save('musicxml')}>
              <I.download />{converting ? '正在轉換 MusicXML…' : '下載 MusicXML'}
            </button>}
            <button className="btn" disabled={busy} onClick={() => void save('gp')}><I.download />下載 Guitar Pro .gp</button>
            <button className="btn" disabled={busy} onClick={() => void save('mid')}><I.download />下載 MIDI</button>
          </div>
          <p className="note">不同格式對指法、奏法和排版的支援有差異。MIDI 主要保留演奏資料，轉檔後請先校對。</p>
          {editable && <div className="sec">
            <h3>建立可編輯專案</h3>
            {canRecover && <label>
              <input type="checkbox" checked={recover} disabled={busy}
                onChange={(event) => setRecovery(event.currentTarget.checked
                  ? { source: loadedScore, splitVoices: false } : null)} /> 嘗試修復 MusicXML 小節溢出與聲部
            </label>}
            {canSplitVoices && <div>
              <label>
                <input type="checkbox" checked={splitVoices} disabled={busy}
                  onChange={(event) => setRecovery({ source: loadedScore, splitVoices: event.currentTarget.checked })} />
                將超過兩個可編輯聲部的譜表拆成伴隨軌
              </label>
            </div>}
            {editable.error ? <p className="note">{editable.error}</p> : <>
              <p className="note">選擇要帶入審譜的軌道。專案會保留完整原始檔，並使用樂譜合成音播放。</p>
              {editable.splitStaves && <p className="note">{hasCompanions
                ? '上、下譜表可各自選入，拆出的軌道沿用原樂器。'
                : '上、下譜表可各自選入，會以相同樂器的兩軌呈現。每個譜表最多保留兩個聲部。'}</p>}
              <div aria-label="轉入專案的軌道" role="group">
                {editable.tracks.map((entry, index) => <div key={index}>
                  {'track' in entry ? <label>
                    <input type="checkbox" checked={selected.has(index)} disabled={busy} onChange={(event) => {
                      const tracks = new Set(selected);
                      if (event.currentTarget.checked) tracks.add(index);
                      else tracks.delete(index);
                      setChoice({ source: editable, tracks });
                    }} /> {entry.name}
                  </label> : <p className="note">{entry.name} — 無法完整轉入（{entry.reason}）</p>}
                </div>)}
              </div>
              {recover && (hasCompanions || editable.meterChanges.length > 0 || editable.tracks.some((entry, index) =>
                'track' in entry && entry.remappedBars?.length && selected.has(index))) && (
                <div aria-label="MusicXML 修復預覽" role="group">
                  <p className="note">修復只套用到可編輯譜。延長小節會順延之後的拍位，原始檔會完整保留。</p>
                  {hasCompanions && <p className="note">下列伴隨軌各保留一個聲部的原拍位、時值與譜號。同一聲部換譜號時，會分成各自使用固定譜號的軌道。</p>}
                  <ul>
                    {editable.meterChanges.map(({ bar, original, effective }) =>
                      <li key={bar}>第 {bar} 小節：{original} → {effective}</li>)}
                    {editable.tracks.map((entry, index) => 'track' in entry && selected.has(index) &&
                      !!entry.remappedBars?.length && <li key={entry.track.id}>
                        {entry.name}合併未同時發音的聲部：{entry.remappedBars.map((bar) => {
                          const { numerator, denominator } = editable.bars[bar - 1];
                          return `第 ${bar} 小節（${numerator}/${denominator}）`;
                        }).join('、')}
                      </li>)}
                    {editable.tracks.map((entry, index) => 'track' in entry && entry.companionOf &&
                      <li key={entry.track.id}>伴隨軌「{entry.name}」{selected.has(index) ? '' : '（未選入）'}</li>)}
                  </ul>
                </div>
              )}
              {available.length > 0 && <>
                <p className="note">可編輯譜保留音符、拍位和聲部。鼓譜依鼓件音色轉入，特殊擊法與符頭請參照原始檔。曲內調號與變速的細節、反覆、歌詞、奏法及原排版亦以原始檔為準。
                  {editable.pickup && '弱起會以短拍號表示。'}</p>
                <div className="actions">
                  <button className="btn primary" disabled={busy || selected.size === 0 || selected.size > maxEditableTracks}
                    onClick={() => void createProject(editable.select(selected), onOpenCreated)}>
                    <I.edit />{creating ? '正在建立專案…' : '建立專案並前往審譜'}
                  </button>
                  {created && <button className="btn" disabled={busy}
                    onClick={() => void onOpenCreated(created).catch((error: Error) => setError(error.message))}>開啟已建立的專案</button>}
                </div>
                {available.length > maxEditableTracks && <p className="note">每個專案最多選 {maxEditableTracks} 軌。
                  {exceedsSplitLimit && `拆軌後共有 ${available.length} 軌，請勾選要帶入專案的軌道。`}</p>}
              </>}
            </>}
            {createError && <p className="msg bad" role="alert"><I.error />{createError}</p>}
          </div>}
          {reviewProject && (
            <>
              <p className="note">可將這份樂譜加入「{reviewProject.name}」，在審譜頁從「參考譜」開啟對照。</p>
              <button className="btn" disabled={busy} onClick={async () => {
                if (reviewProject.reference && !await askConfirm({ title: '更換參考譜？',
                  body: `「${reviewProject.name}」目前的參考譜是「${reviewProject.reference}」。`, confirm: '更換' })) return;
                void attach(onAttachReference);
              }}><I.score />{attaching ? '正在加入參考譜…' : '加入參考譜並前往審譜'}</button>
              {attachError && <p className="msg bad" role="alert"><I.error />{attachError}</p>}
            </>
          )}
          <div ref={preview} tabIndex={-1} role="region" aria-label="譜面預覽">
            <ScorePreview key={name} score={loadedScore.score} engine={loadedScore.engine} onError={setError} />
          </div>
        </section>
      )}
      <p className="note"><I.info />請確認你有權處理與分享這份樂譜。BandScribe 不保證 PDF 辨識或格式轉換的結果完全正確。</p>
    </>
  );
}
