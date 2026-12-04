import { useEffect, useRef, useState } from 'react';
import { familyLabel } from '../shared/display';
import { ApiError } from '../shared/api';
import { supportsChordReview } from './chordSuggestions';
import { reviewApi } from './reviewApi';
import type { RegionNote, RegionOperation, RegionRequest, RegionResult, Review } from './reviewApi';
import { Hint } from '../shared/Hint';
import { t } from '../shared/i18n';
import type { Key } from '../shared/i18n';

const operations: { id: RegionOperation; label: Key }[] = [
  { id: 'rerun', label: 'editors.regionOpRerun' },
  { id: 'move', label: 'editors.regionOpMove' },
  { id: 'voice', label: 'editors.regionOpVoice' },
  { id: 'transpose', label: 'editors.regionOpTranspose' },
  { id: 'quantize', label: 'editors.regionOpQuantize' },
  { id: 'chords', label: 'editors.regionOpChords' },
];

function describeNotes(notes?: RegionNote[], showVoice = false) {
  return notes?.map((note) => {
    const name = `${['C', 'C♯', 'D', 'E♭', 'E', 'F', 'F♯', 'G', 'A♭', 'A', 'B♭', 'B'][note.pitch % 12]}${Math.floor(note.pitch / 12) - 1}`;
    const tab = note.string != null && note.fret != null;
    const voice = showVoice || note.voice === 2;
    const key: Key = tab ? (voice ? 'editors.regionNoteTabVoice' : 'editors.regionNoteTab')
      : voice ? 'editors.regionNoteVoice' : 'editors.regionNote';
    return t(key, {
      name, beat: Number((note.pos_q + 1).toFixed(3)), dur: Number(note.dur_q.toFixed(3)),
      string: note.string ?? '', fret: note.fret ?? '', voice: note.voice ?? '',
    });
  }).join(t('editors.listSep')) || '—';
}

