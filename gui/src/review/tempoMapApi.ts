import { json, request } from '../shared/api';
import type { ReviewVersion } from './reviewApi';

export type BarRange = { first: number; last: number };
type Meter = { numerator: number; denominator: number };
type OperationOptions = {
  'set-tempo': { bpm: number };
  'set-meter': Meter;
  'split-bar': { at_beat: number };
  'insert-bars': Meter & { count: number };
  'merge-bars': unknown;
  'delete-bars': unknown;
  'set-section': { name: string };
  'set-repeat': { repeat_start: boolean; repeat_count: number; alternate_endings: number };
  'paste-bars': { source_first: number; source_last: number };
  'clear-bars': unknown;
  'set-tuplet': { track_id: string; subdivisions: number };
};

export type TempoMapOperation = keyof OperationOptions;
export type TempoMapEdit = {
  [Operation in TempoMapOperation]: {
    operation: Operation;
    options: BarRange & OperationOptions[Operation];
  };
}[TempoMapOperation];

export type TempoMapResult = ReviewVersion & {
  operation: TempoMapOperation | 'undo';
  changes: { bars?: number[]; tracks?: string[]; bar_count: number; note_count_change: number };
  can_undo: boolean;
};

export type SectionSuggestion = { bar: number; name: string; confidence: number };

const scoreReviewUrl = (projectId: string) => `/api/projects/${encodeURIComponent(projectId)}/review/score`;

export const tempoMapApi = {
  edit: (projectId: string, { score_hash, revision }: ReviewVersion, edit: TempoMapEdit, dryRun: boolean) =>
    request<TempoMapResult>(`${scoreReviewUrl(projectId)}/edit`, json({
      score_hash, revision, ...edit, dry_run: dryRun,
    })),
  undo: (projectId: string, { score_hash, revision }: ReviewVersion) =>
    request<TempoMapResult>(`${scoreReviewUrl(projectId)}/undo`, json({ score_hash, revision })),
  sections: (projectId: string, signal: AbortSignal) =>
    request<{ suggestions: SectionSuggestion[] | null }>(`${scoreReviewUrl(projectId)}/sections`, { signal }),
};
