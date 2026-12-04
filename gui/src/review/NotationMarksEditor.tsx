import { useState, type ReactNode } from 'react';
import { json, request } from '../shared/api';
import { I } from '../shared/icons';
import { t } from '../shared/i18n';
import type { Key } from '../shared/i18n';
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

const dynamics: readonly (readonly [string, Key])[] = [
  ['ppp', 'corrections.dynPpp'], ['pp', 'corrections.dynPp'], ['p', 'corrections.dynP'], ['mp', 'corrections.dynMp'],
  ['mf', 'corrections.dynMf'], ['f', 'corrections.dynF'], ['ff', 'corrections.dynFf'], ['fff', 'corrections.dynFff'],
];
const directions: readonly (readonly [string, Key])[] = [
  ['segno', 'corrections.dirSegno'], ['coda', 'corrections.dirCoda'], ['fine', 'corrections.dirFine'], ['to_coda', 'corrections.dirToCoda'],
  ['da_capo', 'corrections.dirDaCapo'], ['da_capo_al_fine', 'corrections.dirDaCapoAlFine'],
  ['da_capo_al_coda', 'corrections.dirDaCapoAlCoda'], ['dal_segno', 'corrections.dirDalSegno'],
  ['dal_segno_al_fine', 'corrections.dirDalSegnoAlFine'], ['dal_segno_al_coda', 'corrections.dirDalSegnoAlCoda'],
];
const fingers: Finger[] = ['thumb', 'index', 'middle', 'ring', 'little'];
const fingerNames: Key[] = ['corrections.fingerThumb', 'corrections.fingerIndex', 'corrections.fingerMiddle',
  'corrections.fingerRing', 'corrections.fingerLittle'];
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
    <section className="notation-marks" aria-label={t('corrections.notationMarks')}>
      <fieldset disabled={disabled || busy}>
        <div className="nm-row" role="group" aria-label={t('corrections.dynamics')}>
          {dynamics.map(([mark, name]) => tool(t('corrections.dynamicTip', { mark, name: t(name) }), <DynamicGlyph mark={mark} />,
            () => void edit('set-dynamic', { ...atBeat, dynamic: mark }), marks.dynamic === mark, !!note))}
          {tool(t('corrections.clearDynamic'), <I.close />, () => void edit('set-dynamic', { ...atBeat, dynamic: '' }), false, !!marks.dynamic)}
        </div>
        <div className="nm-row" role="group" aria-label={t('corrections.hairpins')}>
          {tool(t('corrections.crescendoTip'), <N.crescendo />, () => void edit('set-hairpin', { ...range, hairpin: 'crescendo' }), marks.hairpin === 'crescendo')}
          {tool(t('corrections.decrescendoTip'), <N.decrescendo />, () => void edit('set-hairpin', { ...range, hairpin: 'decrescendo' }), marks.hairpin === 'decrescendo')}
          {tool(t('corrections.clearHairpins'), <I.close />, () => void edit('set-hairpin', { ...range, hairpin: '' }))}
          <span className="nm-gap" />
          {tool(t(fermata ? 'corrections.removeFermata' : 'corrections.addFermata'), <N.fermata />,
            () => void edit('set-fermata', { bar, pos_q: position, kind: 'medium', remove: !!fermata }), !!fermata)}
          {tool(t('corrections.ritardando'), <N.ritardando />, () => void edit('set-tempo-change',
            { bar, change: barMarks?.tempo_change === 'ritardando' ? '' : 'ritardando' }), barMarks?.tempo_change === 'ritardando')}
          {tool(t('corrections.accelerando'), <N.accelerando />, () => void edit('set-tempo-change',
            { bar, change: barMarks?.tempo_change === 'accelerando' ? '' : 'accelerando' }), barMarks?.tempo_change === 'accelerando')}
        </div>
        <div className="nm-row" role="group" aria-label={t('corrections.articulationMarks')}>
          {tool(t('corrections.staccato'), <N.staccato />, () => void edit('set-articulations', { ...atBeat, staccato: !flags.includes('staccato') }), flags.includes('staccato'), !!note)}
          {tool(t('corrections.tenuto'), <N.tenuto />, () => void edit('set-articulations', { ...atBeat, tenuto: !flags.includes('tenuto') }), flags.includes('tenuto'), !!note)}
          {tool(t('corrections.accent'), <N.accent />, () => void edit('set-articulations', { ...atBeat, accent: flags.includes('accent') ? '' : 'accent' }), flags.includes('accent'), !!note)}
          {tool(t('corrections.marcato'), <N.marcato />, () => void edit('set-articulations', { ...atBeat, accent: flags.includes('marcato') ? '' : 'marcato' }), flags.includes('marcato'), !!note)}
        </div>
        <label className="nm-row" title={t('corrections.directionsTip')}>
          <N.segno />
          <select aria-label={t('corrections.directions')} value={barMarks?.directions?.[0] ?? ''}
            onChange={(event) => void edit('set-directions', { bar, directions: event.target.value ? [event.target.value] : [] })}>
            <option value="">{t('corrections.noDirection')}</option>
            {directions.map(([value, name]) => <option key={value} value={value}>{t(name)}</option>)}
          </select>
        </label>
        {note && trackKind !== 'drums' && <div className="nm-row" role="group" aria-label={t('corrections.fingering')}>
          <span title={t('corrections.leftFingerTip')}><N.hand /></span>
          <select aria-label={t('corrections.leftFinger')} value={marks.left_finger ?? ''}
            onChange={(event) => void edit('set-fingering', { ...atNote, left_finger: event.target.value })}>
            <option value="">{t('corrections.none')}</option>
            {fingers.map((finger, index) => <option key={finger} value={finger}>{fingerLabel(index)}　{t(fingerNames[index])}</option>)}
          </select>
          {trackKind === 'tab' && <select aria-label={t('corrections.rightFinger')} title={t('corrections.rightFinger')} value={marks.right_finger ?? ''}
            onChange={(event) => void edit('set-fingering', { ...atNote, right_finger: event.target.value })}>
            <option value="">{t('corrections.rightNone')}</option>
            {fingers.map((finger, index) => <option key={finger} value={finger}>{pluck[index]}　{t(fingerNames[index])}</option>)}
          </select>}
        </div>}
        {note && <div className="nm-row" role="group" aria-label={t('corrections.grace')}>
          <span title={t(trackKind === 'drums' ? 'corrections.graceDrumTip' : 'corrections.grace')}><N.grace /></span>
          {trackKind !== 'drums' && <input type="number" min={-24} max={24} value={interval} aria-label={t('corrections.graceInterval')}
            title={t('corrections.graceIntervalTip')} onChange={(event) => setGraceInterval(Number(event.target.value))} />}
          <label title={t('corrections.onBeatTip')}><input type="checkbox" checked={onBeat} onChange={(event) => setOnBeat(event.target.checked)} />{t('corrections.onBeat')}</label>
          {tool(t(marks.grace ? 'corrections.updateGrace' : 'corrections.addGrace'), <I.check />,
            () => void edit('set-grace', { ...atNote, grace: { interval, on_beat: onBeat } }), false, Number.isInteger(interval))}
          {tool(t('corrections.removeGrace'), <I.trash />, () => void edit('set-grace', { ...atNote, grace: null }), false, !!marks.grace)}
        </div>}
        {note && <div className="nm-row" role="group" aria-label={t('corrections.textNote')}>
          <span title={t('corrections.textNoteTip')}><N.text /></span>
          <input type="text" maxLength={200} value={text} aria-label={t('corrections.textNote')} placeholder={t('corrections.textNote')}
            onChange={(event) => setText(event.target.value)} />
          {tool(t('corrections.saveText'), <I.save />, () => void edit('set-note-text', { ...atBeat, text: text.trim() }), false,
            text.trim() !== (marks.text ?? ''))}
        </div>}
      </fieldset>
      {error && <p role="alert" className="msg bad">{error}</p>}
    </section>
  );
}
