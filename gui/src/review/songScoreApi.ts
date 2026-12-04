import { json, request } from '../shared/api';
import type { ReviewVersion } from './reviewApi';
import { t } from '../shared/i18n';

// Song-level score edits (batch 3) and note techniques (batch 2). Every edit goes through the
// shared revision API: preview is a dry run with note-level detail, apply saves one revision,
// undo reverts the latest one. The CLI equivalents are `bandscribe-cli song query|preview` and
// `bandscribe-cli score edit|undo` with the same JSON.

export type Syllabic = 'single' | 'begin' | 'middle' | 'end';
export type Lyric = { text: string; syllabic?: Syllabic };
export type Chord = { bar?: number; pos_q: string; name: string; frets?: number[]; confidence?: number };
/** A ranked name for the notes at a chord (internal/harmony): score ~0–1, roman in the song's key. */
export type ChordCandidate = { name: string; root: number; suffix: string; bass: number; score: number; tones: number[]; roman?: string };
export type ChordInfo = Chord & { roman?: string; candidates: ChordCandidate[] };

export type TechniqueKind =
  | 'bend' | 'bend_release' | 'pre_bend' | 'pre_bend_release'
  | 'slide_up' | 'slide_down' | 'slide_in_below' | 'slide_in_above' | 'slide_out_up' | 'slide_out_down'
  | 'hammer_on' | 'pull_off' | 'natural_harmonic' | 'artificial_harmonic'
  | 'vibrato' | 'wide_vibrato' | 'palm_mute' | 'ghost_note' | 'let_ring' | 'dead_note' | 'tap';
export type Technique = { kind: TechniqueKind; quarter_tones?: number };
export type TechniqueCandidate = Technique & { confidence: number; source: string };

export type NoteTarget = {
  note_index: number; pos_q: string; dur_q: string; voice: number; pitch: number;
  string?: number; fret?: number; low_conf?: boolean; lyric?: Lyric;
  techniques: Technique[]; technique_candidates?: TechniqueCandidate[];
};
export type LyricTarget = { note_index: number; pos_q: string; pitch: number; voice: number; lyric?: Lyric };

export type SongDetails = ReviewVersion & {
  capo: number;
  strings: number[];
  chord_slots: string[];
  chords: ChordInfo[];
  suggestions: ChordInfo[];
  slot_candidates: Record<string, ChordCandidate[]>;
  key?: { tonic: number; mode: 'major' | 'minor'; name: string };
  lyrics: LyricTarget[];
  notes: NoteTarget[];
};

type TechniqueTarget = { note_index: number } | { first_bar: number; last_bar: number };
export type SongEdits = {
  'transpose-song': { semitones: number };
  'set-tuning': { track_id: string; capo: number; preset?: string; strings?: number[] };
  'set-chord': { track_id: string; bar: number; pos_q: string; name?: string; frets?: number[]; delete?: boolean };
  'apply-chords': { track_id: string; first_bar: number; last_bar: number; sources?: string[] };
  'set-key': { tonic: number; mode: 'major' | 'minor' };
  'set-lyric': { track_id: string; note_index: number; lyric: Lyric | null };
  'paste-lyrics': { track_id: string; first_bar: number; last_bar: number; voice: number; text: string };
  set_techniques: { track: string; techniques: Technique[] } & TechniqueTarget;
};
export type SongOperation = keyof SongEdits;
export type SongEdit = { [Operation in SongOperation]: { operation: Operation; options: SongEdits[Operation] } }[SongOperation];

export type EditChanges = { bars?: number[]; tracks?: string[]; bar_count: number; note_count_change: number };
export type EditResult = ReviewVersion & { operation: string; changes: EditChanges; can_undo: boolean };

export type NoteSample = { note_index: number; bar: number; before: NoteTarget; after: NoteTarget };
export type TrackPreview = {
  track_id: string; name: string;
  pitch_changed: number; fingering_changed: number; new_low_confidence: number; shortened: number;
  techniques_changed: number; lyrics_changed: number;
  chords_added?: Chord[]; chords_removed?: Chord[]; chords_changed?: { before: Chord; after: Chord }[];
  tuning?: { before: number[]; after: number[]; capo_before: number; capo_after: number };
  samples?: NoteSample[];
};
export type SongPreview = EditResult & { track_changes: TrackPreview[] };

const base = (projectId: string) => `/api/projects/${encodeURIComponent(projectId)}/review/score`;

export const songScoreApi = {
  query: (projectId: string, version: ReviewVersion, trackId: string, bar: number, signal?: AbortSignal) =>
    request<SongDetails>(`${base(projectId)}/song`, {
      ...json({ score_hash: version.score_hash, revision: version.revision, track_id: trackId, bar }), signal,
    }),
  preview: (projectId: string, version: ReviewVersion, edit: SongEdit) =>
    request<SongPreview>(`${base(projectId)}/song/preview`, json({
      score_hash: version.score_hash, revision: version.revision, ...edit,
    })),
  apply: (projectId: string, version: ReviewVersion, edit: SongEdit) =>
    request<EditResult>(`${base(projectId)}/edit`, json({
      score_hash: version.score_hash, revision: version.revision, ...edit,
    })),
  undo: (projectId: string, version: ReviewVersion) =>
    request<EditResult>(`${base(projectId)}/undo`, json({ score_hash: version.score_hash, revision: version.revision })),
};

const pitchNames = ['C', 'C♯', 'D', 'E♭', 'E', 'F', 'F♯', 'G', 'A♭', 'A', 'B♭', 'B'];
export const pitchName = (pitch: number) => `${pitchNames[((pitch % 12) + 12) % 12]}${Math.floor(pitch / 12) - 1}`;

// "5/2" quarter notes from the bar start, shown as the beat it falls on ("第 3 拍 +1/2").
export function beatLabel(position: string) {
  const [top, bottom = '1'] = position.split('/');
  const numerator = Number(top);
  const denominator = Number(bottom);
  if (!Number.isInteger(numerator) || !Number.isInteger(denominator) || denominator <= 0) return position;
  const beat = Math.floor(numerator / denominator) + 1;
  const rest = numerator % denominator;
  if (rest === 0) return t('review.beatN', { n: beat });
  const gcd = (a: number, b: number): number => b ? gcd(b, a % b) : a;
  const common = gcd(rest, denominator);
  return t('review.beatNFrac', { n: beat, frac: `${rest / common}/${denominator / common}` });
}
