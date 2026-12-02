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
import { Hint } from '../shared/Hint';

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
const modes: { mode: Mode; title: string; icon: ReactNode; fits: (track: Track) => boolean }[] = [
  { mode: 'transpose', title: '整首移調', icon: <SI.transpose />, fits: () => true },
  { mode: 'tuning', title: '調弦與移調夾（TAB 軌）', icon: <SI.tuning />, fits: (track) => track.kind === 'tab' },
  { mode: 'chords', title: '和弦名稱與和弦圖', icon: <SI.chord />, fits: (track) => track.kind !== 'drums' },
  { mode: 'lyrics', title: '歌詞（人聲軌）', icon: <SI.lyrics />, fits: (track) => track.family === 'vocals' },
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
  if (!details) return <p className="al-state" role="status">載入小節…</p>;
  return null;
}

function Transpose({ flow, locked }: { flow: SongEditFlow; locked: boolean }) {
  const [shift, setShift] = useState(0);
  const valid = isIntegerIn(shift, -24, 24) && shift !== 0;
  return <div className="song-score-form">
    <div className="song-score-row">
      <div className="seg" role="group" aria-label="移調半音數">
        <button type="button" disabled={locked || shift <= -24} onClick={() => setShift(shift - 1)} title="降半音"><I.minus /></button>
        <input className="song-score-shift mono" type="number" min={-24} max={24} value={shift} aria-label="半音數"
          onChange={(event) => setShift(Number(event.target.value))} />
        <button type="button" disabled={locked || shift >= 24} onClick={() => setShift(shift + 1)} title="升半音"><I.plus /></button>
      </div>
      <span className="al-state">{shift === 0 ? '選擇要升降幾個半音' : `${shift > 0 ? '升' : '降'} ${Math.abs(shift)} 個半音`}</span>
    </div>
    <Hint text="鼓軌不變；TAB 軌依原調弦重新指派指法，和弦名稱與調號一起移動。" />
    <button type="button" className="btn primary" disabled={locked || !valid}
      onClick={() => void flow.requestPreview({ operation: 'transpose-song', options: { semitones: shift } })}>
      <I.eye />{flow.busy === 'preview' ? '計算中…' : '預覽移調'}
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
    <p className="al-state" title="第 1 弦起">目前 {current ? `${current}・` : ''}{details.strings.map(pitchName).join(' ')}，移調夾 {details.capo}</p>
    <label className="review-field">調弦
      <select value={preset} onChange={(event) => setPreset(event.target.value)}>
        <option value="">不變</option>
        {presets.map((entry) => <option key={entry.key} value={entry.key}>{entry.name}</option>)}
        <option value="custom">自訂</option>
      </select>
    </label>
    {preset === 'custom' && <label className="review-field">各弦空弦音高，從第 1 弦起
      <input type="text" value={custom} onChange={(event) => setCustom(event.target.value)} placeholder="E4 B3 G3 D3 A2 E2"
        aria-invalid={!strings} />
    </label>}
    <label className="review-field"><span className="song-score-label"><SI.capo />移調夾品格</span>
      <input type="number" min={0} max={24} value={capo} onChange={(event) => setCapo(Number(event.target.value))} />
    </label>
    <Hint text="換調弦或移調夾後，音高不變，指法重新指派；把位放不下的音會移八度並標成低信心。" />
    <button type="button" className="btn primary" disabled={locked || !valid} onClick={() => void flow.requestPreview({
      operation: 'set-tuning',
      options: { track_id: track.id, capo, ...(preset === 'custom' ? { strings } : preset ? { preset } : {}) },
    })}><I.eye />{flow.busy === 'preview' ? '計算中…' : '預覽調弦'}</button>
  </div>;
}

