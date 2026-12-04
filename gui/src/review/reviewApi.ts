import { request, response, json } from '../shared/api';
import type { ScoreSummary, Tuning } from '../shared/api';

export type ReviewVersion = { score_hash: string; revision: number };
export type ReviewInstrument = {
  id: string; name: string; family: string; kind: string; group: string; low?: number; high?: number;
  transposition?: number; tuning?: string; voices?: number; hands?: boolean;
};
export type Review = ReviewVersion & {
  tracks: ScoreSummary['tracks'];
  bars: ScoreSummary['bars'];
  can_undo: boolean;
  can_redo?: boolean;
  instruments: ReviewInstrument[];
  tunings: Tuning[];
  export_current: boolean;
  // The revision last saved with 儲存; edits after it are stored but shown as unsaved.
  saved_revision?: number;
};

export type NewReviewTrack = { instrument: string; name: string; tuning: string };

export type RegionOperation = 'rerun' | 'move' | 'transpose' | 'quantize' | 'chords' | 'voice';
export type RegionRequest = ReviewVersion & {
  operation: RegionOperation; track_id: string; first_bar: number; last_bar: number;
  target_track_id?: string; stem?: string; boundaries?: number[]; semitones?: number; grid?: number;
  from_voice?: number; to_voice?: number; engines?: string[]; sensitivity?: number;
};
export type RegionNote = { pitch: number; pos_q: number; dur_q: number; string?: number; fret?: number; voice: number };
export type RegionBar = {
  bar: number; track_id: string; before: number; after: number;
  removed?: number; added?: number; before_notes?: RegionNote[]; after_notes?: RegionNote[];
};
export type RegionResult = ReviewVersion & {
  operation: RegionOperation; token?: string; undo_token?: string; bars: RegionBar[]; changed_notes?: number;
  skipped_notes?: number; kept_manual?: number;
};

export type ScoreStep = ReviewVersion & { operation: string; can_undo: boolean; can_redo?: boolean };
const scoreBase = (projectId: string) => `/api/projects/${encodeURIComponent(projectId)}/review/score`;

export const reviewApi = {
  undo: (projectId: string, version: ReviewVersion) =>
    request<ScoreStep>(`${scoreBase(projectId)}/undo`, json({ score_hash: version.score_hash, revision: version.revision })),
  redo: (projectId: string, version: ReviewVersion) =>
    request<ScoreStep>(`${scoreBase(projectId)}/redo`, json({ score_hash: version.score_hash, revision: version.revision })),
  // Any score operation of `bandscribe-cli score ops`, applied as one revision.
  edit: (projectId: string, version: ReviewVersion, operation: string, options: Record<string, unknown>) =>
    request<ScoreStep>(`${scoreBase(projectId)}/edit`, json({
      score_hash: version.score_hash, revision: version.revision, operation, options,
    })),
  // Guitar Pro style paste: the notes of source bars over the bars from `first` of a track of the same kind.
  pasteBars: (projectId: string, version: ReviewVersion, paste: {
    track_id: string; source_track_id: string; source_first: number; source_last: number; first: number;
  }) => request<ScoreStep>(`${scoreBase(projectId)}/edit`, json({
    score_hash: version.score_hash, revision: version.revision, operation: 'paste-track-bars', options: paste,
  })),
  save: (projectId: string, version: ReviewVersion) =>
    request<Review>(`/api/projects/${projectId}/review/save`, json({ score_hash: version.score_hash, revision: version.revision })),
  load: (projectId: string, signal?: AbortSignal) =>
    request<Review>(`/api/projects/${projectId}/review`, { signal }),
  exportScore: (projectId: string, version: ReviewVersion, format: 'gp' | 'gp5' | 'midi' | 'musicxml') =>
    request<{ path: string }>(`/api/projects/${projectId}/review/score/export`, json({
      score_hash: version.score_hash, revision: version.revision, format,
    })),
  musicXml: async (projectId: string, version: ReviewVersion, signal: AbortSignal, part?: { track: string; voice?: number }) => {
    const query = new URLSearchParams({ score_hash: version.score_hash, revision: String(version.revision) });
    if (part) {
      query.set('track', part.track);
      if (part.voice != null) query.set('voice', String(part.voice));
    }
    return (await response(`/api/projects/${projectId}/review/musicxml?${query}`, { signal })).text();
  },
  addTrack: (projectId: string, version: ReviewVersion, track: NewReviewTrack) =>
    request<Review & { track_id: string }>(`/api/projects/${projectId}/review/tracks`, json({
      score_hash: version.score_hash, revision: version.revision, ...track,
    })),
  previewRegion: (projectId: string, args: RegionRequest, signal: AbortSignal) =>
    request<RegionResult>(`/api/projects/${projectId}/review/region/preview`, { ...json(args), signal }),
  applyRegion: (projectId: string, token: string) =>
    request<RegionResult>(`/api/projects/${projectId}/review/region/apply`, json({ token })),
  undoRegion: (projectId: string, token: string) =>
    request<RegionResult>(`/api/projects/${projectId}/review/region/undo`, json({ token })),
};
