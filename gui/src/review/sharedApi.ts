import { json, request } from '../shared/api';

// Shared corrections (internal/shared): other people's corrected bars of the same recording.
export type SharedNote = [string, string, number, number | null, number | null, number, string[], string[]];
export type SharedOption = {
  variant: string; count: number; ids: string[]; notes: SharedNote[]; tuning?: number[]; capo?: number;
  model_differs: boolean; retune: boolean; applied: boolean;
};
export type SharedBar = { track: string; bar: number; options: SharedOption[] };
export type SharedView = {
  consent: 'unset' | 'granted' | 'declined'; opted_out: boolean; song_known: boolean; fetched?: string;
  bars: SharedBar[]; majority: number; unaligned: number; error?: string;
};
export type SharedRecord = { project: string; title: string; song_id: string; revision: number; segments: number; sent?: string; status: 'sent' | 'delete_pending'; error?: string };
export type SharedStatus = {
  consent: 'unset' | 'granted' | 'declined'; share_consent_version: number; current_version: number; ask: boolean;
  opt_out: string[]; records: SharedRecord[]; last_error?: string; next_attempt?: string;
};
export type SharedChoice = { track: string; bar: number; variant: string };

const put = (body: unknown): RequestInit => ({ ...json(body), method: 'PUT' });
const post = (body: unknown): RequestInit => ({ ...json(body), method: 'POST' });
const project = (id: string) => `/api/projects/${encodeURIComponent(id)}/shared`;

export const sharedApi = {
  status: () => request<SharedStatus>('/api/shared'),
  consent: (granted: boolean) => request<SharedStatus>('/api/shared/consent', put({ granted })),
  optOut: (id: string, optOut: boolean) => request<SharedStatus>(`/api/shared/songs/${encodeURIComponent(id)}`, put({ opt_out: optOut })),
  remove: (id?: string) => request<SharedStatus>(id ? `/api/shared/songs/${encodeURIComponent(id)}` : '/api/shared', { method: 'DELETE' }),
  view: (id: string, refresh = false) => request<SharedView>(project(id) + (refresh ? '?refresh=1' : '')),
  apply: (id: string, version: { score_hash: string; revision: number }, choices: SharedChoice[], majority = false) =>
    request<{ view: SharedView; applied: number }>(project(id) + '/apply', post({ ...version, choices, majority })),
  report: (id: string, ids: string[]) => request<{ reported: number }>(project(id) + '/report', post({ ids })),
};

/** The consent dialogs announce an answer so the next one (if any) can ask. */
export const CONSENT_ANSWERED = 'bs-consent-answered';
