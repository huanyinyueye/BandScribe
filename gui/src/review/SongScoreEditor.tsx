import { useState } from 'react';
import type { ReactNode } from 'react';
import type { Tuning } from '../shared/api';
import { I } from '../shared/icons';
import { SI } from './songIcons';
import type { Review, ReviewVersion } from './reviewApi';
import { SongEditPreview, UndoButton, useSongDetails, useSongEdit } from './SongEditFlow';
import type { SongEditFlow } from './SongEditFlow';
import { beatLabel, pitchName } from './songScoreApi';
import type { Chord, Lyric, SongDetails, Syllabic } from './songScoreApi';
import './SongScoreEditor.css';
import { ChordEditor } from './ChordPanel';
import { Hint } from '../shared/Hint';
import { t } from '../shared/i18n';
import type { Key } from '../shared/i18n';

// Whole-song transpose, TAB tuning and capo, chord names and diagrams, and lyrics.
// Every change is previewed (dry run), then applied as one revision that undo reverts.
// CLI: `bandscribe-cli song query|preview` and `bandscribe-cli score edit|undo`.

type Track = Review['tracks'][number];
type Props = {
  projectId: string;
  version: ReviewVersion & { can_undo?: boolean };
  tracks: Track[];
  /** The track selected in the review; each tool falls back to the first track it can edit. */
  trackId?: string | null;
  tunings: Tuning[];
  /** Selected bars, zero-based and inclusive. */
  firstBar: number;
  lastBar: number;
  barCount: number;
  disabled?: boolean;
  onBusy?: (busy: boolean) => void;
  onChanged: () => void | Promise<void>;
};

type Mode = 'transpose' | 'tuning' | 'chords' | 'lyrics';
const modes: { mode: Mode; title: Key; icon: ReactNode; fits: (track: Track) => boolean }[] = [
  { mode: 'transpose', title: 'editors.songModeTranspose', icon: <SI.transpose />, fits: () => true },
  { mode: 'tuning', title: 'editors.songModeTuning', icon: <SI.tuning />, fits: (track) => track.kind === 'tab' },
  { mode: 'chords', title: 'editors.songModeChords', icon: <SI.chord />, fits: (track) => track.kind !== 'drums' },
  { mode: 'lyrics', title: 'editors.songModeLyrics', icon: <SI.lyrics />, fits: (track) => track.family === 'vocals' },
];

const isIntegerIn = (value: number, low: number, high: number) => Number.isInteger(value) && value >= low && value <= high;
const steps: Record<string, number> = { C: 0, D: 2, E: 4, F: 5, G: 7, A: 9, B: 11 };

