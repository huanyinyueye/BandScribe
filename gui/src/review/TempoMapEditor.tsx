import { useEffect, useRef, useState } from 'react';
import { ApiError } from '../shared/api';
import type { BarInfo } from '../shared/api';
import type { ReviewVersion } from './reviewApi';
import { tempoMapApi } from './tempoMapApi';
import type { BarRange, SectionSuggestion, TempoMapEdit, TempoMapOperation, TempoMapResult } from './tempoMapApi';
import './TempoMapEditor.css';
import { Hint } from '../shared/Hint';

type Props = {
  projectId: string;
  version: ReviewVersion & { can_undo?: boolean };
  bars: BarInfo[];
  trackId?: string;
  selection?: BarRange;
  disabled?: boolean;
  onBusy?: (busy: boolean) => void;
  onChanged: () => void | Promise<void>;
};

type Draft = Partial<{
  bpm: string;
  numerator: string;
  denominator: string;
  splitBeat: string;
  insertCount: string;
  section: string;
  repeatStart: boolean;
  repeatCount: string;
  endings: number;
  subdivisions: string;
}>;

const operationLabels: Record<TempoMapOperation, string> = {
  'set-tempo': '設定固定速度',
  'set-meter': '設定拍號',
  'merge-bars': '合併小節',
  'split-bar': '拆分小節',
  'insert-bars': '插入小節',
  'delete-bars': '刪除小節',
  'set-section': '標記段落',
  'set-repeat': '設定反覆與房次',
  'paste-bars': '貼上小節',
  'clear-bars': '清空小節',
  'set-tuplet': '設定連音',
};

const meterDenominators = [1, 2, 4, 8, 16, 32];
const asNumber = (value: string) => value.trim() === '' ? NaN : Number(value);
const inRange = (value: number, min: number, max: number) => Number.isInteger(value) && value >= min && value <= max;
const describeRange = ({ first, last }: BarRange) => first === last ? `${first + 1}` : `${first + 1}–${last + 1}`;

