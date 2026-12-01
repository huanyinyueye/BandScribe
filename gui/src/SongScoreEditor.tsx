import { useEffect, useState } from 'react';
import { ApiError, json, request } from './api';
import type { Tuning } from './api';
import type { Review, ReviewVersion } from './reviewApi';
import './SongScoreEditor.css';

type Chord = { pos_q: string; name: string; frets?: number[]; confidence?: number };
type Syllabic = 'single' | 'begin' | 'middle' | 'end';
type Lyric = { text: string; syllabic?: Syllabic };
type LyricTarget = { note_index: number; pos_q: string; pitch: number; voice: number; lyric?: Lyric };
type SongDetails = ReviewVersion & {
  capo: number;
  strings: number[];
  chord_slots: string[];
  chords: Chord[];
  suggestions: Chord[];
  lyrics: LyricTarget[];
};

type EditOptions = {
  'transpose-song': { semitones: number };
  'set-tuning': { track_id: string; capo: number; preset?: string; strings?: number[] };
  'set-chord': { track_id: string; bar: number; pos_q: string; name?: string; frets?: number[]; delete?: boolean };
  'apply-chords': { track_id: string; first_bar: number; last_bar: number };
  'set-lyric': { track_id: string; note_index: number; lyric: Lyric | null };
  'paste-lyrics': { track_id: string; first_bar: number; last_bar: number; voice: number; text: string };
};
type RunEdit = <Operation extends keyof EditOptions>(operation: Operation, options: EditOptions[Operation]) => Promise<void>;

type Props = {
  projectId: string;
  version: ReviewVersion;
  track?: Review['tracks'][number];
  tunings: Tuning[];
  firstBar: number;
  lastBar: number;
  disabled?: boolean;
  onBusy?: (busy: boolean) => void;
  onChanged: () => void | Promise<void>;
};

const pitchNames = ['C', 'C♯', 'D', 'E♭', 'E', 'F', 'F♯', 'G', 'A♭', 'A', 'B♭', 'B'];
const pitchName = (pitch: number) => `${pitchNames[pitch % 12]}${Math.floor(pitch / 12) - 1}`;
const positionLabel = (position: string) => position === '0' || position === '0/1' ? '小節開頭' : `距開頭 ${position} 拍`;
const integerList = (text: string) => text.trim().split(/[\s,]+/).map(Number);
const isIntegerIn = (value: number, low: number, high: number) => Number.isInteger(value) && value >= low && value <= high;

function TuningEditor({ track, tunings, details, run, locked }: {
  track: NonNullable<Props['track']>; tunings: Tuning[]; details: SongDetails; run: RunEdit; locked: boolean;
}) {
  const [preset, setPreset] = useState('');
  const [strings, setStrings] = useState(details.strings.join(' '));
  const [capo, setCapo] = useState(String(details.capo));
  const parsedStrings = integerList(strings);
  const capoFret = capo.trim() === '' ? NaN : Number(capo);
  const customValid = strings.trim() !== '' && parsedStrings.length <= 8 && parsedStrings.every((pitch) => isIntegerIn(pitch, 0, 127 - capoFret));
  const current = track.tuning_key ? tunings.find((entry) => entry.key === track.tuning_key)?.name : undefined;

  return <form className="song-score-form" onSubmit={(event) => {
    event.preventDefault();
    void run('set-tuning', {
      track_id: track.id, capo: capoFret,
      ...(preset === 'custom' ? { strings: parsedStrings } : preset ? { preset } : {}),
    });
  }}>
    <label className="review-field">調弦
      <select value={preset} onChange={(event) => setPreset(event.target.value)}>
        <option value="">{current ?? '目前調弦'}（{details.strings.map(pitchName).join(' ')}）</option>
        {tunings.filter((entry) => entry.instrument === track.family).map((entry) =>
          <option key={entry.key} value={entry.key}>{entry.name}</option>)}
        <option value="custom">自訂調弦</option>
      </select>
    </label>
    {preset === 'custom' && <label className="review-field">空弦 MIDI 音高，從第 1 弦起
      <input value={strings} onChange={(event) => setStrings(event.target.value)} />
    </label>}
    <label className="review-field">移調夾品格
      <input type="number" min={0} max={24} value={capo} onChange={(event) => setCapo(event.target.value)} />
    </label>
    <button type="submit" className="btn" disabled={locked || !isIntegerIn(capoFret, 0, 24) || (preset === 'custom' && !customValid)}>
      套用調弦與移調夾
    </button>
  </form>;
}

