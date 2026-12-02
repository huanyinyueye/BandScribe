import { useEffect, useRef, useState } from 'react';
import { familyLabel } from '../shared/display';
import { ApiError } from '../shared/api';
import { supportsChordReview } from './chordSuggestions';
import { reviewApi } from './reviewApi';
import type { RegionNote, RegionOperation, RegionRequest, RegionResult, Review } from './reviewApi';
import { Hint } from '../shared/Hint';

const operations: { id: RegionOperation; label: string }[] = [
  { id: 'rerun', label: '重新辨識' },
  { id: 'move', label: '移到另一條樂器軌' },
  { id: 'voice', label: '移到同軌的另一聲部' },
  { id: 'transpose', label: '移調' },
  { id: 'quantize', label: '拍位量化' },
  { id: 'chords', label: '自動校正和弦' },
];

function describeNotes(notes?: RegionNote[], showVoice = false) {
  return notes?.map((note) => {
    const name = `${['C', 'C♯', 'D', 'E♭', 'E', 'F', 'F♯', 'G', 'A♭', 'A', 'B♭', 'B'][note.pitch % 12]}${Math.floor(note.pitch / 12) - 1}`;
    const tab = note.string != null && note.fret != null ? `，${note.string} 弦 ${note.fret} 格` : '';
    const voice = showVoice || note.voice === 2 ? `，第 ${note.voice} 聲部` : '';
    return `${name}（第 ${Number((note.pos_q + 1).toFixed(3))} 拍，時值 ${Number(note.dur_q.toFixed(3))}${tab}${voice}）`;
  }).join('、') || '—';
}

// Region reruns may use other transcribers than the whole song; the backend
// accepts the ones pipeline.RegionTranscribers lists for the stem.
const REGION_PITCHED_ENGINES = [
  { id: 'muscriptor_medium', label: 'MuScriptor（細節多）' },
  { id: 'basic_pitch', label: 'Basic Pitch（快、少漏音）' },
  { id: 'muscriptor_medium,basic_pitch', label: '兩者交叉驗證（少誤判）' },
];
const REGION_DRUM_ENGINES = [
  { id: 'adtof', label: 'ADTOF' },
  { id: 'muscriptor_medium', label: 'MuScriptor' },
  { id: 'adtof,muscriptor_medium', label: '兩者合併' },
];