function ChordEditor({ trackId, firstBar, lastBar, details, flow, locked }: {
  trackId: string; firstBar: number; lastBar: number; details: SongDetails; flow: SongEditFlow; locked: boolean;
}) {
  const [position, setPosition] = useState(details.chords[0]?.pos_q ?? details.suggestions[0]?.pos_q ?? details.chord_slots[0] ?? '');
  const [draft, setDraft] = useState<{ name?: string; frets?: string }>({});
  const saved = details.chords.find((chord) => chord.pos_q === position);
  const name = draft.name ?? saved?.name ?? '';
  const fretText = draft.frets ?? (saved?.frets ?? []).join(' ');
  const frets = fretText.trim() ? fretText.trim().split(/[\s,]+/).map(Number) : undefined;
  const tab = details.strings.length > 0;
  const validFrets = !frets || (frets.length === details.strings.length && frets.every((fret) => isIntegerIn(fret, -1, 24 - details.capo)));
  const location = { track_id: trackId, bar: firstBar, pos_q: position };
  const choose = (next: string, chord?: Chord) => {
    setPosition(next);
    setDraft(chord ? { name: chord.name, frets: chord.frets?.join(' ') ?? '' } : {});
  };
  return <div className="song-score-form">
    <label className="review-field">第 {firstBar + 1} 小節的拍點
      <select value={position} onChange={(event) => choose(event.target.value)}>
        {details.chord_slots.map((slot) => {
          const chord = details.chords.find((item) => item.pos_q === slot);
          return <option key={slot} value={slot}>{beatLabel(slot)}{chord ? `：${chord.name}` : ''}</option>;
        })}
      </select>
    </label>
    {details.suggestions.length > 0 && <div className="song-score-row" role="group" aria-label="由音符推得的和弦">
      <SI.wand />
      {details.suggestions.map((chord) => <button key={chord.pos_q} type="button" className="tbtn text sm"
        disabled={locked} onClick={() => choose(chord.pos_q, chord)}
        title={`${beatLabel(chord.pos_q)}，信心 ${Math.round((chord.confidence ?? 0) * 100)}%`}>{chord.name}</button>)}
    </div>}
    <label className="review-field">和弦名稱
      <input type="text" value={name} placeholder="Am7、F#m7b5、C/G" onChange={(event) => setDraft({ ...draft, name: event.target.value })} />
    </label>
    {tab && <label className="review-field" title="第 1 弦起，-1 表示不彈；留空時依這拍的音符產生">和弦圖品格
      <input type="text" className="mono" value={fretText} placeholder={details.strings.map(() => 'x').join(' ')} aria-invalid={!validFrets}
        onChange={(event) => setDraft({ ...draft, frets: event.target.value })} />
    </label>}
    <div className="review-actions">
      <button type="button" className="btn primary" disabled={locked || !position || !name.trim() || !validFrets}
        onClick={() => void flow.requestPreview({ operation: 'set-chord', options: { ...location, name: name.trim(), frets } })}>
        <I.eye />預覽和弦
      </button>
      <button type="button" className="tbtn" disabled={locked || !saved} title="移除這拍的和弦" aria-label="移除這拍的和弦"
        onClick={() => void flow.requestPreview({ operation: 'set-chord', options: { ...location, delete: true } })}><I.trash /></button>
      <button type="button" className="btn" disabled={locked}
        title="依音符推斷和弦，已標的和弦保留不動"
        onClick={() => void flow.requestPreview({ operation: 'apply-chords', options: { track_id: trackId, first_bar: firstBar, last_bar: lastBar } })}>
        <SI.wand />推斷第 {firstBar + 1}{lastBar > firstBar ? `–${lastBar + 1}` : ''} 小節
      </button>
    </div>
  </div>;
}