function ChordEditor({ trackId, firstBar, lastBar, details, run, locked }: {
  trackId: string; firstBar: number; lastBar: number; details: SongDetails; run: RunEdit; locked: boolean;
}) {
  const [position, setPosition] = useState(details.chord_slots[0] ?? '');
  const [draft, setDraft] = useState<Chord>();
  const saved = details.chords.find((chord) => chord.pos_q === position);
  const name = draft?.name ?? saved?.name ?? '';
  const [fretText, setFretText] = useState<string>();
  const fretInput = fretText ?? (draft?.frets ?? saved?.frets ?? []).join(' ');
  const frets = fretInput.trim() ? integerList(fretInput) : undefined;
  const validFrets = !frets || (frets.length === details.strings.length && frets.every((fret) => isIntegerIn(fret, -1, 24 - details.capo)));
  const location = { track_id: trackId, bar: firstBar, pos_q: position };

  function selectPosition(next: string, chord?: Chord) {
    setPosition(next);
    setDraft(chord);
    setFretText(undefined);
  }

  return <form className="song-score-form" onSubmit={(event) => {
    event.preventDefault();
    void run('set-chord', { ...location, name: name.trim(), frets });
  }}>
    <label className="review-field">第 {firstBar + 1} 小節的拍點
      <select value={position} onChange={(event) => selectPosition(event.target.value)}>
        {details.chord_slots.map((slot) => <option key={slot} value={slot}>
          {positionLabel(slot)}{details.chords.find((chord) => chord.pos_q === slot)
            ? ` · ${details.chords.find((chord) => chord.pos_q === slot)?.name}` : ''}
        </option>)}
      </select>
    </label>
    <label className="review-field">和弦名稱
      <input value={name} onChange={(event) => setDraft({ pos_q: position, name: event.target.value, frets })} />
    </label>
    {details.strings.length > 0 && <label className="review-field">各弦品格（第 1 弦起，−1 為不彈，留空依音符產生）
      <input value={fretInput} onChange={(event) => setFretText(event.target.value)} />
    </label>}
    <div className="review-actions">
      <button className="btn" type="submit" disabled={locked || !position || !name.trim() || !validFrets}>儲存和弦</button>
      <button className="btn" type="button" disabled={locked || !saved}
        onClick={() => void run('set-chord', { ...location, delete: true })}>移除和弦</button>
      <button className="btn" type="button" disabled={locked || (firstBar === lastBar && details.suggestions.length === 0)}
        onClick={() => void run('apply-chords', { track_id: trackId, first_bar: firstBar, last_bar: lastBar })}>套用選取小節的和弦建議</button>
    </div>
    {details.suggestions.length > 0 && <ul className="song-chord-suggestions" aria-label="和弦建議">
      {details.suggestions.map((chord) => <li key={chord.pos_q}>
        <button className="btn" type="button" disabled={locked} onClick={() => selectPosition(chord.pos_q, chord)}>
          {positionLabel(chord.pos_q)} · {chord.name}（{Math.round((chord.confidence ?? 0) * 100)}%）
        </button>
      </li>)}
    </ul>}
  </form>;
}

function LyricsEditor({ trackId, firstBar, lastBar, details, run, locked }: {
  trackId: string; firstBar: number; lastBar: number; details: SongDetails; run: RunEdit; locked: boolean;
}) {
  const [noteIndex, setNoteIndex] = useState(details.lyrics[0]?.note_index);
  const [draft, setDraft] = useState<Lyric>();
  const [paste, setPaste] = useState('');
  const [voice, setVoice] = useState(1);
  const note = details.lyrics.find((target) => target.note_index === noteIndex);
  const lyric = draft ?? note?.lyric ?? { text: '', syllabic: 'single' };
  const syllables: { value: Syllabic; label: string }[] = [
    { value: 'single', label: '單一音節' }, { value: 'begin', label: '字首' },
    { value: 'middle', label: '字中' }, { value: 'end', label: '字尾' },
  ];

  return <div className="song-score-form">
    <label className="review-field">第 {firstBar + 1} 小節的人聲音符
      <select value={noteIndex ?? ''} disabled={!details.lyrics.length} onChange={(event) => {
        setNoteIndex(Number(event.target.value));
        setDraft(undefined);
      }}>
        {details.lyrics.length === 0 && <option value="">此小節沒有音符</option>}
        {details.lyrics.map((target) => <option key={target.note_index} value={target.note_index}>
          {positionLabel(target.pos_q)} · {pitchName(target.pitch)} · 聲部 {target.voice}
        </option>)}
      </select>
    </label>
    {note && <>
      <div className="review-range">
        <label className="review-field">音節
          <input value={lyric.text} onChange={(event) => setDraft({ ...lyric, text: event.target.value })} />
        </label>
        <label className="review-field">音節位置
          <select value={lyric.syllabic ?? 'single'}
            onChange={(event) => setDraft({ ...lyric, syllabic: event.target.value as Syllabic })}>
            {syllables.map(({ value, label }) => <option key={value} value={value}>{label}</option>)}
          </select>
        </label>
      </div>
      <div className="review-actions">
        <button className="btn" type="button" disabled={locked || !lyric.text.trim()}
          onClick={() => void run('set-lyric', { track_id: trackId, note_index: note.note_index, lyric })}>儲存音節</button>
        <button className="btn" type="button" disabled={locked || !note.lyric}
          onClick={() => void run('set-lyric', { track_id: trackId, note_index: note.note_index, lyric: null })}>移除音節</button>
      </div>
    </>}
    <label className="review-field">貼上歌詞（空格分字，連字號分音節，_ 跳過一音）
      <textarea rows={3} value={paste} onChange={(event) => setPaste(event.target.value)} />
    </label>
    <label className="review-field">貼到聲部
      <select value={voice} onChange={(event) => setVoice(Number(event.target.value))}>
        <option value={1}>1</option><option value={2}>2</option>
      </select>
    </label>
    <button type="button" className="btn" disabled={locked || !paste.trim()} onClick={() =>
      void run('paste-lyrics', { track_id: trackId, first_bar: firstBar, last_bar: lastBar, text: paste, voice })
    }>套用至第 {firstBar + 1}–{lastBar + 1} 小節</button>
  </div>;
}

