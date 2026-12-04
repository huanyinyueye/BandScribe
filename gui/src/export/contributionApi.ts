import { json, request, response } from '../shared/api';

export type ContributionRecord = {
  contribution_id: string;
  project: string;
  title: string;
  revision: number;
  bars_changed: number;
  feature_bars: number;
  tracks: string[];
  sealed_bytes: number;
  built: string;
  sent?: string;
  status: 'queued' | 'sent' | 'rejected' | 'delete_pending';
  error?: string;
};

export type ContributionStatus = {
  consent: 'unset' | 'granted' | 'declined';
  consent_version: number;
  current_version: number;
  ask: boolean;
  server_ready: boolean;
  key_id: string;
  opt_out: string[];
  records: ContributionRecord[];
  queued: number;
  uploads_today: number;
  daily_limit: number;
  next_attempt?: string;
  last_error?: string;
};

export type ContributionPreview = {
  summary: { bars_changed: number; feature_bars: number; tracks: string[]; plain_bytes: number; sealed_bytes: number; revision: number };
  bundle: unknown;
};

const put = (body: unknown): RequestInit => ({ ...json(body), method: 'PUT' });

export const contribApi = {
  status: () => request<ContributionStatus>('/api/contribution'),
  consent: (granted: boolean) => request<ContributionStatus>('/api/contribution/consent', put({ granted })),
  optOut: (project: string, optOut: boolean) =>
    request<ContributionStatus>(`/api/contribution/songs/${encodeURIComponent(project)}`, put({ opt_out: optOut })),
  preview: (project: string, signal?: AbortSignal) =>
    request<ContributionPreview>(`/api/projects/${encodeURIComponent(project)}/contribution/preview`, { signal }),
  contribute: (project: string) =>
    request<{ record: ContributionRecord; status: ContributionStatus }>(
      `/api/projects/${encodeURIComponent(project)}/contribution`, { method: 'POST' }),
  send: () => request<ContributionStatus>('/api/contribution/send', { method: 'POST' }),
  remove: (id?: string) => request<ContributionStatus>(
    id ? `/api/contribution/${encodeURIComponent(id)}` : '/api/contribution', { method: 'DELETE' }),
  async download(id: string) {
    const blob = await (await response(`/api/contribution/${encodeURIComponent(id)}/bundle`)).blob();
    const url = URL.createObjectURL(blob);
    const link = document.createElement('a');
    link.href = url;
    link.download = `bandscribe-contribution-${id.slice(0, 8)}.bsc`;
    document.body.append(link);
    link.click();
    link.remove();
    window.setTimeout(() => URL.revokeObjectURL(url), 60_000);
  },
};

export const kb = (bytes: number) => (bytes < 1024 ? `${bytes} B` : `${(bytes / 1024).toFixed(1)} KB`);
