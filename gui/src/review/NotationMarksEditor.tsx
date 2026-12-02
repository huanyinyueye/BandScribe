import { useState, type ReactNode } from 'react';
import { json, request } from '../shared/api';
import { I } from '../shared/icons';
import { DynamicGlyph, N } from './notationIcons';
import type { ReviewVersion } from './reviewApi';
import './NotationMarksEditor.css';

// Score notation marks (batch 8). Every button calls one revision operation of
// POST /review/score/edit, the same operations `bandscribe-cli score edit` runs.

export type Finger = 'thumb' | 'index' | 'middle' | 'ring' | 'little';
export type NoteMarks = {
  dynamic?: string; hairpin?: 'crescendo' | 'decrescendo'; text?: string;
  left_finger?: Finger; right_finger?: Finger; grace?: { interval: number; on_beat?: boolean };
};
export type BarMarks = {
  directions?: string[]; fermatas?: { pos_q: string; kind?: 'short' | 'medium' | 'long' }[];
  tempo_change?: 'accelerando' | 'ritardando';
};

type Props = {
  projectId: string;
  version: ReviewVersion;
  trackId: string;
  trackKind: 'tab' | 'staff' | 'drums';
  /** True for keyboard tracks: fingers are numbered 1 (thumb) to 5. */
  keyboard?: boolean;
  bar: number;
  barMarks?: BarMarks;
  /** Zero-based inclusive bar selection for hairpins; defaults to the current bar. */
  selection?: { first: number; last: number };
  note?: { index: number; pos_q: string; flags?: string[]; marks?: NoteMarks };
  disabled: boolean;
  onBusy: (busy: boolean) => void;
  onSaved: () => void;
};

const dynamics = [
  ['ppp', '極弱'], ['pp', '很弱'], ['p', '弱'], ['mp', '中弱'], ['mf', '中強'], ['f', '強'], ['ff', '很強'], ['fff', '極強'],
] as const;
const directions = [
  ['segno', '記號（Segno）'], ['coda', '結尾段（Coda）'], ['fine', '結束（Fine）'], ['to_coda', '跳到結尾段（To Coda）'],
  ['da_capo', '從頭反覆（D.C.）'], ['da_capo_al_fine', '從頭反覆到 Fine（D.C. al Fine）'],
  ['da_capo_al_coda', '從頭反覆後跳結尾段（D.C. al Coda）'], ['dal_segno', '回到記號（D.S.）'],
  ['dal_segno_al_fine', '回到記號到 Fine（D.S. al Fine）'], ['dal_segno_al_coda', '回到記號後跳結尾段（D.S. al Coda）'],
] as const;
const fingers: Finger[] = ['thumb', 'index', 'middle', 'ring', 'little'];
const fingerNames = ['拇指', '食指', '中指', '無名指', '小指'];
const pluck = ['p', 'i', 'm', 'a', 'c'];

export default function NotationMarksEditor(props: Props) {
  const { version, trackId, note, bar } = props;
  return <Editor key={`${version.score_hash}/${version.revision}/${trackId}/${bar}/${note?.index ?? '-'}`} {...props} />;
}