const syllables: { value: Syllabic; title: string; text: string }[] = [
  { value: 'single', title: '獨立音節', text: 'a' }, { value: 'begin', title: '字首（後接連字號）', text: 'a-' },
  { value: 'middle', title: '字中', text: '-a-' }, { value: 'end', title: '字尾', text: '-a' },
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
  const range = lastBar > firstBar ? `第 ${firstBar + 1}–${lastBar + 1} 小節` : `第 ${firstBar + 1} 小節起`;
  return <div className="song-score-form">
    <label className="review-field"><span className="song-score-label"><SI.paste />貼上歌詞，從{range}的第一個音開始</span>
      <textarea rows={3} value={paste} onChange={(event) => setPaste(event.target.value)}
        placeholder={'空格分字，連字號分音節，_ 空出一個音\n中日文每個字一個音'} />
    </label>
    <div className="song-score-row">
      <div className="seg" role="group" aria-label="聲部">
        {[1, 2].map((value) => <button key={value} type="button" className={voice === value ? 'on' : ''}
          title={`貼到第 ${value} 聲部`} onClick={() => setVoice(value)}>{value}</button>)}
      </div>
      <button type="button" className="btn primary" disabled={locked || !paste.trim()} onClick={() => void flow.requestPreview({
        operation: 'paste-lyrics',
        options: { track_id: trackId, first_bar: firstBar, last_bar: lastBar > firstBar ? lastBar : barCount - 1, voice, text: paste },
      })}><I.eye />預覽歌詞</button>
    </div>
    <label className="review-field">第 {firstBar + 1} 小節的音
      <select value={noteIndex ?? ''} disabled={!details.lyrics.length} onChange={(event) => {
        setNoteIndex(Number(event.target.value));
        setDraft(undefined);
      }}>
        {!details.lyrics.length && <option value="">這小節沒有人聲音符</option>}
        {details.lyrics.map((item) => <option key={item.note_index} value={item.note_index}>
          {beatLabel(item.pos_q)} · {pitchName(item.pitch)}{item.lyric ? `：${item.lyric.text}` : ''}
        </option>)}
      </select>
    </label>
    {target && <>
      <div className="song-score-row">
        <input type="text" className="song-score-syllable" value={lyric.text} aria-label="音節"
          onChange={(event) => setDraft({ ...lyric, text: event.target.value })} />
        <div className="seg" role="group" aria-label="音節位置">
          {syllables.map(({ value, title, text }) => <button key={value} type="button" title={title}
            className={(lyric.syllabic ?? 'single') === value ? 'on' : ''}
            onClick={() => setDraft({ ...lyric, syllabic: value })}>{text}</button>)}
        </div>
      </div>
      <div className="review-actions">
        <button type="button" className="btn" disabled={locked || !lyric.text.trim()} onClick={() => void flow.requestPreview({
          operation: 'set-lyric', options: { track_id: trackId, note_index: target.note_index, lyric: { ...lyric, text: lyric.text.trim() } },
        })}><I.eye />預覽音節</button>
        <button type="button" className="tbtn" disabled={locked || !target.lyric} title="移除這個音的歌詞" aria-label="移除這個音的歌詞"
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
      <div className="seg" role="tablist" aria-label="樂曲編輯">
        {modes.map((item) => <button key={item.mode} type="button" role="tab" aria-selected={mode === item.mode}
          className={mode === item.mode ? 'on' : ''} title={item.title} aria-label={item.title}
          disabled={!tracks.some(item.fits)} onClick={() => { setMode(item.mode); flow.clear(); }}>{item.icon}</button>)}
      </div>
      <span className="spacer" />
      <UndoButton flow={flow} disabled={disabled} />
    </div>
    <fieldset className="song-score-fields" disabled={locked}>
      {mode !== 'transpose' && track && <TrackPicker tracks={eligible} value={track.id} label="軌道"
        onChange={(id) => { setPicked({ ...picked, [mode]: id }); flow.clear(); }} />}
      {mode === 'transpose' && <Transpose flow={flow} locked={locked} />}
      {mode !== 'transpose' && !track && <p className="al-state">沒有可以編輯的軌道。</p>}
      {mode !== 'transpose' && track && <BarState details={details} error={error} />}
      {mode === 'tuning' && track && details && <TuningEditor key={key} {...{ track, tunings, details, flow, locked }} />}
      {mode === 'chords' && track && details && <ChordEditor key={key} trackId={track.id} {...{ firstBar, lastBar, details, flow, locked }} />}
      {mode === 'lyrics' && track && details && <LyricsEditor key={key} trackId={track.id} {...{ firstBar, lastBar, barCount, details, flow, locked }} />}
    </fieldset>
    <SongEditPreview flow={flow} disabled={disabled} />
  </div>;
}
