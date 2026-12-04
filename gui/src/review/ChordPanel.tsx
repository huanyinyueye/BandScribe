import { useMemo, useState } from 'react';
import { Hint } from '../shared/Hint';
import { I } from '../shared/icons';
import { t } from '../shared/i18n';
import { SI } from './songIcons';
import type { SongEditFlow } from './SongEditFlow';
import { beatLabel } from './songScoreApi';
import type { Chord, ChordCandidate, SongDetails } from './songScoreApi';
import { ChordDiagram } from './ChordDiagram';
import { capoFor, chordName, chordShapes, prefersFlats, STANDARD_GUITAR, transposeChord } from './chordTheory';
import type { SongKey } from './chordTheory';
import './ChordPanel.css';

// Chord names for one bar: what the notes of every pitched track suggest (ranked, with the
// function in the key), playable shapes for the chosen name, and a display-only transpose /
// simplify / capo view for players reading the chart.

const isIntegerIn = (value: number, low: number, high: number) => Number.isInteger(value) && value >= low && value <= high;
const keyText = (key: SongKey, flats: boolean) =>
  t('chords.keyName', { tonic: chordName(key.tonic, '', null, flats), mode: t(key.mode === 'minor' ? 'chords.modeMinor' : 'chords.modeMajor') });

function KeyRow({ songKey, flow, locked }: { songKey?: SongKey; flow: SongEditFlow; locked: boolean }) {
  const [editing, setEditing] = useState(false);
  const [tonic, setTonic] = useState(songKey?.tonic ?? 0);
  const [mode, setMode] = useState<'major' | 'minor'>(songKey?.mode ?? 'major');
  const flats = prefersFlats(songKey);
  const capo = songKey ? capoFor(songKey) : undefined;
  return <div className="chord-key">
    <div className="song-score-row">
      <span className="chord-key-name">{t('chords.keyLabel')}<b>{songKey ? keyText(songKey, flats) : t('chords.keyNone')}</b></span>
      <span className="spacer" />
      <button type="button" className={`tbtn${editing ? ' on' : ''}`} disabled={locked} title={t('chords.keyEdit')}
        aria-label={t('chords.keyEdit')} aria-expanded={editing} onClick={() => setEditing(!editing)}><I.edit /></button>
    </div>
    {capo && capo.capo > 0 && <p className="al-state"><SI.capo />{t('chords.capoSuggest', { capo: capo.capo, shapes: capo.shapeKey })}</p>}
    {editing && <div className="song-score-row">
      <select aria-label={t('chords.keyTonic')} value={tonic} onChange={(event) => setTonic(Number(event.target.value))}>
        {Array.from({ length: 12 }, (_, pc) => <option key={pc} value={pc}>{chordName(pc, '', null, flats)}</option>)}
      </select>
      <select aria-label={t('chords.keyMode')} value={mode} onChange={(event) => setMode(event.target.value as 'major' | 'minor')}>
        <option value="major">{t('chords.modeMajor')}</option>
        <option value="minor">{t('chords.modeMinor')}</option>
      </select>
      <button type="button" className="btn" disabled={locked || (songKey?.tonic === tonic && songKey?.mode === mode)}
        title={t('chords.keyHint')} onClick={() => void flow.applyNow({ operation: 'set-key', options: { tonic, mode } }).then(() => setEditing(false))}>
        <I.check />{t('chords.keyApply')}</button>
    </div>}
  </div>;
}

function CandidateList({ candidates, show, onPick, disabled }: {
  candidates: ChordCandidate[]; show: (name: string) => string; onPick: (name: string) => void; disabled: boolean;
}) {
  if (!candidates.length) return <p className="al-state">{t('chords.candidatesNone')}</p>;
  const best = Math.max(candidates[0].score, 0.01);
  return <div className="chord-candidates" role="group" aria-label={t('chords.candidates')}>
    {candidates.map((candidate) => {
      const pct = Math.round(Math.max(0, Math.min(1, candidate.score)) * 100);
      return <button key={candidate.name} type="button" className="chord-candidate" disabled={disabled}
        title={t('chords.pickCandidate', { name: candidate.name })} onClick={() => onPick(candidate.name)}>
        <span className="chord-candidate-name">{show(candidate.name)}</span>
        <span className="chord-roman">{candidate.roman}</span>
        <span className="chord-meter" aria-label={t('chords.match', { n: pct })}>
          <span style={{ inlineSize: `${Math.max(4, (Math.max(0, candidate.score) / best) * 100)}%` }} />
        </span>
        <span className="chord-pct mono">{pct}%</span>
      </button>;
    })}
  </div>;
}

