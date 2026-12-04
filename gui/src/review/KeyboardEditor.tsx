import { useEffect, useState } from 'react';
import { ApiError, json, request } from '../shared/api';
import { I } from '../shared/icons';
import { t } from '../shared/i18n';
import type { Key } from '../shared/i18n';
import { K } from './keyboardIcons';
import type { ReviewVersion } from './reviewApi';
import './KeyboardEditor.css';

type PedalSpan = { bar: number; pos_q: string; end_bar: number; end_pos_q: string };
type HandRange = { notes: number; low: number; high: number };
export type KeyboardReport = ReviewVersion & {
  track_id: string;
  grand_staff: boolean;
  split_pitch: number;
  notes: number;
  right: HandRange;
  left: HandRange;
  overrides: number;
  crossings: number;
  hands: string; // one L or R per track note
  pedals: PedalSpan[];
  transposition: number;
  presets: Record<string, number>;
  bar_lengths: string[];
};

type EditOptions = {
  'set-hand-split': { track_id: string; split_pitch?: number; grand_staff?: boolean;
    overrides?: { note_index: number; hand: 'left' | 'right' | 'auto' }[] };
  'set-sustain-pedal': { track_id: string; pedals?: PedalSpan[]; add?: PedalSpan; remove?: number };
  'set-transposition': { track_id: string; preset?: string; semitones?: number };
};

export type KeyboardEditorProps = {
  projectId: string;
  version: ReviewVersion;
  /** Staff tracks only; tab and drum tracks render nothing. */
  track?: { id: string; name: string; family: string; kind: string };
  firstBar: number;
  lastBar: number;
  /** Index into the track's notes of the selected note, for pinning it to one hand. */
  selectedNote?: number;
  disabled?: boolean;
  onBusy?: (busy: boolean) => void;
  onChanged: () => void | Promise<void>;
};

const pitchNames = ['C', 'C♯', 'D', 'E♭', 'E', 'F', 'F♯', 'G', 'A♭', 'A', 'B♭', 'B'];
const pitchName = (pitch: number) => `${pitchNames[pitch % 12]}${Math.floor(pitch / 12) - 1}`;
const beat = (position: string) => {
  const [n, d = '1'] = position.split('/');
  const value = Number(n) / Number(d);
  return Number.isFinite(value) ? +(value + 1).toFixed(3) : NaN;
};
// "1.5" (1-based beat in quarter notes) → "1/2" (0-based quarter-note position).
const position = (text: string) => {
  const value = Number(text) - 1;
  if (!Number.isFinite(value) || value < 0) return undefined;
  const denominator = 48;
  const numerator = Math.round(value * denominator);
  if (Math.abs(numerator / denominator - value) > 1e-9) return undefined;
  const gcd = (a: number, b: number): number => (b ? gcd(b, a % b) : a);
  const g = gcd(numerator, denominator) || 1;
  return `${numerator / g}/${denominator / g}`;
};

const failures: Record<keyof EditOptions, Key> = {
  'set-hand-split': 'corrections.failHandSplit',
  'set-sustain-pedal': 'corrections.failPedal',
  'set-transposition': 'corrections.failTranspose',
};

const presetLabels: Record<string, Key> = {
  c: 'corrections.presetC',
  bb: 'corrections.presetBb',
  a: 'corrections.presetA',
  f: 'corrections.presetF',
  eb: 'corrections.presetEb',
  g: 'corrections.presetG',
  bb_tenor: 'corrections.presetBbTenor',
  eb_baritone: 'corrections.presetEbBaritone',
  octave_down: 'corrections.presetOctaveDown',
  octave_up: 'corrections.presetOctaveUp',
};