function Editor({ projectId, version, trackId, trackKind, keyboard, bar, barMarks, selection, note, disabled, onBusy, onSaved }: Props) {
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const [text, setText] = useState(note?.marks?.text ?? '');
  const [interval, setGraceInterval] = useState(note?.marks?.grace?.interval ?? (trackKind === 'drums' ? 0 : -2));
  const [onBeat, setOnBeat] = useState(note?.marks?.grace?.on_beat ?? false);
  const marks = note?.marks ?? {};
  const flags = note?.flags ?? [];
  const position = note?.pos_q ?? '0/1';
  const atBeat = note ? { track_id: trackId, bar, pos_q: note.pos_q } : undefined;
  const atNote = note ? { track_id: trackId, note_index: note.index } : undefined;
  const fermata = barMarks?.fermatas?.find((mark) => mark.pos_q === position);

  async function edit(operation: string, options: object) {
    setBusy(true);
    onBusy(true);
    setError('');
    try {
      await request(`/api/projects/${encodeURIComponent(projectId)}/review/score/edit`, json({ ...version, operation, options }));
      onSaved();
    } catch (err) {
      setError(String((err as Error).message ?? err));
    } finally {
      setBusy(false);
      onBusy(false);
    }
  }

  const tool = (title: string, icon: ReactNode, onClick: () => void, on = false, enabled = true) => (
    <button type="button" className={`tbtn${on ? ' on' : ''}`} title={title} aria-label={title} aria-pressed={on}
      disabled={!enabled} onClick={onClick}>{icon}</button>
  );
  const range = { track_id: trackId, first_bar: selection?.first ?? bar, last_bar: selection?.last ?? bar };
  const fingerLabel = (index: number) => keyboard || trackKind === 'staff' ? String(index + 1) : index === 0 ? 'T' : String(index);

  return (
    <section className="notation-marks" aria-label="記譜符號">
      <fieldset disabled={disabled || busy}>
        <div className="nm-row" role="group" aria-label="力度">
          {dynamics.map(([mark, name]) => tool(`力度 ${mark}（${name}）`, <DynamicGlyph mark={mark} />,
            () => void edit('set-dynamic', { ...atBeat, dynamic: mark }), marks.dynamic === mark, !!note))}
          {tool('清除力度', <I.close />, () => void edit('set-dynamic', { ...atBeat, dynamic: '' }), false, !!marks.dynamic)}
        </div>
        <div className="nm-row" role="group" aria-label="漸強與漸弱">
          {tool('漸強（套用到選取的小節）', <N.crescendo />, () => void edit('set-hairpin', { ...range, hairpin: 'crescendo' }), marks.hairpin === 'crescendo')}
          {tool('漸弱（套用到選取的小節）', <N.decrescendo />, () => void edit('set-hairpin', { ...range, hairpin: 'decrescendo' }), marks.hairpin === 'decrescendo')}
          {tool('清除選取小節的漸強漸弱', <I.close />, () => void edit('set-hairpin', { ...range, hairpin: '' }))}
          <span className="nm-gap" />
          {tool(fermata ? '移除延長記號' : '延長記號（所有樂器同一拍）', <N.fermata />,
            () => void edit('set-fermata', { bar, pos_q: position, kind: 'medium', remove: !!fermata }), !!fermata)}
          {tool('漸慢（rit.）', <N.ritardando />, () => void edit('set-tempo-change',
            { bar, change: barMarks?.tempo_change === 'ritardando' ? '' : 'ritardando' }), barMarks?.tempo_change === 'ritardando')}
          {tool('漸快（accel.）', <N.accelerando />, () => void edit('set-tempo-change',
            { bar, change: barMarks?.tempo_change === 'accelerando' ? '' : 'accelerando' }), barMarks?.tempo_change === 'accelerando')}
        </div>
        <div className="nm-row" role="group" aria-label="奏法記號">
          {tool('斷音', <N.staccato />, () => void edit('set-articulations', { ...atBeat, staccato: !flags.includes('staccato') }), flags.includes('staccato'), !!note)}
          {tool('保持音', <N.tenuto />, () => void edit('set-articulations', { ...atBeat, tenuto: !flags.includes('tenuto') }), flags.includes('tenuto'), !!note)}
          {tool('重音', <N.accent />, () => void edit('set-articulations', { ...atBeat, accent: flags.includes('accent') ? '' : 'accent' }), flags.includes('accent'), !!note)}
          {tool('強重音', <N.marcato />, () => void edit('set-articulations', { ...atBeat, accent: flags.includes('marcato') ? '' : 'marcato' }), flags.includes('marcato'), !!note)}
        </div>
        <label className="nm-row" title="反覆跳躍記號（整首共用，記在這個小節）">
          <N.segno />
          <select aria-label="反覆跳躍記號" value={barMarks?.directions?.[0] ?? ''}
            onChange={(event) => void edit('set-directions', { bar, directions: event.target.value ? [event.target.value] : [] })}>
            <option value="">無反覆跳躍記號</option>
            {directions.map(([value, name]) => <option key={value} value={value}>{name}</option>)}
          </select>
        </label>
        {note && trackKind !== 'drums' && <div className="nm-row" role="group" aria-label="指法">
          <span title="左手（鍵盤為該手）指法"><N.hand /></span>
          <select aria-label="左手指法" value={marks.left_finger ?? ''}
            onChange={(event) => void edit('set-fingering', { ...atNote, left_finger: event.target.value })}>
            <option value="">無</option>
            {fingers.map((finger, index) => <option key={finger} value={finger}>{fingerLabel(index)}　{fingerNames[index]}</option>)}
          </select>
          {trackKind === 'tab' && <select aria-label="右手指法" title="右手指法" value={marks.right_finger ?? ''}
            onChange={(event) => void edit('set-fingering', { ...atNote, right_finger: event.target.value })}>
            <option value="">右手無</option>
            {fingers.map((finger, index) => <option key={finger} value={finger}>{pluck[index]}　{fingerNames[index]}</option>)}
          </select>}
        </div>}
        {note && <div className="nm-row" role="group" aria-label="倚音">
          <span title={trackKind === 'drums' ? '裝飾音（同一鼓為 flam）' : '倚音'}><N.grace /></span>
          {trackKind !== 'drums' && <input type="number" min={-24} max={24} value={interval} aria-label="倚音與主音相差的半音數"
            title="倚音與主音相差的半音數（負數在下方）" onChange={(event) => setGraceInterval(Number(event.target.value))} />}
          <label title="正拍倚音（佔主音的拍）"><input type="checkbox" checked={onBeat} onChange={(event) => setOnBeat(event.target.checked)} />正拍</label>
          {tool(marks.grace ? '更新倚音' : '加上倚音', <I.check />,
            () => void edit('set-grace', { ...atNote, grace: { interval, on_beat: onBeat } }), false, Number.isInteger(interval))}
          {tool('移除倚音', <I.trash />, () => void edit('set-grace', { ...atNote, grace: null }), false, !!marks.grace)}
        </div>}
        {note && <div className="nm-row" role="group" aria-label="文字註記">
          <span title="文字註記（寫在這一拍上方）"><N.text /></span>
          <input type="text" maxLength={200} value={text} aria-label="文字註記" placeholder="文字註記"
            onChange={(event) => setText(event.target.value)} />
          {tool('儲存文字註記', <I.save />, () => void edit('set-note-text', { ...atBeat, text: text.trim() }), false,
            text.trim() !== (marks.text ?? ''))}
        </div>}
      </fieldset>
      {error && <p role="alert" className="msg bad">{error}</p>}
    </section>
  );
}
