import { useEffect, useRef, useState } from 'react';
import { api, ApiError } from '../shared/api';
import type { Config, Job } from '../shared/api';
import { t } from '../shared/i18n';

type WorkStatus = Job['status'] | 'waiting' | 'uploading' | 'checking' | 'starting';

type WorkItem = {
  id: number;
  name: string;
  file: File | null;
  config: Partial<Config>;
  projectId: string | null;
  status: WorkStatus;
  job: Job | null;
  reused: boolean;
  cancelling: boolean;
  error: string | null;
  connectionLost: boolean;
};

export function isWorkFinished(status: WorkStatus) {
  return status === 'done' || status === 'failed' || status === 'cancelled';
}

const errorText = (error: unknown) => error instanceof Error ? error.message : String(error);

export function useWorkQueue() {
  const [items, setItems] = useState<WorkItem[]>([]);
  const current = useRef<WorkItem[]>([]);
  const sequence = useRef(0);
  const draining = useRef(false);
  const lifetime = useRef<AbortController | null>(null);

  useEffect(() => {
    const controller = new AbortController();
    lifetime.current = controller;
    return () => controller.abort();
  }, []);

  const find = (id: number) => current.current.find((item) => item.id === id);
  const commit = (next: WorkItem[]) => {
    current.current = next;
    if (!lifetime.current?.signal.aborted) setItems(next);
  };
  const update = (id: number, patch: Partial<WorkItem>) =>
    commit(current.current.map((item) => item.id === id ? { ...item, ...patch } : item));

  async function cancelJob(id: number, jobId: string) {
    try {
      await api.cancel(jobId);
    } catch (error) {
      const item = find(id);
      if (item?.job?.id === jobId && !isWorkFinished(item.status) && !lifetime.current?.signal.aborted) {
        update(id, { cancelling: false, error: t('app.cancelFailed', { error: errorText(error) }) });
      }
    }
  }

  async function run(item: WorkItem, signal: AbortSignal) {
    let projectId = item.projectId;
    try {
      if (!projectId && item.file) {
        update(item.id, { status: 'uploading' });
        projectId = (await api.upload(item.file)).id;
        if (signal.aborted) return;
        update(item.id, { projectId, file: null });
      }
      if (!projectId) throw new Error(t('app.audioMissing'));
      if (find(item.id)?.cancelling) {
        update(item.id, { status: 'cancelled', cancelling: false });
        return;
      }

      update(item.id, { status: 'checking' });
      const project = await api.project(projectId);
      if (signal.aborted) return;
      if (find(item.id)?.cancelling) {
        update(item.id, { status: 'cancelled', cancelling: false });
        return;
      }
      if (project.job) throw new Error(t('app.jobExists'));
      if (project.batch_result === 'blocked') {
        throw new Error(t('app.batchBlocked'));
      }
      if (project.batch_result === 'reuse') {
        update(item.id, { status: 'done', reused: true });
        return;
      }

      update(item.id, { status: 'starting' });
      let job = await api.runBatch(projectId, item.config);
      if (signal.aborted) return;
      if (!job) {
        const cancelled = find(item.id)?.cancelling;
        update(item.id, { status: cancelled ? 'cancelled' : 'done', reused: !cancelled, cancelling: false });
        return;
      }
      update(item.id, { status: job.status, job });
      if (find(item.id)?.cancelling && !isWorkFinished(job.status)) {
        void cancelJob(item.id, job.id);
      }

      while (!signal.aborted && !isWorkFinished(job.status)) {
        await new Promise<void>((resolve) => setTimeout(resolve, 500));
        if (signal.aborted) return;
        try {
          job = await api.job(job.id);
          if (signal.aborted) return;
          update(item.id, { status: job.status, job, connectionLost: false });
        } catch (error) {
          if (signal.aborted) return;
          if (error instanceof ApiError && error.status === 404) throw error;
          if (!find(item.id)?.connectionLost) update(item.id, { connectionLost: true });
        }
      }
      if (!signal.aborted) update(item.id, { cancelling: false, error: job.error });
    } catch (error) {
      if (signal.aborted) return;
      const latest = find(item.id);
      const cancelled = latest?.cancelling && (latest.status === 'uploading' || latest.status === 'checking');
      update(item.id, {
        status: cancelled ? 'cancelled' : 'failed',
        cancelling: false,
        connectionLost: false,
        error: cancelled ? null : errorText(error),
      });
    }
  }

  async function drain() {
    const signal = lifetime.current?.signal;
    if (!signal || signal.aborted || draining.current) return;
    draining.current = true;
    try {
      while (!signal.aborted) {
        const next = current.current.find((item) => item.status === 'waiting');
        if (!next) break;
        await run(next, signal);
      }
    } finally {
      draining.current = false;
    }
  }

  function enqueue(files: Iterable<File>, config: Partial<Config> = {}) {
    const settings = structuredClone(config);
    const added = Array.from(files, (file): WorkItem => ({
      id: ++sequence.current, name: file.name, file, config: settings, projectId: null,
      status: 'waiting', job: null, reused: false, cancelling: false, error: null, connectionLost: false,
    }));
    if (added.length === 0) return;
    commit([...current.current, ...added]);
    void drain();
  }

  function cancel(id: number) {
    const item = find(id);
    if (!item || item.cancelling || isWorkFinished(item.status)) return;
    if (item.status === 'waiting') {
      update(id, { status: 'cancelled' });
      return;
    }
    update(id, { cancelling: true, error: null });
    if (item.job) void cancelJob(id, item.job.id);
  }

  function retry(id: number) {
    const item = find(id);
    if (item?.status !== 'failed' && item?.status !== 'cancelled') return;
    const next: WorkItem = {
      ...item, status: 'waiting', job: null, cancelling: false, error: null, connectionLost: false,
    };
    commit([...current.current.filter((entry) => entry.id !== id), next]);
    void drain();
  }

  return { items, pendingCount: items.filter((item) => !isWorkFinished(item.status)).length, enqueue, cancel, retry };
}

export type WorkQueueState = ReturnType<typeof useWorkQueue>;