export default function SongScoreEditor({
  projectId, version, track, tunings, firstBar, lastBar, disabled, onBusy, onChanged,
}: Props) {
  const [mode, setMode] = useState('transpose');
  const [shift, setShift] = useState('0');
  const [query, setQuery] = useState<{ key: string; data?: SongDetails; error?: string }>();
  const [busy, setBusy] = useState(false);
  const [status, setStatus] = useState<{ message: string; error?: boolean }>();
  const trackId = track?.id;
  const { score_hash, revision } = version;
  const url = `/api/projects/${encodeURIComponent(projectId)}/review/score`;
  const key = `${projectId}/${score_hash}/${revision}/${trackId}/${firstBar}`;
  const view = mode === 'tuning' && track?.kind !== 'tab'
    || mode === 'chords' && (!track || track.kind === 'drums')
    || mode === 'lyrics' && track?.family !== 'vocals' ? 'transpose' : mode;
  const needsDetails = view !== 'transpose' && !!trackId;
  const details = query?.key === key ? query.data : undefined;
  const queryError = query?.key === key ? query.error : undefined;
  const locked = Boolean(disabled || busy);

  useEffect(() => {
    if (!needsDetails) return;
    const controller = new AbortController();
    void request<SongDetails>(`${url}/song`, {
      ...json({ score_hash, revision, track_id: trackId, bar: firstBar }), signal: controller.signal,
    }).then((data) => {
      if (!controller.signal.aborted) setQuery({ key, data });
    }, (error: unknown) => {
      if (!controller.signal.aborted) setQuery({ key, error: error instanceof Error ? error.message : '無法載入譜面資料。' });
    });
    return () => controller.abort();
  }, [firstBar, key, needsDetails, revision, score_hash, trackId, url]);

  const run: RunEdit = async (operation, options) => {
    setBusy(true);
    onBusy?.(true);
    setStatus(undefined);
    try {
      await request(`${url}/edit`, json({ score_hash, revision, operation, options }));
      await onChanged();
      setStatus({ message: '已套用到修訂譜。' });
    } catch (error) {
      setStatus({ message: error instanceof Error ? error.message : '無法更新修訂譜。', error: true });
      if (error instanceof ApiError && error.status === 409) {
        try {
          await onChanged();
        } catch (refreshError) {
          setStatus({ message: refreshError instanceof Error ? refreshError.message : '無法重新載入修訂譜。', error: true });
        }
      }
    } finally {
      setBusy(false);
      onBusy?.(false);
    }
  };
  const semitones = Number(shift);

  return <details className="song-score-editor">
    <summary>移調、和弦與歌詞</summary>
    <fieldset className="al song-score-fields" disabled={locked}>
      <label className="review-field">編輯項目
        <select value={view} onChange={(event) => { setMode(event.target.value); setStatus(undefined); }}>
          <option value="transpose">整首移調</option>
          {track?.kind === 'tab' && <option value="tuning">調弦與移調夾</option>}
          {track && track.kind !== 'drums' && <option value="chords">和弦</option>}
          {track?.family === 'vocals' && <option value="lyrics">歌詞</option>}
        </select>
      </label>
      {view === 'transpose' && <form className="song-score-form" onSubmit={(event) => {
        event.preventDefault();
        void run('transpose-song', { semitones });
      }}>
        <label className="review-field">半音數（負數降低）
          <input type="number" min={-127} max={127} value={shift} onChange={(event) => setShift(event.target.value)} />
        </label>
        <button type="submit" className="btn" disabled={!isIntegerIn(semitones, -127, 127) || semitones === 0}>移調</button>
      </form>}
      {needsDetails && !details && (queryError ? <p className="al-state error" role="alert">{queryError}</p>
        : <p className="al-state" role="status">載入譜面資料…</p>)}
      {view === 'tuning' && track && details && <TuningEditor key={key} {...{ track, tunings, details, run, locked }} />}
      {view === 'chords' && trackId && details && <ChordEditor key={key} {...{ trackId, firstBar, lastBar, details, run, locked }} />}
      {view === 'lyrics' && trackId && details && <LyricsEditor key={key} {...{ trackId, firstBar, lastBar, details, run, locked }} />}
      {status && <p className={`al-state${status.error ? ' error' : ''}`} role={status.error ? 'alert' : 'status'}>{status.message}</p>}
    </fieldset>
  </details>;
}