export function RegionReview({ projectId, review, blocked, trackId, setTrackId, newTrackId,
  range, playhead, barCount, stems, scoreOnly, boundaries, onSelect, onBusy, onChange }: {
  projectId: string;
  review: Review;
  blocked: boolean;
  trackId: string | null;
  setTrackId: (id: string) => void;
  newTrackId: string | null;
  range: [number, number] | null;
  playhead: number;
  barCount: number;
  stems: string[];
  scoreOnly: boolean;
  boundaries: (first: number, last: number) => number[] | null;
  onSelect: (first: number, last: number) => boolean;
  onBusy: (busy: boolean) => void;
  onChange: () => Promise<boolean>;
}) {
  const [operation, setOperation] = useState<RegionOperation>(scoreOnly ? 'transpose' : 'rerun');
  const [options, setOptions] = useState({ target: '', stem: '', semitones: '1', grid: '16', voice: '1', engine: '', sensitivity: '' });
  const [manual, setManual] = useState<{ first: string; last: string } | null>(null);
  const [unplayableSelection, setUnplayableSelection] = useState('');
  const [preview, setPreview] = useState<{ key: string; result: RegionResult } | null>(null);
  const [undo, setUndo] = useState<{ token: string; revision: number } | null>(null);
  const [busy, setBusy] = useState<'preview' | 'apply' | 'undo' | null>(null);
  const [error, setError] = useState('');
  const [message, setMessage] = useState('');
  const [command, setCommand] = useState('');
  const [commandError, setCommandError] = useState('');
  const pending = useRef<AbortController | null>(null);
  const firstSelected = range?.[0], lastSelected = range?.[1];
  const start = manual?.first ?? String(firstSelected ?? playhead + 1);
  const end = manual?.last ?? String(lastSelected ?? playhead + 1);
  const first = Number(start) - 1, last = Number(end) - 1;
  const validRange = Number.isInteger(first) && Number.isInteger(last) && first >= 0 && first <= last && last < barCount;
  const source = review.tracks.find((track) => track.id === trackId);
  const targets = review.tracks.filter((track) => track.id !== trackId && (track.kind === 'drums') === (source?.kind === 'drums'));
  const stemOptions = stems.filter((stem) => (stem === 'drums') === (source?.kind === 'drums'));
  const stem = stemOptions.includes(options.stem) ? options.stem
    : stemOptions.includes(source?.family ?? '') ? source!.family : stemOptions[0] ?? '';
  const target = targets.some((track) => track.id === options.target) ? options.target : '';
  const times = operation === 'rerun' && validRange ? boundaries(first, last) : null;
  const semitones = Number(options.semitones);
  const version = { score_hash: review.score_hash, revision: review.revision };
  const engineChoices = stem === 'drums' ? REGION_DRUM_ENGINES : REGION_PITCHED_ENGINES;
  const engine = engineChoices.some((choice) => choice.id === options.engine) ? options.engine : '';
  const rerunOptions = {
    stem, boundaries: times ?? undefined,
    ...(engine ? { engines: engine.split(',') } : {}),
    ...(options.sensitivity ? { sensitivity: Number(options.sensitivity) } : {}),
  };
  const operationOptions = operation === 'rerun' ? rerunOptions
    : operation === 'move' ? { target_track_id: target }
    : operation === 'transpose' ? { semitones }
    : operation === 'quantize' ? { grid: Number(options.grid) }
    : operation === 'voice' ? { from_voice: Number(options.voice), to_voice: 3 - Number(options.voice) } : {};
  const request: RegionRequest = { ...version, operation, track_id: trackId ?? '', first_bar: first, last_bar: last, ...operationOptions };
  const key = JSON.stringify(request);
  const result = preview?.key === key ? preview.result : null;
  const hasChanges = result?.bars.some((bar) => bar.added || bar.removed);
  const canPreview = !!source && validRange && (
    operation === 'rerun' ? !!stem && !!times
      : operation === 'move' ? !!target
        : operation === 'transpose' ? source.kind !== 'drums' && Number.isInteger(semitones) && semitones !== 0 && Math.abs(semitones) <= 12
          : operation === 'chords' ? supportsChordReview(source) : true);
  const canUndo = !!undo && undo.revision === review.revision;

  useEffect(() => { setManual(null); }, [firstSelected, lastSelected]);
  useEffect(() => {
    if (!newTrackId) return;
    setOptions((current) => ({ ...current, target: newTrackId }));
  }, [newTrackId]);
  useEffect(() => () => pending.current?.abort(), []);

  const changeOptions = (patch: Partial<typeof options>) => setOptions((current) => ({ ...current, ...patch }));

  async function handleFailure(failure: unknown, fallback: string) {
    if (failure instanceof ApiError && failure.code === 'review_version_changed') {
      setPreview(null);
      setUndo(null);
      if (await onChange()) setMessage('已載入最新修訂，請重新預覽選區。');
      else setError('無法載入最新修訂，請再試一次。');
      return;
    }
    if (failure instanceof ApiError && failure.code === 'region_token_expired') {
      setPreview(null);
      setUndo(null);
      setError('選區操作已過期，請重新預覽。');
      return;
    }
    setError(failure instanceof Error ? failure.message : fallback);
  }

  function useCommand() {
    const text = command.normalize('NFKC').trim().replace(/\s+/g, ' ');
    const transpose = /^(升|降)\s*([1-9]|1[0-2])\s*半音$/.exec(text);
    const quantize = /^量化\s*1\s*\/\s*(4|8|16|32)$/.exec(text);
    const voice = /^移到\s*第\s*([12])\s*聲部$/.exec(text);
    const move = /^移到\s+(.+)$/.exec(text);
    let next: RegionOperation;
    if (transpose) {
      if (source?.kind === 'drums') {
        setCommandError('鼓組請用鼓件名稱改音。');
        return;
      }
      next = 'transpose';
      changeOptions({ semitones: `${transpose[1] === '降' ? '-' : ''}${transpose[2]}` });
    } else if (quantize) {
      next = 'quantize';
      changeOptions({ grid: quantize[1] });
    } else if (voice) {
      next = 'voice';
      changeOptions({ voice: String(3 - Number(voice[1])) });
    } else if (text === '重新辨識' && !scoreOnly) {
      next = 'rerun';
    } else if (text === '校正和弦') {
      if (!supportsChordReview(source)) {
        setCommandError('和弦校正請選可定音的五線譜軌或吉他 TAB 軌。');
        return;
      }
      next = 'chords';
    } else if (move) {
      const matches = targets.filter((track) => track.name.normalize('NFKC').toLowerCase() === move[1].toLowerCase());
      if (matches.length !== 1) {
        setCommandError(matches.length ? '有同名軌道，請在目的軌道清單選擇。' : '找不到可移入的軌道，請確認完整軌名。');
        return;
      }
      next = 'move';
      changeOptions({ target: matches[0].id });
    } else {
      setCommandError('請使用提示中的指令。');
      return;
    }
    setOperation(next);
    setCommandError('');
    setError('');
    setMessage('已帶入設定，可預覽選區的變更。');
    setPreview(null);
  }

  async function getPreview() {
    if (!canPreview || busy || blocked) return;
    if (firstSelected !== first + 1 || lastSelected !== last + 1) {
      const selectedForPlayback = onSelect(first, last);
      if (!selectedForPlayback && !scoreOnly) return;
    }
    const controller = new AbortController();
    pending.current = controller;
    setBusy('preview'); onBusy(true); setError(''); setMessage(''); setPreview(null);
    try {
      const result = await reviewApi.previewRegion(projectId, request, controller.signal);
      if (!controller.signal.aborted) setPreview({ key, result });
    } catch (failure) {
      if (!controller.signal.aborted) await handleFailure(failure, '無法預覽選區。');
    } finally {
      pending.current = null; setBusy(null); onBusy(false);
    }
  }

  async function commit(kind: 'apply' | 'undo') {
    const token = kind === 'apply' ? result?.token : canUndo ? undo?.token : undefined;
    if (!token || busy || blocked) return;
    setBusy(kind); onBusy(true); setError(''); setMessage('');
    try {
      const saved = await (kind === 'apply' ? reviewApi.applyRegion(projectId, token) : reviewApi.undoRegion(projectId, token));
      setPreview(null);
      setUndo(saved.undo_token ? { token: saved.undo_token, revision: saved.revision } : null);
      setMessage(kind === 'apply' ? '已套用到修訂譜。' : '已撤銷上一次選區修改。');
      await onChange();
    } catch (failure) {
      await handleFailure(failure, '無法更新選區。');
    } finally {
      setBusy(null); onBusy(false);
    }
  }

  const disabled = blocked || busy !== null;
  return (
    <section className="al" aria-label="選區校正">
      <div className="review-range">
        <Hint text={scoreOnly ? '在譜上拖曳或輸入要校正的小節。' : '拖曳波形或輸入要校正的小節。'} />
        <label className="review-field">起始小節<input type="number" min={1} max={barCount} value={start} disabled={disabled}
          onChange={(event) => setManual({ first: event.target.value, last: end })} /></label>
        <label className="review-field">結束小節<input type="number" min={1} max={barCount} value={end} disabled={disabled}
          onChange={(event) => setManual({ first: start, last: event.target.value })} /></label>
        <button type="button" className="btn" disabled={disabled || !validRange}
          onClick={() => setUnplayableSelection(onSelect(first, last) ? '' : `${first}-${last}`)}>選取</button>
      </div>
      {scoreOnly && unplayableSelection === `${first}-${last}` && (
        <p className="al-state" role="status">這些小節在反覆播放時會分開。仍可預覽校正。</p>
      )}
      <label className="review-field">來源軌道
        <select value={trackId ?? ''} disabled={disabled} onChange={(event) => setTrackId(event.target.value)}>
          {review.tracks.map((track) => <option key={track.id} value={track.id}>{track.name}</option>)}
        </select>
      </label>
      <label className="review-field">校正方式
        <select value={operation} disabled={disabled} onChange={(event) => { setOperation(event.target.value as RegionOperation); setError(''); setMessage(''); }}>
          {operations.filter((entry) => !scoreOnly || entry.id !== 'rerun')
            .map((entry) => <option key={entry.id} value={entry.id}>{entry.label}</option>)}
        </select>
      </label>
      <details>
        <summary>用文字設定校正</summary>
        <form className="al" onSubmit={(event) => { event.preventDefault(); useCommand(); }}>
          <label className="review-field">校正指令
            <input type="text" value={command} disabled={disabled} maxLength={100}
              onChange={(event) => { setCommand(event.target.value); setCommandError(''); }} />
          </label>
          <Hint text={`例：升 2 半音、降 2 半音、量化 1/16、移到第 2 聲部、移到 小提琴、${scoreOnly ? '' : '重新辨識、'}校正和弦。`} />
          <button type="submit" className="btn" disabled={disabled || !command.trim()}>帶入指令</button>
          {commandError && <p className="msg bad" role="alert">{commandError}</p>}
        </form>
      </details>
      {operation === 'rerun' && (stemOptions.length ? <label className="review-field">模型使用的錄音
        <select value={stem} disabled={disabled} onChange={(event) => changeOptions({ stem: event.target.value })}>
          {stemOptions.map((entry) => <option key={entry} value={entry}>{familyLabel(entry)}分軌</option>)}
        </select>
      </label> : <p className="al-state">這條軌道需要先有可用的分離錄音。</p>)}
      {operation === 'rerun' && stemOptions.length > 0 && <>
        <label className="review-field">辨識模型
          <select value={engine} disabled={disabled} onChange={(event) => changeOptions({ engine: event.target.value })}>
            <option value="">與整首轉譜相同</option>
            {engineChoices.map((choice) => <option key={choice.id} value={choice.id}>{choice.label}</option>)}
          </select>
        </label>
        <label className="review-field">靈敏度 {options.sensitivity ? Number(options.sensitivity).toFixed(2) : '（與整首相同）'}
          <input type="range" min={0} max={0.9} step={0.05} disabled={disabled}
            value={options.sensitivity || '0.5'} title="越低保留越多不確定的音"
            onChange={(event) => changeOptions({ sensitivity: event.target.value })} />
        </label>
      </>}
      {operation === 'rerun' && stemOptions.length > 0 && validRange && !times && <p className="al-state">選區須對應錄音內的有效小節。</p>}
      {operation === 'move' && <label className="review-field">目的軌道
        <select value={target} disabled={disabled} onChange={(event) => changeOptions({ target: event.target.value })}>
          <option value="">選擇目的軌道</option>
          {targets.map((track) => <option key={track.id} value={track.id}>{track.name}</option>)}
        </select>
      </label>}
      {operation === 'voice' && <label className="review-field">聲部移動方向
        <select value={options.voice} disabled={disabled} onChange={(event) => changeOptions({ voice: event.target.value })}>
          <option value="1">第 1 聲部 → 第 2 聲部</option>
          <option value="2">第 2 聲部 → 第 1 聲部</option>
        </select>
      </label>}
      {operation === 'transpose' && <label className="review-field">半音（−12 至 12）
        <input type="number" min={-12} max={12} value={options.semitones} disabled={disabled}
          onChange={(event) => changeOptions({ semitones: event.target.value })} />
      </label>}
      {operation === 'quantize' && <label className="review-field">拍位格線
        <select value={options.grid} disabled={disabled} onChange={(event) => changeOptions({ grid: event.target.value })}>
          {[4, 8, 16, 32].map((grid) => <option key={grid} value={grid}>{grid} 分音符</option>)}
        </select>
      </label>}
      {operation === 'chords' && <Hint text="找出前後相同的和弦之間只有一個音偏差半音的情況。可先核對是哪一個音，再套用。" />}
      <div className="review-actions">
        <button type="button" className="btn primary" disabled={disabled || !canPreview} onClick={() => void getPreview()}>
          {busy === 'preview' ? (operation === 'rerun' ? '辨識中…' : '計算中…') : '預覽變更'}
        </button>
        {busy === 'preview' && <button type="button" className="btn" onClick={() => pending.current?.abort()}>取消預覽</button>}
        {canUndo && <button type="button" className="btn" disabled={disabled} onClick={() => void commit('undo')}>撤銷選區修改</button>}
      </div>
      {busy === 'preview' && operation === 'rerun' && <p className="al-state" role="status">切換頁面後會繼續辨識，回到這裡可查看結果。</p>}
      {error && <p className="msg bad" role="alert">{error}</p>}
      {message && <p className="al-state" role="status">{message}</p>}
      {result && <div className="al" aria-label="選區差異">
        {!!result.skipped_notes && <p className="al-state">有 {result.skipped_notes} 個辨識音無法排入目前的指法，已從預覽略過。</p>}
        {!!result.kept_manual && <p className="al-state">保留 {result.kept_manual} 個手動修改的音。</p>}
        {result.changed_notes != null && <p className="al-state" role="status">
          {result.changed_notes ? `找到 ${result.changed_notes} 個可校正的音。` : '這個選區沒有符合條件的音。'}
        </p>}
        <table className="al-list">
          <thead><tr><th>小節・軌道</th><th>原譜</th><th>修訂後</th></tr></thead>
          <tbody>{result.bars.map((bar) => (
            <tr key={`${bar.track_id}/${bar.bar}`}>
              <td>{bar.bar + 1}・{review.tracks.find((track) => track.id === bar.track_id)?.name ?? bar.track_id}</td>
              <td>{bar.before} 音{bar.removed && operation !== 'voice' ? `，移除 ${bar.removed}` : ''}{bar.before_notes?.length ? <div>{describeNotes(bar.before_notes, operation === 'voice')}</div> : null}</td>
              <td>{bar.after} 音{bar.added ? `，${operation === 'voice' ? '移動' : '新增'} ${bar.added}` : ''}{bar.after_notes?.length ? <div>{describeNotes(bar.after_notes, operation === 'voice')}</div> : null}</td>
            </tr>
          ))}</tbody>
        </table>
        {!hasChanges && result.changed_notes == null && <p className="al-state" role="status">這個選區的音符沒有變更。</p>}
        <button type="button" className="btn primary" disabled={disabled || !result.token || !hasChanges}
          onClick={() => void commit('apply')}>套用到修訂譜</button>
      </div>}
    </section>
  );
}