// "E4 B3 G3" or MIDI numbers, first string first.
function parsePitches(text: string): number[] | undefined {
  const parts = text.trim().split(/[\s,]+/).filter(Boolean);
  const pitches = parts.map((part) => {
    if (/^\d+$/.test(part)) return Number(part);
    const match = /^([A-Ga-g])([#♯b♭]?)(-?\d)$/.exec(part);
    if (!match) return NaN;
    const accidental = match[2] === '#' || match[2] === '♯' ? 1 : match[2] ? -1 : 0;
    return (Number(match[3]) + 1) * 12 + steps[match[1].toUpperCase()] + accidental;
  });
  return pitches.length && pitches.every((pitch) => isIntegerIn(pitch, 0, 127)) ? pitches : undefined;
}

function TrackPicker({ tracks, value, onChange, label }: { tracks: Track[]; value: string; onChange: (id: string) => void; label: string }) {
  if (tracks.length < 2) return null;
  return <label className="review-field">{label}
    <select value={value} onChange={(event) => onChange(event.target.value)}>
      {tracks.map((track) => <option key={track.id} value={track.id}>{track.name}</option>)}
    </select>
  </label>;
}

function BarState({ details, error }: { details?: SongDetails; error?: string }) {
  if (error) return <p className="msg bad" role="alert"><I.error />{error}</p>;
  if (!details) return <p className="al-state" role="status">{t('editors.songLoadingBar')}</p>;
  return null;
}

function Transpose({ flow, locked }: { flow: SongEditFlow; locked: boolean }) {
  const [shift, setShift] = useState(0);
  const valid = isIntegerIn(shift, -24, 24) && shift !== 0;
  return <div className="song-score-form">
    <div className="song-score-row">
      <div className="seg" role="group" aria-label={t('editors.songShiftAria')}>
        <button type="button" disabled={locked || shift <= -24} onClick={() => setShift(shift - 1)} title={t('editors.songDown')}><I.minus /></button>
        <input className="song-score-shift mono" type="number" min={-24} max={24} value={shift} aria-label={t('editors.songSemitones')}
          onChange={(event) => setShift(Number(event.target.value))} />
        <button type="button" disabled={locked || shift >= 24} onClick={() => setShift(shift + 1)} title={t('editors.songUp')}><I.plus /></button>
      </div>
      <span className="al-state">{shift === 0 ? t('editors.songShiftPrompt') : t(shift > 0 ? 'editors.songShiftUp' : 'editors.songShiftDown', { count: Math.abs(shift) })}</span>
    </div>
    <Hint text={t('editors.songTransposeHint')} />
    <button type="button" className="btn primary" disabled={locked || !valid}
      onClick={() => void flow.requestPreview({ operation: 'transpose-song', options: { semitones: shift } })}>
      <I.eye />{t(flow.busy === 'preview' ? 'editors.computing' : 'editors.songPreviewTranspose')}
    </button>
  </div>;
}

function TuningEditor({ track, tunings, details, flow, locked }: {
  track: Track; tunings: Tuning[]; details: SongDetails; flow: SongEditFlow; locked: boolean;
}) {
  const [preset, setPreset] = useState('');
  const [custom, setCustom] = useState(details.strings.map(pitchName).join(' '));
  const [capo, setCapo] = useState(details.capo);
  const strings = preset === 'custom' ? parsePitches(custom) : undefined;
  const presets = tunings.filter((entry) => entry.instrument === track.family);
  const current = presets.find((entry) => entry.key === track.tuning_key)?.name;
  const valid = isIntegerIn(capo, 0, 24) && (preset !== 'custom' || (!!strings && strings.length <= 8))
    && (preset !== '' || capo !== details.capo);
  return <div className="song-score-form">
    <p className="al-state" title={t('editors.songFromStringOne')}>{current
      ? t('editors.songCurrentTuningNamed', { name: current, strings: details.strings.map(pitchName).join(' '), capo: details.capo })
      : t('editors.songCurrentTuning', { strings: details.strings.map(pitchName).join(' '), capo: details.capo })}</p>
    <label className="review-field">{t('editors.songTuning')}
      <select value={preset} onChange={(event) => setPreset(event.target.value)}>
        <option value="">{t('editors.songUnchanged')}</option>
        {presets.map((entry) => <option key={entry.key} value={entry.key}>{entry.name}</option>)}
        <option value="custom">{t('editors.songCustom')}</option>
      </select>
    </label>
    {preset === 'custom' && <label className="review-field">{t('editors.songCustomStrings')}
      <input type="text" value={custom} onChange={(event) => setCustom(event.target.value)} placeholder="E4 B3 G3 D3 A2 E2"
        aria-invalid={!strings} />
    </label>}
    <label className="review-field"><span className="song-score-label"><SI.capo />{t('editors.songCapo')}</span>
      <input type="number" min={0} max={24} value={capo} onChange={(event) => setCapo(Number(event.target.value))} />
    </label>
    <Hint text={t('editors.songTuningHint')} />
    <button type="button" className="btn primary" disabled={locked || !valid} onClick={() => void flow.requestPreview({
      operation: 'set-tuning',
      options: { track_id: track.id, capo, ...(preset === 'custom' ? { strings } : preset ? { preset } : {}) },
    })}><I.eye />{t(flow.busy === 'preview' ? 'editors.computing' : 'editors.songPreviewTuning')}</button>
  </div>;
}

const syllables: { value: Syllabic; title: Key; text: string }[] = [
  { value: 'single', title: 'editors.songSylSingle', text: 'a' }, { value: 'begin', title: 'editors.songSylBegin', text: 'a-' },
  { value: 'middle', title: 'editors.songSylMiddle', text: '-a-' }, { value: 'end', title: 'editors.songSylEnd', text: '-a' },
];

function LyricsEditor({ trackId, firstBar, lastBar, barCount, details, flow, locked }: {
  trackId: string; firstBar: number; lastBar: number; barCount: number; details: SongDetails; flow: SongEditFlow; locked: boolean;
}) {
  const [noteIndex, setNoteIndex] = useState(details.lyrics[0]?.note_index);
  const [draft, setDraft] = useState<Lyric>();
  const [paste, setPaste] = useState('');
  const [voice, setVoice] = useState(1);
  const target = details.lyrics.find((item) => item.note_index === noteIndex);
  const lyric = draft ?? target?.lyric ?? { text: '', syllabic: 'single' as Syllabic };
  const pasteLabel = lastBar > firstBar ? t('editors.songPasteFromBars', { first: firstBar + 1, last: lastBar + 1 })
    : t('editors.songPasteFromBar', { bar: firstBar + 1 });
  return <div className="song-score-form">
    <label className="review-field"><span className="song-score-label"><SI.paste />{pasteLabel}</span>
      <textarea rows={3} value={paste} onChange={(event) => setPaste(event.target.value)}
        placeholder={t('editors.songPastePlaceholder')} />
    </label>
    <div className="song-score-row">
      <div className="seg" role="group" aria-label={t('editors.songVoice')}>
        {[1, 2].map((value) => <button key={value} type="button" className={voice === value ? 'on' : ''}
          title={t('editors.songPasteToVoice', { n: value })} onClick={() => setVoice(value)}>{value}</button>)}
      </div>
      <button type="button" className="btn primary" disabled={locked || !paste.trim()} onClick={() => void flow.requestPreview({
        operation: 'paste-lyrics',
        options: { track_id: trackId, first_bar: firstBar, last_bar: lastBar > firstBar ? lastBar : barCount - 1, voice, text: paste },
      })}><I.eye />{t('editors.songPreviewLyrics')}</button>
    </div>
    <label className="review-field">{t('editors.songBarNotes', { bar: firstBar + 1 })}
      <select value={noteIndex ?? ''} disabled={!details.lyrics.length} onChange={(event) => {
        setNoteIndex(Number(event.target.value));
        setDraft(undefined);
      }}>
        {!details.lyrics.length && <option value="">{t('editors.songNoVocalNotes')}</option>}
        {details.lyrics.map((item) => <option key={item.note_index} value={item.note_index}>
          {item.lyric
            ? t('editors.labelValue', { label: `${beatLabel(item.pos_q)} · ${pitchName(item.pitch)}`, value: item.lyric.text })
            : `${beatLabel(item.pos_q)} · ${pitchName(item.pitch)}`}
        </option>)}
      </select>
    </label>
    {target && <>
      <div className="song-score-row">
        <input type="text" className="song-score-syllable" value={lyric.text} aria-label={t('editors.songSyllable')}
          onChange={(event) => setDraft({ ...lyric, text: event.target.value })} />
        <div className="seg" role="group" aria-label={t('editors.songSyllablePos')}>
          {syllables.map(({ value, title, text }) => <button key={value} type="button" title={t(title)}
            className={(lyric.syllabic ?? 'single') === value ? 'on' : ''}
            onClick={() => setDraft({ ...lyric, syllabic: value })}>{text}</button>)}
        </div>
      </div>
      <div className="review-actions">
        <button type="button" className="btn" disabled={locked || !lyric.text.trim()} onClick={() => void flow.requestPreview({
          operation: 'set-lyric', options: { track_id: trackId, note_index: target.note_index, lyric: { ...lyric, text: lyric.text.trim() } },
        })}><I.eye />{t('editors.songPreviewSyllable')}</button>
        <button type="button" className="tbtn" disabled={locked || !target.lyric} title={t('editors.songRemoveLyric')} aria-label={t('editors.songRemoveLyric')}
          onClick={() => void flow.requestPreview({ operation: 'set-lyric', options: { track_id: trackId, note_index: target.note_index, lyric: null } })}>
          <I.trash /></button>
      </div>
    </>}
  </div>;
}

export default function SongScoreEditor({
  projectId, version, tracks, trackId, tunings, firstBar, lastBar, barCount, disabled, onBusy, onChanged,
}: Props) {
  const [mode, setMode] = useState<Mode>('transpose');
  const [picked, setPicked] = useState<Partial<Record<Mode, string>>>({});
  const spec = modes.find((item) => item.mode === mode)!;
  const eligible = tracks.filter(spec.fits);
  const selected = tracks.find((track) => track.id === trackId);
  const track = eligible.find((item) => item.id === picked[mode])
    ?? (selected && spec.fits(selected) ? selected : eligible[0]);
  const flow = useSongEdit(projectId, version, `${mode}/${track?.id}/${firstBar}/${lastBar}`, onChanged, onBusy);
  const locked = Boolean(disabled || flow.busy);
  const { key, details, error } = useSongDetails(projectId, version, mode === 'transpose' ? undefined : track?.id, firstBar);

  return <div className="song-score-editor">
    <div className="song-score-row">
      <div className="seg" role="tablist" aria-label={t('editors.songEditAria')}>
        {modes.map((item) => <button key={item.mode} type="button" role="tab" aria-selected={mode === item.mode}
          className={mode === item.mode ? 'on' : ''} title={t(item.title)} aria-label={t(item.title)}
          disabled={!tracks.some(item.fits)} onClick={() => { setMode(item.mode); flow.clear(); }}>{item.icon}</button>)}
      </div>
      <span className="spacer" />
      <UndoButton flow={flow} disabled={disabled} />
    </div>
    <fieldset className="song-score-fields" disabled={locked}>
      {mode !== 'transpose' && track && <TrackPicker tracks={eligible} value={track.id} label={t('common.track')}
        onChange={(id) => { setPicked({ ...picked, [mode]: id }); flow.clear(); }} />}
      {mode === 'transpose' && <Transpose flow={flow} locked={locked} />}
      {mode !== 'transpose' && !track && <p className="al-state">{t('editors.songNoTracks')}</p>}
      {mode !== 'transpose' && track && <BarState details={details} error={error} />}
      {mode === 'tuning' && track && details && <TuningEditor key={key} {...{ track, tunings, details, flow, locked }} />}
      {mode === 'chords' && track && details && <ChordEditor key={key} trackId={track.id} family={track.family} {...{ firstBar, lastBar, details, flow, locked }} />}
      {mode === 'lyrics' && track && details && <LyricsEditor key={key} trackId={track.id} {...{ firstBar, lastBar, barCount, details, flow, locked }} />}
    </fieldset>
    <SongEditPreview flow={flow} disabled={disabled} />
  </div>;
}
