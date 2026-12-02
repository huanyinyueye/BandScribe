import { request, response, json } from '../shared/api';
import type { ScoreSummary, Tuning } from '../shared/api';

export type ReviewVersion = { score_hash: string; revision: number };
export type ReviewInstrument = { id: string; name: string; family: string; kind: string };
export type Review = ReviewVersion & {
  tracks: ScoreSummary['tracks'];
  bars: ScoreSummary['bars'];
  can_undo: boolean;
  instruments: ReviewInstrument[];
  tunings: Tuning[];
  export_current: boolean;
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

export const reviewApi = {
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