// Region reruns may use other transcribers than the whole song; the backend
// accepts the ones pipeline.RegionTranscribers lists for the stem.
const REGION_PITCHED_ENGINES = [
  { id: 'muscriptor_medium', label: () => t('editors.regionEngineMuscriptor') },
  { id: 'basic_pitch', label: () => t('editors.regionEngineBasicPitch') },
  { id: 'muscriptor_medium,basic_pitch', label: () => t('editors.regionEngineCrossCheck') },
];
const REGION_DRUM_ENGINES = [
  { id: 'adtof', label: () => 'ADTOF' },
  { id: 'muscriptor_medium', label: () => 'MuScriptor' },
  { id: 'adtof,muscriptor_medium', label: () => t('editors.regionEngineMerge') },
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
      if (await onChange()) setMessage(t('editors.regionReloaded'));
      else setError(t('editors.regionReloadFailed'));
      return;
    }
    if (failure instanceof ApiError && failure.code === 'region_token_expired') {
      setPreview(null);
      setUndo(null);
      setError(t('editors.regionExpired'));
      return;
    }
    setError(failure instanceof Error ? failure.message : fallback);
  }

  function useCommand() {
    const text = command.normalize('NFKC').trim().replace(/\s+/g, ' ');
    // Chinese commands, plus the English ones the English hint lists.
    const transpose = /^(升|降)\s*([1-9]|1[0-2])\s*半音$/.exec(text)
      ?? /^(up|down)\s*([1-9]|1[0-2])(?:\s*semitones?)?$/i.exec(text);
    const quantize = /^(?:量化|quantize)\s*1\s*\/\s*(4|8|16|32)$/i.exec(text);
    const voice = /^移到\s*第\s*([12])\s*聲部$/.exec(text) ?? /^(?:move\s+)?to\s+voice\s*([12])$/i.exec(text);
    const move = /^(?:移到|move\s+to)\s+(.+)$/i.exec(text);
    let next: RegionOperation;
    if (transpose) {
      if (source?.kind === 'drums') {
        setCommandError(t('editors.cmdDrumsTranspose'));
        return;
      }
      next = 'transpose';
      const down = transpose[1] === '降' || transpose[1].toLowerCase() === 'down';
      changeOptions({ semitones: `${down ? '-' : ''}${transpose[2]}` });
    } else if (quantize) {
      next = 'quantize';
      changeOptions({ grid: quantize[1] });
    } else if (voice) {
      next = 'voice';
      changeOptions({ voice: String(3 - Number(voice[1])) });
    } else if ((text === '重新辨識' || /^re-?transcribe$/i.test(text)) && !scoreOnly) {
      next = 'rerun';
    } else if (text === '校正和弦' || /^fix\s+chords$/i.test(text)) {
      if (!supportsChordReview(source)) {
        setCommandError(t('editors.cmdChordsTrack'));
        return;
      }
      next = 'chords';
    } else if (move) {
      const matches = targets.filter((track) => track.name.normalize('NFKC').toLowerCase() === move[1].toLowerCase());
      if (matches.length !== 1) {
        setCommandError(t(matches.length ? 'editors.cmdTrackAmbiguous' : 'editors.cmdTrackNotFound'));
        return;
      }
      next = 'move';
      changeOptions({ target: matches[0].id });
    } else {
      setCommandError(t('editors.cmdUnknown'));
      return;
    }
    setOperation(next);
    setCommandError('');
    setError('');
    setMessage(t('editors.cmdApplied'));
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
      if (!controller.signal.aborted) await handleFailure(failure, t('editors.regionPreviewFailed'));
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
      setMessage(t(kind === 'apply' ? 'editors.appliedToRevision' : 'editors.regionUndone'));
      await onChange();
    } catch (failure) {
      await handleFailure(failure, t('editors.regionUpdateFailed'));
    } finally {
      setBusy(null); onBusy(false);
    }
  }

  const disabled = blocked || busy !== null;
  return (
    <section className="al" aria-label={t('editors.regionAria')}>
      <div className="review-range">
        <Hint text={t(scoreOnly ? 'editors.regionHintScore' : 'editors.regionHintWave')} />
        <label className="review-field">{t('editors.firstBar')}<input type="number" min={1} max={barCount} value={start} disabled={disabled}
          onChange={(event) => setManual({ first: event.target.value, last: end })} /></label>
        <label className="review-field">{t('editors.lastBar')}<input type="number" min={1} max={barCount} value={end} disabled={disabled}
          onChange={(event) => setManual({ first: start, last: event.target.value })} /></label>
        <button type="button" className="btn" disabled={disabled || !validRange}
          onClick={() => setUnplayableSelection(onSelect(first, last) ? '' : `${first}-${last}`)}>{t('editors.regionSelect')}</button>
      </div>
      {scoreOnly && unplayableSelection === `${first}-${last}` && (
        <p className="al-state" role="status">{t('editors.regionRepeatSplit')}</p>
      )}
      <label className="review-field">{t('editors.sourceTrack')}
        <select value={trackId ?? ''} disabled={disabled} onChange={(event) => setTrackId(event.target.value)}>
          {review.tracks.map((track) => <option key={track.id} value={track.id}>{track.name}</option>)}
        </select>
      </label>
      <label className="review-field">{t('editors.regionOperation')}
        <select value={operation} disabled={disabled} onChange={(event) => { setOperation(event.target.value as RegionOperation); setError(''); setMessage(''); }}>
          {operations.filter((entry) => !scoreOnly || entry.id !== 'rerun')
            .map((entry) => <option key={entry.id} value={entry.id}>{t(entry.label)}</option>)}
        </select>
      </label>
      <details>
        <summary>{t('editors.regionCommandSummary')}</summary>
        <form className="al" onSubmit={(event) => { event.preventDefault(); useCommand(); }}>
          <label className="review-field">{t('editors.regionCommand')}
            <input type="text" value={command} disabled={disabled} maxLength={100}
              onChange={(event) => { setCommand(event.target.value); setCommandError(''); }} />
          </label>
          <Hint text={t(scoreOnly ? 'editors.regionCommandExampleScore' : 'editors.regionCommandExample')} />
          <button type="submit" className="btn" disabled={disabled || !command.trim()}>{t('editors.regionUseCommand')}</button>
          {commandError && <p className="msg bad" role="alert">{commandError}</p>}
        </form>
      </details>
      {operation === 'rerun' && (stemOptions.length ? <label className="review-field">{t('editors.regionStem')}
        <select value={stem} disabled={disabled} onChange={(event) => changeOptions({ stem: event.target.value })}>
          {stemOptions.map((entry) => <option key={entry} value={entry}>{t('editors.regionStemOption', { family: familyLabel(entry) })}</option>)}
        </select>
      </label> : <p className="al-state">{t('editors.regionNoStem')}</p>)}
      {operation === 'rerun' && stemOptions.length > 0 && <>
        <label className="review-field">{t('editors.regionEngine')}
          <select value={engine} disabled={disabled} onChange={(event) => changeOptions({ engine: event.target.value })}>
            <option value="">{t('editors.regionEngineSame')}</option>
            {engineChoices.map((choice) => <option key={choice.id} value={choice.id}>{choice.label()}</option>)}
          </select>
        </label>
        <label className="review-field">{t('editors.regionSensitivity', {
          value: options.sensitivity ? Number(options.sensitivity).toFixed(2) : t('editors.regionSensitivitySame') })}
          <input type="range" min={0} max={0.9} step={0.05} disabled={disabled}
            value={options.sensitivity || '0.5'} title={t('editors.regionSensitivityTip')}
            onChange={(event) => changeOptions({ sensitivity: event.target.value })} />
        </label>
      </>}
      {operation === 'rerun' && stemOptions.length > 0 && validRange && !times && <p className="al-state">{t('editors.regionNeedsBars')}</p>}
      {operation === 'move' && <label className="review-field">{t('editors.targetTrack')}
        <select value={target} disabled={disabled} onChange={(event) => changeOptions({ target: event.target.value })}>
          <option value="">{t('editors.chooseTargetTrack')}</option>
          {targets.map((track) => <option key={track.id} value={track.id}>{track.name}</option>)}
        </select>
      </label>}
      {operation === 'voice' && <label className="review-field">{t('editors.voiceDirection')}
        <select value={options.voice} disabled={disabled} onChange={(event) => changeOptions({ voice: event.target.value })}>
          <option value="1">{t('common.voiceN', { n: 1 })} → {t('common.voiceN', { n: 2 })}</option>
          <option value="2">{t('common.voiceN', { n: 2 })} → {t('common.voiceN', { n: 1 })}</option>
        </select>
      </label>}
      {operation === 'transpose' && <label className="review-field">{t('editors.semitonesRange')}
        <input type="number" min={-12} max={12} value={options.semitones} disabled={disabled}
          onChange={(event) => changeOptions({ semitones: event.target.value })} />
      </label>}
      {operation === 'quantize' && <label className="review-field">{t('editors.quantizeGrid')}
        <select value={options.grid} disabled={disabled} onChange={(event) => changeOptions({ grid: event.target.value })}>
          {[4, 8, 16, 32].map((grid) => <option key={grid} value={grid}>{t('editors.gridNote', { n: grid })}</option>)}
        </select>
      </label>}
      {operation === 'chords' && <Hint text={t('editors.regionChordsHint')} />}
      <div className="review-actions">
        <button type="button" className="btn primary" disabled={disabled || !canPreview} onClick={() => void getPreview()}>
          {busy === 'preview' ? t(operation === 'rerun' ? 'editors.transcribing' : 'editors.computing') : t('editors.previewChanges')}
        </button>
        {busy === 'preview' && <button type="button" className="btn" onClick={() => pending.current?.abort()}>{t('editors.cancelPreview')}</button>}
        {canUndo && <button type="button" className="btn" disabled={disabled} onClick={() => void commit('undo')}>{t('editors.regionUndo')}</button>}
      </div>
      {busy === 'preview' && operation === 'rerun' && <p className="al-state" role="status">{t('editors.regionKeepsRunning')}</p>}
      {error && <p className="msg bad" role="alert">{error}</p>}
      {message && <p className="al-state" role="status">{message}</p>}
      {result && <div className="al" aria-label={t('editors.regionDiff')}>
        {!!result.skipped_notes && <p className="al-state">{t('editors.regionSkipped', { count: result.skipped_notes })}</p>}
        {!!result.kept_manual && <p className="al-state">{t('editors.regionKeptManual', { count: result.kept_manual })}</p>}
        {result.changed_notes != null && <p className="al-state" role="status">
          {result.changed_notes ? t('editors.regionFound', { count: result.changed_notes }) : t('editors.regionNoneMatch')}
        </p>}
        <table className="al-list">
          <thead><tr><th>{t('editors.colBarTrack')}</th><th>{t('editors.colBefore')}</th><th>{t('editors.colAfter')}</th></tr></thead>
          <tbody>{result.bars.map((bar) => (
            <tr key={`${bar.track_id}/${bar.bar}`}>
              <td>{bar.bar + 1} · {review.tracks.find((track) => track.id === bar.track_id)?.name ?? bar.track_id}</td>
              <td>{bar.removed && operation !== 'voice'
                ? t('editors.regionNotesRemoved', { count: bar.before, removed: bar.removed })
                : t('editors.regionNotes', { count: bar.before })}{bar.before_notes?.length ? <div>{describeNotes(bar.before_notes, operation === 'voice')}</div> : null}</td>
              <td>{bar.added
                ? t(operation === 'voice' ? 'editors.regionNotesMoved' : 'editors.regionNotesAdded', { count: bar.after, added: bar.added })
                : t('editors.regionNotes', { count: bar.after })}{bar.after_notes?.length ? <div>{describeNotes(bar.after_notes, operation === 'voice')}</div> : null}</td>
            </tr>
          ))}</tbody>
        </table>
        {!hasChanges && result.changed_notes == null && <p className="al-state" role="status">{t('editors.regionUnchanged')}</p>}
        <button type="button" className="btn primary" disabled={disabled || !result.token || !hasChanges}
          onClick={() => void commit('apply')}>{t('editors.applyToRevision')}</button>
      </div>}
    </section>
  );
}
