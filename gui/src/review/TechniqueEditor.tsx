import { useState } from 'react';
import type { ReactNode } from 'react';
import { I } from '../shared/icons';
import { SI } from './songIcons';
import type { ReviewVersion } from './reviewApi';
import { bendAmount, SongEditPreview, techniqueName, UndoButton, useSongDetails, useSongEdit } from './SongEditFlow';
import { beatLabel, pitchName } from './songScoreApi';
import type { NoteTarget, Technique, TechniqueKind } from './songScoreApi';
import './TechniqueEditor.css';

// Set or clear playing techniques on one note or on every note of a bar range. Marks are only
// written by a person: model candidates (when a note has any) are offered as hints to adopt.
// CLI: `bandscribe-cli song query` lists a bar's notes and techniques; `bandscribe-cli score edit`
// with operation set_techniques applies the same JSON.

type TrackKind = 'tab' | 'staff' | 'drums';
type Props = {
  projectId: string;
  version: ReviewVersion & { can_undo?: boolean };
  track: { id: string; name: string; kind: string };
  /** Bar whose notes are listed, zero-based. */
  bar: number;
  barCount: number;
  /** Selected bar range, zero-based and inclusive, for applying to many notes at once. */
  selection?: { first: number; last: number };
  /** A note already picked elsewhere (index in the whole track). */
  noteIndex?: number;
  disabled?: boolean;
  onBusy?: (busy: boolean) => void;
  onChanged: () => void | Promise<void>;
};

type Option = { kind: TechniqueKind; icon: ReactNode };
// Each group allows one mark per note, like the score model.
const groups: { name: string; options: Option[] }[] = [
  { name: '推弦', options: [
    { kind: 'bend', icon: <SI.bend /> }, { kind: 'bend_release', icon: <SI.bendRelease /> },
    { kind: 'pre_bend', icon: <SI.preBend /> }, { kind: 'pre_bend_release', icon: <SI.preBendRelease /> },
  ] },
  { name: '滑音', options: [
    { kind: 'slide_up', icon: <SI.slideUp /> }, { kind: 'slide_down', icon: <SI.slideDown /> },
    { kind: 'slide_out_up', icon: <SI.slideOutUp /> }, { kind: 'slide_out_down', icon: <SI.slideOutDown /> },
  ] },
  { name: '滑入', options: [{ kind: 'slide_in_below', icon: <SI.slideInBelow /> }, { kind: 'slide_in_above', icon: <SI.slideInAbove /> }] },
  { name: '搥勾', options: [{ kind: 'hammer_on', icon: <SI.hammerOn /> }, { kind: 'pull_off', icon: <SI.pullOff /> }] },
  { name: '泛音', options: [{ kind: 'natural_harmonic', icon: <SI.naturalHarmonic /> }, { kind: 'artificial_harmonic', icon: <SI.artificialHarmonic /> }] },
  { name: '揉弦', options: [{ kind: 'vibrato', icon: <SI.vibrato /> }, { kind: 'wide_vibrato', icon: <SI.wideVibrato /> }] },
  { name: '悶音', options: [{ kind: 'palm_mute', icon: <SI.palmMute /> }] },
  { name: '延續發聲', options: [{ kind: 'let_ring', icon: <SI.letRing /> }] },
  { name: '死音', options: [{ kind: 'dead_note', icon: <SI.deadNote /> }] },
  { name: '鬼音', options: [{ kind: 'ghost_note', icon: <SI.ghostNote /> }] },
  { name: '點弦', options: [{ kind: 'tap', icon: <SI.tap /> }] },
];
const bends: TechniqueKind[] = ['bend', 'bend_release', 'pre_bend', 'pre_bend_release'];
const bendSteps = [1, 2, 4, 6, 8];
const icons = new Map(groups.flatMap((group) => group.options.map((option) => [option.kind, option.icon] as const)));

// Matches score.TechniqueKind.SupportsTrack: drums take ghost notes, staves also dead notes and vibrato.
function supported(kind: TechniqueKind, trackKind: TrackKind) {
  if (trackKind === 'tab') return true;
  if (kind === 'ghost_note') return true;
  return trackKind === 'staff' && (kind === 'dead_note' || kind === 'vibrato' || kind === 'wide_vibrato');
}
const groupOf = (kind: TechniqueKind) => groups.find((group) => group.options.some((option) => option.kind === kind))!;
const sameMarks = (left: Technique[], right: Technique[]) => JSON.stringify(left) === JSON.stringify(right);