export default function KeyboardEditor({
  projectId, version, track, firstBar, lastBar, selectedNote, disabled, onBusy, onChanged,
}: KeyboardEditorProps) {
  const [query, setQuery] = useState<{ key: string; data?: KeyboardReport; error?: string }>();
  const [split, setSplit] = useState<string>();
  const [pedalStart, setPedalStart] = useState('1');
  const [pedalEnd, setPedalEnd] = useState<string>();
  const [busy, setBusy] = useState(false);
  const [status, setStatus] = useState<{ message: string; error?: boolean }>();
  const { score_hash, revision } = version;
  const trackId = track?.kind === 'staff' ? track.id : undefined;
  const base = `/api/projects/${encodeURIComponent(projectId)}/review`;
  const key = `${projectId}/${score_hash}/${revision}/${trackId}`;
  const report = query?.key === key ? query.data : undefined;
  const queryError = query?.key === key ? query.error : undefined;
  const locked = Boolean(disabled || busy);

  useEffect(() => {
    if (!trackId) return;
    const controller = new AbortController();
    void request<KeyboardReport>(`${base}/keyboard?track_id=${encodeURIComponent(trackId)}`, { signal: controller.signal })
      .then((data) => {
        if (!controller.signal.aborted) {
          setQuery({ key, data });
          setSplit(undefined);
        }
      }, (error: unknown) => {
        if (!controller.signal.aborted) setQuery({ key, error: error instanceof Error ? error.message : t('corrections.keyboardLoadFailed') });
      });
    return () => controller.abort();
  }, [base, key, trackId]);

  if (!trackId) return null;

  const run = async <Operation extends keyof EditOptions>(operation: Operation, options: EditOptions[Operation]) => {
    setBusy(true);
    onBusy?.(true);
    setStatus(undefined);
    try {
      await request(`${base}/score/edit`, json({ score_hash, revision, operation, options }));
      await onChanged();
      setStatus({ message: t('corrections.appliedRevision') });
    } catch (error) {
      const stale = error instanceof ApiError && error.status === 409;
      setStatus({ message: t(stale ? 'corrections.staleScore' : failures[operation]), error: true });
      if (stale) await Promise.resolve(onChanged()).catch(() => undefined);
    } finally {
      setBusy(false);
      onBusy?.(false);
    }
  };

  const splitPitch = Number(split ?? report?.split_pitch ?? 60);
  const splitValid = Number.isInteger(splitPitch) && splitPitch >= 21 && splitPitch <= 108;
  const total = report ? report.right.notes + report.left.notes : 0;
  const rightShare = total ? Math.round(100 * (report?.right.notes ?? 0) / total) : 50;
  const selectedHand = report && selectedNote != null ? report.hands[selectedNote] : undefined;
  const lastLength = report?.bar_lengths?.[lastBar];
  const endText = pedalEnd ?? (lastLength ? String(beat(lastLength)) : '');
  const add: PedalSpan | undefined = (() => {
    const start = position(pedalStart);
    const end = position(endText);
    return start && end && end !== '0/1' ? { bar: firstBar, pos_q: start, end_bar: lastBar, end_pos_q: end } : undefined;
  })();
  const pedals = (report?.pedals ?? []).map((span, index) => ({ span, index }))
    .filter(({ span }) => span.end_bar >= firstBar && span.bar <= lastBar);
  const range = (hand: HandRange) => hand.notes ? `${pitchName(hand.low)}–${pitchName(hand.high)}` : t('corrections.noNotes');

  return <details className="keyboard-editor">
    <summary>{t(track?.family === 'piano' ? 'corrections.keyboardSummaryPiano' : 'corrections.keyboardSummaryStaff')}</summary>
    {!report && (queryError ? <p className="al-state error" role="alert">{queryError}</p>
      : <p className="al-state" role="status">{t('corrections.keyboardLoading')}</p>)}
    {report && <fieldset className="keyboard-fields" disabled={locked}>
      <div className="keyboard-row">
        <button type="button" className={`btn keyboard-icon${report.grand_staff ? ' on' : ''}`} aria-pressed={report.grand_staff}
          title={t(report.grand_staff ? 'corrections.toSingleStaff' : 'corrections.toGrandStaff')}
          onClick={() => void run('set-hand-split', { track_id: trackId, grand_staff: !report.grand_staff })}>
          <K.grandStaff />
        </button>
        {report.grand_staff && <form className="keyboard-split" onSubmit={(event) => {
          event.preventDefault();
          void run('set-hand-split', { track_id: trackId, split_pitch: splitPitch });
        }}>
          <label title={t('corrections.splitTip')}>
            <K.split />
            <input type="range" min={36} max={84} value={splitValid ? splitPitch : 60}
              onChange={(event) => setSplit(event.target.value)} aria-label={t('corrections.splitPoint')} />
            <output>{splitValid ? pitchName(splitPitch) : '—'}</output>
          </label>
          <button type="submit" className="btn keyboard-icon" title={t('corrections.applySplit')}
            disabled={!splitValid || splitPitch === report.split_pitch}><I.check /></button>
        </form>}
      </div>

      {report.grand_staff && <div className="keyboard-hands" aria-label={t('corrections.handAssignment')}>
        <div className="keyboard-share" role="img" aria-label={t('corrections.handShare', { right: rightShare, left: 100 - rightShare })}>
          <span style={{ flexBasis: `${rightShare}%` }} /><span style={{ flexBasis: `${100 - rightShare}%` }} />
        </div>
        <p title={t('corrections.upperStaff')}><K.rightHand /> {t('corrections.rightHandNotes', { count: report.right.notes, range: range(report.right) })}</p>
        <p title={t('corrections.lowerStaff')}><K.leftHand /> {t('corrections.leftHandNotes', { count: report.left.notes, range: range(report.left) })}</p>
        {report.crossings > 0 && <p className="keyboard-warn" title={t('corrections.crossingTip')}>
          <K.crossing /> {t('corrections.crossings', { count: report.crossings })}
        </p>}
        {selectedNote != null && selectedHand && <div className="keyboard-row" role="group" aria-label={t('corrections.noteHand')}>
          <button type="button" className={`btn keyboard-icon${selectedHand === 'R' ? ' on' : ''}`} title={t('corrections.toRightHand')}
            onClick={() => void run('set-hand-split', { track_id: trackId, overrides: [{ note_index: selectedNote, hand: 'right' }] })}>
            <K.rightHand />
          </button>
          <button type="button" className={`btn keyboard-icon${selectedHand === 'L' ? ' on' : ''}`} title={t('corrections.toLeftHand')}
            onClick={() => void run('set-hand-split', { track_id: trackId, overrides: [{ note_index: selectedNote, hand: 'left' }] })}>
            <K.leftHand />
          </button>
          <button type="button" className="btn keyboard-icon" title={t('corrections.toAutoHand')}
            onClick={() => void run('set-hand-split', { track_id: trackId, overrides: [{ note_index: selectedNote, hand: 'auto' }] })}>
            <K.autoHand />
          </button>
        </div>}
      </div>}

      <div className="keyboard-pedals">
        <ul aria-label={t('corrections.sustainPedal')}>
          {pedals.map(({ span, index }) => <li key={index}>
            <K.pedal />
            <span>{t('corrections.pedalSpan', { bar: span.bar + 1, beat: beat(span.pos_q), endBar: span.end_bar + 1, endBeat: beat(span.end_pos_q) })}</span>
            <button type="button" className="btn keyboard-icon" title={t('corrections.removePedal')}
              onClick={() => void run('set-sustain-pedal', { track_id: trackId, remove: index })}><I.trash /></button>
          </li>)}
        </ul>
        <form className="keyboard-row" onSubmit={(event) => {
          event.preventDefault();
          if (add) void run('set-sustain-pedal', { track_id: trackId, add });
        }}>
          <label title={t('corrections.pedalDownTip', { bar: firstBar + 1 })}>
            <K.pedal /><input inputMode="decimal" value={pedalStart} onChange={(event) => setPedalStart(event.target.value)}
              aria-label={t('corrections.pedalDownLabel', { bar: firstBar + 1 })} />
          </label>
          <label title={t('corrections.pedalUpTip', { bar: lastBar + 1 })}>
            <K.pedalOff /><input inputMode="decimal" value={endText} onChange={(event) => setPedalEnd(event.target.value)}
              aria-label={t('corrections.pedalUpLabel', { bar: lastBar + 1 })} />
          </label>
          <button type="submit" className="btn keyboard-icon" disabled={!add}
            title={t('corrections.addPedal', { first: firstBar + 1, last: lastBar + 1 })}><I.plus /></button>
        </form>
      </div>

      <label className="keyboard-row" title={t('corrections.transposeTip')}>
        <K.transpose />
        <select value={Object.entries(report.presets).find(([, value]) => value === report.transposition)?.[0] ?? ''}
          aria-label={t('corrections.transposingInstrument')}
          onChange={(event) => void run('set-transposition', { track_id: trackId, preset: event.target.value })}>
          {!Object.values(report.presets).includes(report.transposition) && <option value="">{t('corrections.customTranspose', { n: report.transposition })}</option>}
          {Object.keys(presetLabels).filter((name) => name in report.presets).map((name) =>
            <option key={name} value={name}>{t(presetLabels[name])}</option>)}
        </select>
      </label>

      {status && <p className={`al-state${status.error ? ' error' : ''}`} role={status.error ? 'alert' : 'status'}>{status.message}</p>}
    </fieldset>}
  </details>;
}
