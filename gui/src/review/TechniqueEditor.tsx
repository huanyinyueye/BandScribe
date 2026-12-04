import { useState } from 'react';
import type { ReactNode } from 'react';
import { I } from '../shared/icons';
import { t } from '../shared/i18n';
import type { Key } from '../shared/i18n';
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
const groups: { name: Key; options: Option[] }[] = [
  { name: 'corrections.groupBend', options: [
    { kind: 'bend', icon: <SI.bend /> }, { kind: 'bend_release', icon: <SI.bendRelease /> },
    { kind: 'pre_bend', icon: <SI.preBend /> }, { kind: 'pre_bend_release', icon: <SI.preBendRelease /> },
  ] },
  { name: 'corrections.groupSlide', options: [
    { kind: 'slide_up', icon: <SI.slideUp /> }, { kind: 'slide_down', icon: <SI.slideDown /> },
    { kind: 'slide_out_up', icon: <SI.slideOutUp /> }, { kind: 'slide_out_down', icon: <SI.slideOutDown /> },
  ] },
  { name: 'corrections.groupSlideIn', options: [{ kind: 'slide_in_below', icon: <SI.slideInBelow /> }, { kind: 'slide_in_above', icon: <SI.slideInAbove /> }] },
  { name: 'corrections.groupHammerPull', options: [{ kind: 'hammer_on', icon: <SI.hammerOn /> }, { kind: 'pull_off', icon: <SI.pullOff /> }] },
  { name: 'corrections.groupHarmonic', options: [{ kind: 'natural_harmonic', icon: <SI.naturalHarmonic /> }, { kind: 'artificial_harmonic', icon: <SI.artificialHarmonic /> }] },
  { name: 'corrections.groupVibrato', options: [{ kind: 'vibrato', icon: <SI.vibrato /> }, { kind: 'wide_vibrato', icon: <SI.wideVibrato /> }] },
  { name: 'corrections.groupPalmMute', options: [{ kind: 'palm_mute', icon: <SI.palmMute /> }] },
  { name: 'corrections.groupLetRing', options: [{ kind: 'let_ring', icon: <SI.letRing /> }] },
  { name: 'corrections.groupDeadNote', options: [{ kind: 'dead_note', icon: <SI.deadNote /> }] },
  { name: 'corrections.groupGhostNote', options: [{ kind: 'ghost_note', icon: <SI.ghostNote /> }] },
  { name: 'corrections.groupTap', options: [{ kind: 'tap', icon: <SI.tap /> }] },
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
  const marks = note.techniques.length ? note.techniques.map(techniqueName).join(t('corrections.listSep')) : t('corrections.noTechniques');
  return <button type="button" className={`technique-note${selected ? ' on' : ''}`} aria-pressed={selected} onClick={onSelect}
    title={marks} aria-label={t('corrections.noteRowLabel', { beat: beatLabel(note.pos_q), pitch: pitchName(note.pitch), marks })}>
    <span className="mono">{beatLabel(note.pos_q)}</span>
    <span>{pitchName(note.pitch)}</span>
    {note.string != null && note.fret != null && <span className="dim mono">{t('corrections.stringFretShort', { string: note.string, fret: note.fret })}</span>}
    {note.voice > 1 && <span className="dim">{t('corrections.voiceShort', { n: note.voice })}</span>}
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
      <div className="seg" role="group" aria-label={t('corrections.applyTo')}>
        <button type="button" className={mode === 'note' ? 'on' : ''} title={t('corrections.singleNote')} aria-label={t('corrections.singleNote')}
          onClick={() => { setMode('note'); flow.clear(); }}><I.note /></button>
        <button type="button" className={mode === 'range' ? 'on' : ''} title={t('corrections.allNotesInRange')} aria-label={t('corrections.allNotesInRange')}
          onClick={() => { setMode('range'); flow.clear(); }}><SI.range /></button>
      </div>
      <span className="spacer" />
      <UndoButton flow={flow} disabled={disabled} />
    </div>
    <fieldset className="technique-fields" disabled={locked}>
      {mode === 'note' ? <>
        <div className="song-score-row">
          <button type="button" className="tbtn" disabled={bar <= 0} onClick={() => setBar(bar - 1)} title={t('corrections.prevBar')} aria-label={t('corrections.prevBar')}><I.left /></button>
          <span className="mono">{t('corrections.barTrack', { bar: bar + 1, track: track.name })}</span>
          <button type="button" className="tbtn" disabled={bar + 1 >= barCount} onClick={() => setBar(bar + 1)} title={t('corrections.nextBar')} aria-label={t('corrections.nextBar')}><I.right /></button>
        </div>
        {error && <p className="msg bad" role="alert"><I.error />{error}</p>}
        {!details && !error && <p className="al-state" role="status">{t('corrections.loadingBar')}</p>}
        {details && !notes.length && <p className="al-state">{t('corrections.barEmpty')}</p>}
        {notes.length > 0 && <div className="technique-notes" role="listbox" aria-label={t('corrections.pickNote')}>
          {notes.map((item) => <NoteRow key={item.note_index} note={item} selected={item.note_index === note?.note_index}
            onSelect={() => { setNoteIndex(item.note_index); flow.clear(); }} />)}
        </div>}
      </> : <div className="review-range">
        <label className="review-field">{t('corrections.firstBar')}
          <input type="number" min={1} max={barCount} value={first || ''} onChange={(event) => setFirst(Number(event.target.value))} />
        </label>
        <label className="review-field">{t('corrections.lastBar')}
          <input type="number" min={1} max={barCount} value={last || ''} onChange={(event) => setLast(Number(event.target.value))} />
        </label>
      </div>}
      <div className="technique-palette" role="group" aria-label={t('corrections.techniques')}>
        {groups.map((group) => {
          const options = group.options.filter((option) => supported(option.kind, trackKind));
          return options.length > 0 && <div key={group.name} className="seg" role="group" aria-label={t(group.name)}>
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
        <div className="seg" role="group" aria-label={t('corrections.bendAmount')}>
          {[...new Set([...bendSteps, bend.quarter_tones ?? 4])].sort((a, b) => a - b).map((amount) =>
            <button key={amount} type="button" className={bend.quarter_tones === amount ? 'on' : ''} title={t('corrections.bendBy', { amount: bendAmount(amount) })}
              onClick={() => setMarks(marks.map((mark) => mark === bend ? { ...mark, quarter_tones: amount } : mark))}>
              {amount === 1 ? '¼' : amount === 2 ? '½' : amount / 4}
            </button>)}
        </div>
      </div>}
      {mode === 'note' && !!note?.technique_candidates?.length && <div className="song-score-row" role="group" aria-label={t('corrections.candidates')}>
        <SI.wand />
        {note.technique_candidates.map((candidate, index) => <button key={`${candidate.kind}/${index}`} type="button"
          className="tbtn" title={t('corrections.adoptTip', { name: techniqueName(candidate), pct: Math.round(candidate.confidence * 100) })}
          aria-label={t('corrections.adopt', { name: techniqueName(candidate) })}
          onClick={() => {
            const group = groupOf(candidate.kind);
            setMarks([...marks.filter((mark) => !group.options.some((option) => option.kind === mark.kind)),
              candidate.quarter_tones ? { kind: candidate.kind, quarter_tones: candidate.quarter_tones } : { kind: candidate.kind }]);
          }}>{icons.get(candidate.kind)}</button>)}
      </div>}
      {mode === 'range' && <p className="al-state">{t('corrections.rangeReplace', { first, last })}</p>}
      <div className="review-actions">
        <button type="button" className="btn primary" disabled={!ready || (mode === 'note' && sameMarks(marks, saved)) || (mode === 'range' && !marks.length)}
          onClick={() => preview(marks)}><I.eye />{flow.busy === 'preview' ? t('corrections.computing') : t('corrections.previewTechniques')}</button>
        <button type="button" className="tbtn" disabled={!ready || (mode === 'note' && !saved.length)}
          title={t(mode === 'note' ? 'corrections.clearNoteTechniques' : 'corrections.clearRangeTechniques')} aria-label={t('corrections.clearTechniques')} onClick={() => preview([])}><I.trash /></button>
      </div>
    </fieldset>
    <SongEditPreview flow={flow} disabled={disabled} />
  </div>;
}