export function ChordEditor({ trackId, family, firstBar, lastBar, details, flow, locked }: {
  trackId: string; family: string; firstBar: number; lastBar: number; details: SongDetails; flow: SongEditFlow; locked: boolean;
}) {
  const [position, setPosition] = useState(details.chords[0]?.pos_q ?? details.suggestions[0]?.pos_q ?? details.chord_slots[0] ?? '');
  const [draft, setDraft] = useState<{ name?: string; frets?: string }>({});
  const [shift, setShift] = useState(0);
  const [simple, setSimple] = useState(false);
  const saved = details.chords.find((chord) => chord.pos_q === position);
  const name = draft.name ?? saved?.name ?? '';
  const fretText = draft.frets ?? (saved?.frets ?? []).join(' ');
  const frets = fretText.trim() ? fretText.trim().split(/[\s,]+/).map(Number) : undefined;
  const tab = details.strings.length > 0;
  const validFrets = !frets || (frets.length === details.strings.length && frets.every((fret) => isIntegerIn(fret, -1, 24 - details.capo)));
  const location = { track_id: trackId, bar: firstBar, pos_q: position };
  const flats = prefersFlats(details.key);
  const viewing = shift !== 0 || simple;
  const show = (chord: string) => (viewing ? transposeChord(chord, shift, prefersFlats(details.key && { ...details.key, tonic: details.key.tonic + shift }), simple) : chord);
  // Diagrams use the track's own strings when it is a guitar TAB, otherwise a standard guitar.
  const guitar = tab ? family === 'guitar' : family !== 'bass' && family !== 'drums';
  const strings = tab ? details.strings : STANDARD_GUITAR;
  const capo = tab ? details.capo : 0;
  const shown = name.trim() ? show(name.trim()) : '';
  const shapes = useMemo(() => (guitar && shown ? chordShapes(shown, strings, capo) : []), [guitar, shown, strings, capo]);
  const candidates = details.slot_candidates[position] ?? saved?.candidates ?? [];
  const choose = (next: string, chord?: Chord) => {
    setPosition(next);
    setDraft(chord ? { name: chord.name, frets: chord.frets?.join(' ') ?? '' } : {});
  };
  const strip = [...details.chords, ...details.suggestions.filter((item) => !details.chords.some((chord) => chord.pos_q === item.pos_q))]
    .sort((left, right) => beatValue(left.pos_q) - beatValue(right.pos_q));
  const songCapo = details.key ? capoFor(details.key) : undefined;

  return <div className="song-score-form chord-panel">
    <KeyRow key={details.key ? `${details.key.tonic}${details.key.mode}` : 'none'} songKey={details.key} flow={flow} locked={locked} />
    <div className="song-score-row chord-view">
      <div className="seg" role="group" aria-label={t('chords.viewShift')}>
        <button type="button" onClick={() => setShift(Math.max(-11, shift - 1))} title={t('chords.viewShiftDown')} aria-label={t('chords.viewShiftDown')}><I.minus /></button>
        <span className="chord-shift mono" title={t('chords.viewShift')}>{t('chords.viewShiftValue', { n: shift > 0 ? `+${shift}` : shift })}</span>
        <button type="button" onClick={() => setShift(Math.min(11, shift + 1))} title={t('chords.viewShiftUp')} aria-label={t('chords.viewShiftUp')}><I.plus /></button>
      </div>
      <button type="button" className={`tbtn text sm${simple ? ' on' : ''}`} aria-pressed={simple} title={t('chords.simplifyTip')}
        onClick={() => setSimple(!simple)}>{t('chords.simplify')}</button>
      {songCapo && songCapo.capo > 0 && <button type="button" className={`tbtn text sm${shift === -songCapo.capo ? ' on' : ''}`}
        onClick={() => setShift(shift === -songCapo.capo ? 0 : -songCapo.capo)}><SI.capo />{t('chords.capoView')}</button>}
    </div>
    {viewing && <p className="al-state">{t('chords.viewNote')}</p>}

    {strip.length > 0 && <div className="chord-strip" role="group" aria-label={t('chords.barChords')}>
      {strip.map((chord) => {
        const stored = details.chords.some((item) => item.pos_q === chord.pos_q);
        return <button key={chord.pos_q} type="button" className={`chord-cell${chord.pos_q === position ? ' on' : ''}${stored ? '' : ' suggested'}`}
          disabled={locked} onClick={() => choose(chord.pos_q, stored ? undefined : chord)}
          title={chord.roman && details.key ? t('chords.romanIn', { roman: chord.roman, key: keyText(details.key, flats) }) : beatLabel(chord.pos_q)}>
          <span className="chord-cell-beat">{!stored && <SI.wand />}{beatLabel(chord.pos_q)}</span>
          <span className="chord-cell-name">{show(chord.name)}</span>
          <span className="chord-roman">{chord.roman ?? ''}</span>
        </button>;
      })}
    </div>}

    <label className="review-field">{t('editors.songChordSlot', { bar: firstBar + 1 })}
      <select value={position} onChange={(event) => choose(event.target.value)}>
        {details.chord_slots.map((slot) => {
          const chord = details.chords.find((item) => item.pos_q === slot);
          return <option key={slot} value={slot}>{chord ? t('editors.labelValue', { label: beatLabel(slot), value: chord.name }) : beatLabel(slot)}</option>;
        })}
      </select>
    </label>
    <div className="chord-section-title">{t('chords.candidates')}</div>
    <CandidateList candidates={candidates} show={show} disabled={locked || viewing}
      onPick={(picked) => setDraft({ name: picked, frets: '' })} />

    <label className="review-field">{t('editors.songChordName')}
      <input type="text" value={name} placeholder={t('editors.songChordPlaceholder')} onChange={(event) => setDraft({ ...draft, name: event.target.value })} />
    </label>
    {guitar && shown && <>
      <div className="chord-section-title">{t('chords.shapes', { name: shown })}</div>
      {shapes.length ? <div className="chord-shapes">
        {shapes.map((shape) => <button key={shape.frets.join(' ')} type="button" className="chord-shape"
          disabled={locked || viewing || !tab} title={tab ? t('chords.shapeUse') : shape.frets.slice().reverse().map((fret) => (fret < 0 ? 'x' : fret)).join(' ')}
          onClick={() => setDraft({ ...draft, name, frets: shape.frets.join(' ') })}>
          <ChordDiagram frets={shape.frets} label={`${shown} ${shape.frets.slice().reverse().map((fret) => (fret < 0 ? 'x' : fret)).join(' ')}`} />
          <span className="mono">{shape.base > 0 ? t('chords.shapeFret', { n: shape.base }) : '0'}</span>
        </button>)}
      </div> : <p className="al-state">{t('chords.shapesNone')}</p>}
    </>}
    {tab && <label className="review-field" title={t('editors.songChordFretsTip')}>{t('editors.songChordFrets')}
      <input type="text" className="mono" value={fretText} placeholder={details.strings.map(() => 'x').join(' ')} aria-invalid={!validFrets}
        onChange={(event) => setDraft({ ...draft, frets: event.target.value })} />
    </label>}
    <Hint text={t('chords.sourcesHint')} />
    <div className="review-actions">
      <button type="button" className="btn primary" disabled={locked || !position || !name.trim() || !validFrets}
        onClick={() => void flow.requestPreview({ operation: 'set-chord', options: { ...location, name: name.trim(), frets } })}>
        <I.eye />{t('editors.songPreviewChord')}
      </button>
      <button type="button" className="tbtn" disabled={locked || !saved} title={t('editors.songRemoveChord')} aria-label={t('editors.songRemoveChord')}
        onClick={() => void flow.requestPreview({ operation: 'set-chord', options: { ...location, delete: true } })}><I.trash /></button>
      <button type="button" className="btn" disabled={locked}
        title={t('editors.songInferTip')}
        onClick={() => void flow.requestPreview({ operation: 'apply-chords', options: { track_id: trackId, first_bar: firstBar, last_bar: lastBar } })}>
        <SI.wand />{lastBar > firstBar ? t('editors.songInferBars', { first: firstBar + 1, last: lastBar + 1 }) : t('editors.songInferBar', { bar: firstBar + 1 })}
      </button>
    </div>
  </div>;
}

function beatValue(position: string) {
  const [top, bottom = '1'] = position.split('/');
  return Number(top) / Number(bottom);
}
