import { useEffect, useState } from 'react';
import { ApiError, json, request } from '../shared/api';
import { I } from '../shared/icons';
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

const failures: Record<keyof EditOptions, string> = {
  'set-hand-split': '無法套用：分手點須在鋼琴音域內，音符須存在。',
  'set-sustain-pedal': '無法套用：踏板須在選取的小節內，放開要晚於踩下，且不能和其他踏板重疊。',
  'set-transposition': '無法套用這個移調設定。',
};

const presetLabels: Record<string, string> = {
  c: '實音記譜',
  bb: 'B♭ 調（小號、單簧管、高音薩克斯風）',
  a: 'A 調（A 調單簧管）',
  f: 'F 調（法國號、英國管）',
  eb: 'E♭ 調（中音薩克斯風）',
  g: 'G 調（中音長笛）',
  bb_tenor: 'B♭ 調低八度（次中音薩克斯風）',
  eb_baritone: 'E♭ 調低八度（上低音薩克斯風）',
  octave_down: '記譜比實音高八度',
  octave_up: '記譜比實音低八度（短笛）',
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
        if (!controller.signal.aborted) setQuery({ key, error: error instanceof Error ? error.message : '無法載入鍵盤設定。' });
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
      setStatus({ message: '已套用到修訂譜。' });
    } catch (error) {
      const stale = error instanceof ApiError && error.status === 409;
      setStatus({ message: stale ? '樂譜已在別處更新，已重新載入，請再試一次。' : failures[operation], error: true });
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
  const range = (hand: HandRange) => hand.notes ? `${pitchName(hand.low)}–${pitchName(hand.high)}` : '沒有音符';

  return <details className="keyboard-editor">
    <summary>{track?.family === 'piano' ? '鍵盤：大譜表、踏板與移調' : '記譜：大譜表、踏板與移調'}</summary>
    {!report && (queryError ? <p className="al-state error" role="alert">{queryError}</p>
      : <p className="al-state" role="status">載入鍵盤設定…</p>)}
    {report && <fieldset className="keyboard-fields" disabled={locked}>
      <div className="keyboard-row">
        <button type="button" className={`btn keyboard-icon${report.grand_staff ? ' on' : ''}`} aria-pressed={report.grand_staff}
          title={report.grand_staff ? '改為單行譜' : '改為大譜表（右手高音譜、左手低音譜）'}
          onClick={() => void run('set-hand-split', { track_id: trackId, grand_staff: !report.grand_staff })}>
          <K.grandStaff />
        </button>
        {report.grand_staff && <form className="keyboard-split" onSubmit={(event) => {
          event.preventDefault();
          void run('set-hand-split', { track_id: trackId, split_pitch: splitPitch });
        }}>
          <label title="分手點：這個音以上預設由右手彈，靠近分手點的音依前後的手位決定">
            <K.split />
            <input type="range" min={36} max={84} value={splitValid ? splitPitch : 60}
              onChange={(event) => setSplit(event.target.value)} aria-label="分手點" />
            <output>{splitValid ? pitchName(splitPitch) : '—'}</output>
          </label>
          <button type="submit" className="btn keyboard-icon" title="套用分手點"
            disabled={!splitValid || splitPitch === report.split_pitch}><I.check /></button>
        </form>}
      </div>

      {report.grand_staff && <div className="keyboard-hands" aria-label="左右手分配">
        <div className="keyboard-share" role="img" aria-label={`右手 ${rightShare}%，左手 ${100 - rightShare}%`}>
          <span style={{ flexBasis: `${rightShare}%` }} /><span style={{ flexBasis: `${100 - rightShare}%` }} />
        </div>
        <p title="上行（高音譜）"><K.rightHand /> 右手 {report.right.notes} 音 · {range(report.right)}</p>
        <p title="下行（低音譜）"><K.leftHand /> 左手 {report.left.notes} 音 · {range(report.left)}</p>
        {report.crossings > 0 && <p className="keyboard-warn" title="同一拍上左手的音比右手高">
          <K.crossing /> {report.crossings} 處左右手交錯
        </p>}
        {selectedNote != null && selectedHand && <div className="keyboard-row" role="group" aria-label="選取音符的手">
          <button type="button" className={`btn keyboard-icon${selectedHand === 'R' ? ' on' : ''}`} title="這個音改由右手彈（上行）"
            onClick={() => void run('set-hand-split', { track_id: trackId, overrides: [{ note_index: selectedNote, hand: 'right' }] })}>
            <K.rightHand />
          </button>
          <button type="button" className={`btn keyboard-icon${selectedHand === 'L' ? ' on' : ''}`} title="這個音改由左手彈（下行）"
            onClick={() => void run('set-hand-split', { track_id: trackId, overrides: [{ note_index: selectedNote, hand: 'left' }] })}>
            <K.leftHand />
          </button>
          <button type="button" className="btn keyboard-icon" title="這個音交回自動分配"
            onClick={() => void run('set-hand-split', { track_id: trackId, overrides: [{ note_index: selectedNote, hand: 'auto' }] })}>
            <K.autoHand />
          </button>
        </div>}
      </div>}

      <div className="keyboard-pedals">
        <ul aria-label="延音踏板">
          {pedals.map(({ span, index }) => <li key={index}>
            <K.pedal />
            <span>第 {span.bar + 1} 小節第 {beat(span.pos_q)} 拍踩下，第 {span.end_bar + 1} 小節第 {beat(span.end_pos_q)} 拍放開</span>
            <button type="button" className="btn keyboard-icon" title="移除這個踏板"
              onClick={() => void run('set-sustain-pedal', { track_id: trackId, remove: index })}><I.trash /></button>
          </li>)}
        </ul>
        <form className="keyboard-row" onSubmit={(event) => {
          event.preventDefault();
          if (add) void run('set-sustain-pedal', { track_id: trackId, add });
        }}>
          <label title={`踩下：第 ${firstBar + 1} 小節的第幾拍（四分音符為一拍，可填 1.5）`}>
            <K.pedal /><input inputMode="decimal" value={pedalStart} onChange={(event) => setPedalStart(event.target.value)}
              aria-label={`第 ${firstBar + 1} 小節踩下的拍`} />
          </label>
          <label title={`放開：第 ${lastBar + 1} 小節的第幾拍；填小節長度加一代表小節結尾`}>
            <K.pedalOff /><input inputMode="decimal" value={endText} onChange={(event) => setPedalEnd(event.target.value)}
              aria-label={`第 ${lastBar + 1} 小節放開的拍`} />
          </label>
          <button type="submit" className="btn keyboard-icon" disabled={!add}
            title={`在第 ${firstBar + 1}–${lastBar + 1} 小節加上延音踏板`}><I.plus /></button>
        </form>
      </div>

      <label className="keyboard-row" title="移調樂器：譜面寫記譜音高，播放與 MIDI 仍是實音">
        <K.transpose />
        <select value={Object.entries(report.presets).find(([, value]) => value === report.transposition)?.[0] ?? ''}
          aria-label="移調樂器"
          onChange={(event) => void run('set-transposition', { track_id: trackId, preset: event.target.value })}>
          {!Object.values(report.presets).includes(report.transposition) && <option value="">自訂（{report.transposition} 半音）</option>}
          {Object.keys(presetLabels).filter((name) => name in report.presets).map((name) =>
            <option key={name} value={name}>{presetLabels[name]}</option>)}
        </select>
      </label>

      {status && <p className={`al-state${status.error ? ' error' : ''}`} role={status.error ? 'alert' : 'status'}>{status.message}</p>}
    </fieldset>}
  </details>;
}