export default function TempoMapEditor({ projectId, version, bars, trackId, selection, disabled, onBusy, onChanged }: Props) {
  const [operation, setOperation] = useState<TempoMapOperation>('set-tempo');
  const [manual, setManual] = useState<{ first: string; last: string }>();
  const [draft, setDraft] = useState<Draft>({});
  const [clipboard, setClipboard] = useState<{ key: string; range: BarRange }>();
  const [preview, setPreview] = useState<{ key: string; result: TempoMapResult }>();
  const [suggestions, setSuggestions] = useState<{ key: string; entries: SectionSuggestion[] }>();
  const [busy, setBusy] = useState<'preview' | 'apply' | 'undo' | 'sections'>();
  const [error, setError] = useState('');
  const [message, setMessage] = useState('');
  const taps = useRef<number[]>([]);
  const sectionRequest = useRef<AbortController>();

  const versionKey = `${projectId}/${version.score_hash}/${version.revision}`;
  const selectionFirst = selection?.first;
  const selectionLast = selection?.last;
  useEffect(() => {
    setManual(undefined);
    setDraft({});
    taps.current = [];
  }, [projectId, selectionFirst, selectionLast]);
  useEffect(() => {
    setDraft({});
    taps.current = [];
    return () => sectionRequest.current?.abort();
  }, [versionKey]);

  const barCount = bars.length;
  const insertion = operation === 'insert-bars';
  const pasting = operation === 'paste-bars';
  const source = clipboard?.key === versionKey ? clipboard.range : undefined;
  const firstText = manual?.first ?? String((selectionFirst ?? 0) + 1);
  const first = asNumber(firstText) - 1;
  const lastText = manual?.last ?? String((selectionLast ?? selectionFirst ?? 0) + 1);
  const last = insertion || pasting ? first : asNumber(lastText) - 1;
  const range = { first, last };
  const validRange = inRange(first, 0, insertion ? barCount : barCount - 1)
    && inRange(last, first, insertion ? barCount : barCount - 1);
  const bar = bars[first];
  const defaultMeter = bar ?? bars[first - 1];
  const bpm = draft.bpm ?? (bar?.bpm ? String(Math.round(bar.bpm * 100) / 100) : '');
  const numerator = draft.numerator ?? String(defaultMeter?.numerator ?? 4);
  const denominator = draft.denominator ?? String(defaultMeter?.denominator ?? 4);
  const splitBeat = draft.splitBeat ?? '1';
  const insertCount = draft.insertCount ?? '1';
  const section = draft.section ?? bar?.section ?? '';
  const repeatStart = draft.repeatStart ?? bar?.repeat_start ?? false;
  const repeatCount = draft.repeatCount ?? String(bars[last]?.repeat_count ?? 0);
  const endings = draft.endings ?? bar?.alternate_endings ?? 0;
  const subdivisions = draft.subdivisions ?? '3';
  const meter = { numerator: asNumber(numerator), denominator: asNumber(denominator) };
  const validMeter = inRange(meter.numerator, 1, 32) && meterDenominators.includes(meter.denominator);
  const locked = disabled || busy != null;

  function currentEdit(): TempoMapEdit | undefined {
    if (!validRange) return;

    switch (operation) {
      case 'set-tempo': {
        const value = asNumber(bpm);
        if (Number.isFinite(value) && value >= 20 && value <= 400) return { operation, options: { ...range, bpm: value } };
        return;
      }
      case 'set-meter':
        if (validMeter) return { operation, options: { ...range, ...meter } };
        return;
      case 'split-bar': {
        const beat = asNumber(splitBeat);
        if (first === last && inRange(beat, 1, (bar?.numerator ?? 0) - 1)) {
          return { operation, options: { ...range, at_beat: beat } };
        }
        return;
      }
      case 'insert-bars': {
        const count = asNumber(insertCount);
        if (validMeter && inRange(count, 1, 128)) {
          return { operation, options: { ...range, ...meter, count } };
        }
        return;
      }
      case 'merge-bars':
        if (first < last) return { operation, options: range };
        return;
      case 'delete-bars':
        if (last - first + 1 < barCount) return { operation, options: range };
        return;
      case 'set-section':
        return { operation, options: { ...range, name: section.trim() } };
      case 'set-repeat': {
        const count = asNumber(repeatCount);
        if (count === 0 || inRange(count, 2, 127)) {
          return { operation, options: { ...range, repeat_start: repeatStart, repeat_count: count, alternate_endings: endings } };
        }
        return;
      }
      case 'paste-bars':
        if (source && first + source.last - source.first < barCount) {
          return { operation, options: {
            first, last: first + source.last - source.first, source_first: source.first, source_last: source.last,
          } };
        }
        return;
      case 'clear-bars':
        return { operation, options: range };
      case 'set-tuplet':
        if (trackId) return { operation, options: { ...range, track_id: trackId, subdivisions: Number(subdivisions) } };
    }
  }

  const edit = currentEdit();
  const editKey = edit ? `${versionKey}/${JSON.stringify(edit)}` : '';
  const result = preview?.key === editKey ? preview.result : undefined;
  const affectedBars = result?.changes.bars ?? [];
  const affectedTracks = result?.changes.tracks ?? [];
  const hasChanges = affectedBars.length > 0 || affectedTracks.length > 0;
  const nextBarCount = result?.changes.bar_count ?? barCount;
  const notesChanged = result?.changes.note_count_change ?? 0;

  function resetFeedback() {
    setPreview(undefined);
    setError('');
    setMessage('');
  }

  function changeDraft(patch: Draft) {
    setDraft((current) => ({ ...current, ...patch }));
    resetFeedback();
  }

  function changeRange(next: { first: string; last: string }) {
    if (next.first !== firstText) {
      setDraft({});
      taps.current = [];
    }
    setManual(next);
    resetFeedback();
  }

  function tapTempo() {
    const now = performance.now();
    const previous = taps.current.at(-1);
    taps.current = previous != null && now - previous >= 180 && now - previous <= 2500
      ? [...taps.current.slice(-4), now] : [now];
    const { length } = taps.current;
    if (length > 1) {
      const tempo = 60_000 * (length - 1) / (now - taps.current[0]);
      changeDraft({ bpm: String(Math.round(tempo * 10) / 10) });
    } else {
      setMessage('再按一下以計算速度。');
    }
  }

  function copyBars() {
    setClipboard({ key: versionKey, range });
    setOperation('paste-bars');
    resetFeedback();
  }

  async function loadSuggestions() {
    const controller = new AbortController();
    sectionRequest.current = controller;
    setBusy('sections');
    setError('');
    try {
      const result = await tempoMapApi.sections(projectId, controller.signal);
      if (!controller.signal.aborted) setSuggestions({ key: versionKey, entries: result.suggestions ?? [] });
    } catch (failure) {
      if (!controller.signal.aborted) setError(failure instanceof Error ? failure.message : '無法取得段落建議。');
    } finally {
      setBusy(undefined);
    }
  }

  async function run(kind: 'preview' | 'apply' | 'undo') {
    if (kind !== 'undo' && !edit) return;
    setBusy(kind);
    setError('');
    setMessage('');
    onBusy?.(true);
    try {
      if (kind === 'preview' && edit) {
        setPreview({ key: editKey, result: await tempoMapApi.edit(projectId, version, edit, true) });
        return;
      }
      if (kind === 'undo') {
        await tempoMapApi.undo(projectId, version);
      } else if (edit) {
        await tempoMapApi.edit(projectId, version, edit, false);
      }
      setPreview(undefined);
      setMessage(kind === 'undo' ? '已撤銷上次修訂。' : '已套用到修訂譜。');
      await onChanged();
    } catch (failure) {
      if (failure instanceof ApiError && failure.status === 409) {
        setPreview(undefined);
        try {
          await onChanged();
        } catch (refreshFailure) {
          setError(refreshFailure instanceof Error ? refreshFailure.message : '無法重新載入修訂譜。');
          return;
        }
      }
      setError(failure instanceof Error ? failure.message : '無法更新小節。');
    } finally {
      setBusy(undefined);
      onBusy?.(false);
    }
  }

  const sectionOptions = suggestions?.key === versionKey ? suggestions.entries : undefined;
  const operationHint = operation === 'split-bar' && first !== last ? '選取一個小節後再拆分。'
    : operation === 'merge-bars' && first === last ? '至少選取兩個相鄰小節。'
    : operation === 'delete-bars' && validRange && !edit ? '譜面須保留至少一個小節。'
    : operation === 'paste-bars' && !source ? '先複製要貼上的小節。'
    : operation === 'paste-bars' && validRange && !edit ? '從目的小節起算，剩餘的小節數不足。'
    : operation === 'set-tuplet' && !trackId ? '先在譜面選擇軌道。' : '';

  return (
    <details className="tempo-map-editor">
      <summary>小節與速度</summary>
      <section className="al tempo-map-fields" aria-label="小節與速度">
        <label className="review-field">小節編輯方式
          <select value={operation} disabled={locked} onChange={(event) => {
            setOperation(event.target.value as TempoMapOperation);
            resetFeedback();
          }}>
            {(Object.keys(operationLabels) as TempoMapOperation[]).map((name) => (
              <option key={name} value={name}>{operationLabels[name]}</option>
            ))}
          </select>
        </label>
        <div className="review-range">
          <label className="review-field">
            {insertion ? '插入於第幾小節前' : pasting ? '目的小節' : '起始小節'}
            <input type="number" min={1} max={barCount + Number(insertion)} value={firstText} disabled={locked}
              onChange={(event) => changeRange({ first: event.target.value, last: insertion || pasting
                || firstText === lastText ? event.target.value : lastText })} />
          </label>
          {!insertion && !pasting && <label className="review-field">結束小節
            <input type="number" min={1} max={barCount} value={lastText} disabled={locked}
              onChange={(event) => changeRange({ first: firstText, last: event.target.value })} />
          </label>}
        </div>
        {insertion && <Hint text={`輸入 ${barCount + 1} 可追加到曲末。`} />}
        {!insertion && !pasting && <div className="review-actions">
          <button type="button" className="btn" disabled={locked || !validRange} onClick={copyBars}>複製選取小節</button>
        </div>}
        {operation === 'set-tempo' && <div className="review-range">
          <label className="review-field">速度（BPM）
            <input type="number" min={20} max={400} step="any" value={bpm} disabled={locked}
              onChange={(event) => changeDraft({ bpm: event.target.value })} />
          </label>
          <button type="button" className="btn" disabled={locked} onClick={tapTempo}>點按速度</button>
        </div>}
        {(insertion || operation === 'set-meter') && <div className="review-range">
          <label className="review-field">拍數
            <input type="number" min={1} max={32} value={numerator} disabled={locked}
              onChange={(event) => changeDraft({ numerator: event.target.value })} />
          </label>
          <label className="review-field">一拍的音符
            <select value={denominator} disabled={locked} onChange={(event) => changeDraft({ denominator: event.target.value })}>
              {meterDenominators.map((value) => <option key={value} value={value}>{value}</option>)}
            </select>
          </label>
        </div>}
        {insertion && <label className="review-field">插入小節數
          <input type="number" min={1} max={128} value={insertCount} disabled={locked}
            onChange={(event) => changeDraft({ insertCount: event.target.value })} />
        </label>}
        {operation === 'split-bar' && <label className="review-field">在第幾拍後拆分
          <input type="number" min={1} max={Math.max(1, (bar?.numerator ?? 1) - 1)} value={splitBeat} disabled={locked}
            onChange={(event) => changeDraft({ splitBeat: event.target.value })} />
        </label>}
        {operation === 'set-section' && <>
          <label className="review-field">段落名稱
            <input type="text" value={section} disabled={locked} placeholder="前奏、主歌、副歌"
              onChange={(event) => changeDraft({ section: event.target.value })} />
          </label>
          <div className="review-actions">
            <button type="button" className="btn" disabled={locked} onClick={() => void loadSuggestions()}>
              {busy === 'sections' ? '尋找段落中…' : '取得段落建議'}
            </button>
          </div>
          {sectionOptions?.length === 0 && <p className="al-state" role="status">目前沒有段落建議。</p>}
          {!!sectionOptions?.length && <ul className="tempo-map-suggestions">
            {sectionOptions.map((entry) => <li key={`${entry.bar}/${entry.name}`}>
              <button type="button" className="btn" disabled={locked || !inRange(entry.bar, 0, barCount - 1)}
                onClick={() => {
                  changeRange({ first: String(entry.bar + 1), last: String(entry.bar + 1) });
                  changeDraft({ section: entry.name });
                }}>第 {entry.bar + 1} 小節・{entry.name}（{Math.round(entry.confidence * 100)}%）</button>
            </li>)}
          </ul>}
        </>}
        {operation === 'set-repeat' && <>
          <label className="tempo-map-checkbox">
            <input type="checkbox" checked={repeatStart} disabled={locked}
              onChange={(event) => changeDraft({ repeatStart: event.target.checked })} />
            選區開頭加上反覆起點
          </label>
          <label className="review-field">選區結尾的反覆次數（0 為清除）
            <input type="number" min={0} value={repeatCount} disabled={locked}
              onChange={(event) => changeDraft({ repeatCount: event.target.value })} />
          </label>
          <div className="review-actions">
            {[1, 2].map((ending) => {
              const mask = 1 << (ending - 1);
              return <label className="tempo-map-checkbox" key={ending}>
                <input type="checkbox" checked={(endings & mask) !== 0} disabled={locked}
                  onChange={(event) => changeDraft({ endings: event.target.checked ? endings | mask : endings & ~mask })} />
                第 {ending} 房
              </label>;
            })}
          </div>
        </>}
        {pasting && source && <p className="al-state">
          來源是第 {describeRange(source)} 小節。貼上會覆寫目的小節。
        </p>}
        {operation === 'set-tuplet' && <label className="review-field">目前軌道的連音
          <select value={subdivisions} disabled={locked} onChange={(event) => changeDraft({ subdivisions: event.target.value })}>
            <option value="3">三連音</option>
            <option value="6">六連音</option>
            <option value="0">恢復直拍</option>
          </select>
        </label>}
        {operationHint && <p className="al-state">{operationHint}</p>}
        <div className="review-actions">
          <button type="button" className="btn primary" disabled={locked || !edit} onClick={() => void run('preview')}>
            {busy === 'preview' ? '計算中…' : '預覽小節變更'}
          </button>
          {(version.can_undo ?? version.revision > 0) && <button type="button" className="btn" disabled={locked} onClick={() => void run('undo')}>
            撤銷上次修訂
          </button>}
        </div>
        {result && <div className="al" aria-label="小節變更預覽">
          <p className="al-state" role="status">{!hasChanges
            ? '這次操作沒有變更。'
            : `${operationLabels[operation]}會變更 ${affectedBars.length} 個小節${affectedTracks.length
              ? `，涉及 ${affectedTracks.length} 條軌道` : ''}。`}</p>
          {!!affectedBars.length && <p className="al-state tempo-map-affected">
            小節 {affectedBars.slice(0, 24).map((index) => index + 1).join('、')}{affectedBars.length > 24 && '…'}
          </p>}
          {nextBarCount !== barCount && <p className="al-state">全曲由 {barCount} 小節改為 {nextBarCount} 小節。</p>}
          {notesChanged !== 0 && <p className="al-state">
            {notesChanged > 0 ? '增加' : '減少'} {Math.abs(notesChanged)} 個音符。
          </p>}
          <div className="review-actions">
            <button type="button" className="btn primary" disabled={locked || !hasChanges}
              onClick={() => void run('apply')}>套用小節變更</button>
          </div>
        </div>}
        {error && <p className="msg bad" role="alert">{error}</p>}
        {message && <p className="al-state" role="status">{message}</p>}
      </section>
    </details>
  );
}