function NoteRow({ note, selected, onSelect }: { note: NoteTarget; selected: boolean; onSelect: () => void }) {
  const marks = note.techniques.length ? note.techniques.map(techniqueName).join('、') : '沒有奏法';
  return <button type="button" className={`technique-note${selected ? ' on' : ''}`} aria-pressed={selected} onClick={onSelect}
    title={marks} aria-label={`${beatLabel(note.pos_q)} ${pitchName(note.pitch)}，${marks}`}>
    <span className="mono">{beatLabel(note.pos_q)}</span>
    <span>{pitchName(note.pitch)}</span>
    {note.string != null && note.fret != null && <span className="dim mono">{note.string}弦 {note.fret}格</span>}
    {note.voice > 1 && <span className="dim">聲部 {note.voice}</span>}
    <span className="technique-note-marks">{note.techniques.map((mark) => <span key={mark.kind}>{icons.get(mark.kind)}</span>)}</span>
    {note.low_conf && <I.warn size={12} />}
  </button>;
}

export default function TechniqueEditor(props: Props) {
  const { projectId, version, track, barCount, selection, disabled, onBusy, onChanged } = props;
  const trackKind = (track.kind === 'tab' || track.kind === 'drums' ? track.kind : 'staff') as TrackKind;
  const [bar, setBar] = useState(props.bar);
  const [lastProp, setLastProp] = useState(props.bar);
  if (lastProp !== props.bar) {
    setLastProp(props.bar);
    setBar(props.bar);
  }
  const [mode, setMode] = useState<'note' | 'range'>(props.noteIndex == null && selection && selection.last > selection.first ? 'range' : 'note');
  const [noteIndex, setNoteIndex] = useState(props.noteIndex);
  const [first, setFirst] = useState((selection?.first ?? props.bar) + 1);
  const [last, setLast] = useState((selection?.last ?? props.bar) + 1);
  const [draft, setDraft] = useState<{ key: string; marks: Technique[] }>();
  const { key, details, error } = useSongDetails(projectId, version, track.id, bar);
  const notes = details?.notes ?? [];
  const note = notes.find((item) => item.note_index === noteIndex) ?? (props.noteIndex == null ? notes[0] : undefined);
  const target = mode === 'note' ? `${key}/${note?.note_index}` : `${key}/${first}-${last}`;
  const saved = mode === 'note' ? note?.techniques ?? [] : [];
  const marks = draft?.key === target ? draft.marks : saved;
  const flow = useSongEdit(projectId, version, `${track.id}/${mode}/${mode === 'note' ? note?.note_index : `${first}-${last}`}`, onChanged, onBusy);
  const setMarks = (next: Technique[]) => setDraft({ key: target, marks: next });
  const bend = marks.find((mark) => bends.includes(mark.kind));
  const validRange = Number.isInteger(first) && Number.isInteger(last) && first >= 1 && first <= last && last <= barCount;
  const ready = mode === 'note' ? !!note : validRange;
  const locked = Boolean(disabled || flow.busy);

  function toggle(kind: TechniqueKind) {
    const group = groupOf(kind);
    const rest = marks.filter((mark) => !group.options.some((option) => option.kind === mark.kind));
    if (marks.some((mark) => mark.kind === kind)) setMarks(rest);
    else setMarks([...rest, bends.includes(kind) ? { kind, quarter_tones: bend?.quarter_tones ?? 4 } : { kind }]);
  }

  function preview(techniques: Technique[]) {
    const where = mode === 'note' && note ? { note_index: note.note_index } : { first_bar: first - 1, last_bar: last - 1 };
    void flow.requestPreview({ operation: 'set_techniques', options: { track: track.id, techniques, ...where } });
  }

  return <div className="technique-editor">
    <div className="song-score-row">
      <div className="seg" role="group" aria-label="套用對象">
        <button type="button" className={mode === 'note' ? 'on' : ''} title="單一音符" aria-label="單一音符"
          onClick={() => { setMode('note'); flow.clear(); }}><I.note /></button>
        <button type="button" className={mode === 'range' ? 'on' : ''} title="小節範圍內所有音符" aria-label="小節範圍內所有音符"
          onClick={() => { setMode('range'); flow.clear(); }}><SI.range /></button>
      </div>
      <span className="spacer" />
      <UndoButton flow={flow} disabled={disabled} />
    </div>
    <fieldset className="technique-fields" disabled={locked}>
      {mode === 'note' ? <>
        <div className="song-score-row">
          <button type="button" className="tbtn" disabled={bar <= 0} onClick={() => setBar(bar - 1)} title="上一小節" aria-label="上一小節"><I.left /></button>
          <span className="mono">第 {bar + 1} 小節・{track.name}</span>
          <button type="button" className="tbtn" disabled={bar + 1 >= barCount} onClick={() => setBar(bar + 1)} title="下一小節" aria-label="下一小節"><I.right /></button>
        </div>
        {error && <p className="msg bad" role="alert"><I.error />{error}</p>}
        {!details && !error && <p className="al-state" role="status">載入小節…</p>}
        {details && !notes.length && <p className="al-state">這小節沒有音符。</p>}
        {notes.length > 0 && <div className="technique-notes" role="listbox" aria-label="選擇音符">
          {notes.map((item) => <NoteRow key={item.note_index} note={item} selected={item.note_index === note?.note_index}
            onSelect={() => { setNoteIndex(item.note_index); flow.clear(); }} />)}
        </div>}
      </> : <div className="review-range">
        <label className="review-field">起始小節
          <input type="number" min={1} max={barCount} value={first || ''} onChange={(event) => setFirst(Number(event.target.value))} />
        </label>
        <label className="review-field">結束小節
          <input type="number" min={1} max={barCount} value={last || ''} onChange={(event) => setLast(Number(event.target.value))} />
        </label>
      </div>}
      <div className="technique-palette" role="group" aria-label="奏法">
        {groups.map((group) => {
          const options = group.options.filter((option) => supported(option.kind, trackKind));
          return options.length > 0 && <div key={group.name} className="seg" role="group" aria-label={group.name}>
            {options.map((option) => {
              const on = marks.some((mark) => mark.kind === option.kind);
              return <button key={option.kind} type="button" className={on ? 'on' : ''} aria-pressed={on}
                title={techniqueName({ kind: option.kind })} aria-label={techniqueName({ kind: option.kind })}
                disabled={!ready} onClick={() => toggle(option.kind)}>{option.icon}</button>;
            })}
          </div>;
        })}
      </div>
      {bend && <div className="song-score-row">
        <SI.bend />
        <div className="seg" role="group" aria-label="推弦量">
          {[...new Set([...bendSteps, bend.quarter_tones ?? 4])].sort((a, b) => a - b).map((amount) =>
            <button key={amount} type="button" className={bend.quarter_tones === amount ? 'on' : ''} title={`推 ${bendAmount(amount)}`}
              onClick={() => setMarks(marks.map((mark) => mark === bend ? { ...mark, quarter_tones: amount } : mark))}>
              {amount === 1 ? '¼' : amount === 2 ? '½' : amount / 4}
            </button>)}
        </div>
      </div>}
      {mode === 'note' && !!note?.technique_candidates?.length && <div className="song-score-row" role="group" aria-label="模型偵測的低信心提示">
        <SI.wand />
        {note.technique_candidates.map((candidate, index) => <button key={`${candidate.kind}/${index}`} type="button"
          className="tbtn" title={`採用${techniqueName(candidate)}，模型信心 ${Math.round(candidate.confidence * 100)}%`}
          aria-label={`採用${techniqueName(candidate)}`}
          onClick={() => {
            const group = groupOf(candidate.kind);
            setMarks([...marks.filter((mark) => !group.options.some((option) => option.kind === mark.kind)),
              candidate.quarter_tones ? { kind: candidate.kind, quarter_tones: candidate.quarter_tones } : { kind: candidate.kind }]);
          }}>{icons.get(candidate.kind)}</button>)}
      </div>}
      {mode === 'range' && <p className="al-state">會取代第 {first}–{last} 小節每個音原本的奏法。</p>}
      <div className="review-actions">
        <button type="button" className="btn primary" disabled={!ready || (mode === 'note' && sameMarks(marks, saved)) || (mode === 'range' && !marks.length)}
          onClick={() => preview(marks)}><I.eye />{flow.busy === 'preview' ? '計算中…' : '預覽奏法'}</button>
        <button type="button" className="tbtn" disabled={!ready || (mode === 'note' && !saved.length)}
          title={mode === 'note' ? '清除這個音的奏法' : '清除範圍內的奏法'} aria-label="清除奏法" onClick={() => preview([])}><I.trash /></button>
      </div>
    </fieldset>
    <SongEditPreview flow={flow} disabled={disabled} />
  </div>;
}
