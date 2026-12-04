import { useRef, useState } from 'react';
import type { Config } from '../shared/api';
import { I } from '../shared/icons';
import { isWorkFinished } from './useWorkQueue';
import type { WorkQueueState } from './useWorkQueue';
import './WorkQueue.css';
import { Hint } from '../shared/Hint';
import { WavyProgress } from '../shared/Loader';
import { Key, t } from '../shared/i18n';

const STATUS_KEYS: Record<WorkQueueState['items'][number]['status'], Key> = {
  waiting: 'app.queueWaiting', uploading: 'app.queueUploading', checking: 'app.queueChecking', starting: 'app.queueStarting',
  queued: 'app.queueQueued', running: 'app.queueRunning', done: 'app.queueDone', failed: 'app.statusFailed', cancelled: 'app.statusCancelled',
};

type Props = {
  queue: WorkQueueState;
  config?: Partial<Config>;
  onOpenProject: (id: string) => void | Promise<void>;
};

export function WorkQueue({ queue, config, onOpenProject }: Props) {
  const input = useRef<HTMLInputElement>(null);
  const [opening, setOpening] = useState(false);
  const [openError, setOpenError] = useState<string | null>(null);
  const completed = queue.items.filter((item) => item.status === 'done').length;
  const unfinished = queue.items.length - completed - queue.pendingCount;

  async function open(projectId: string) {
    setOpenError(null);
    setOpening(true);
    try {
      await onOpenProject(projectId);
    } catch (error) {
      setOpenError(error instanceof Error ? error.message : String(error));
    } finally {
      setOpening(false);
    }
  }

  return (
    <section className="work-queue" aria-labelledby="work-queue-title">
      <div className="view-h work-queue-header">
        <div>
          <h1 id="work-queue-title">{t('app.pageQueue')} <Hint text={t('app.queueTip')} /></h1>
        </div>
        <input ref={input} type="file" accept=".mp3,.wav,.flac" multiple hidden aria-label={t('app.chooseAudio')}
          onChange={(event) => {
            if (event.currentTarget.files) queue.enqueue(event.currentTarget.files, config);
            event.currentTarget.value = '';
          }} />
        <button type="button" className="btn primary" onClick={() => input.current?.click()}>
          <I.plus />{t('app.addAudio')}
        </button>
      </div>
      {openError && <p className="msg bad" role="alert">{t('app.openProjectFailed', { error: openError })}</p>}
      {queue.items.length === 0 ? (
        <p className="work-queue-empty muted">{t('app.queueEmpty')}</p>
      ) : (
        <>
          <p className="work-queue-summary muted" role="status">
            {t(unfinished > 0 ? 'app.queueSummaryUnfinished' : 'app.queueSummary', { pending: queue.pendingCount, done: completed, unfinished })}
          </p>
          <ol className="work-queue-list">
            {queue.items.map((item) => {
              const finished = isWorkFinished(item.status);
              const progress = item.job ? Math.round(item.job.overall * 100) : null;
              const status = item.cancelling ? t('app.cancelling') : item.reused ? t('app.reused') : t(STATUS_KEYS[item.status]);
              return (
                <li className="work-queue-row" key={item.id}>
                  <I.song className="muted" />
                  <div className="work-queue-item">
                    <strong>{item.name}</strong>
                    <div className="work-queue-progress">
                      <span className={item.status === 'done' ? 'good' : item.status === 'failed' ? 'bad' : 'muted'}
                        aria-live="polite">{status}</span>
                      {progress !== null && (
                        <>
                          <span className="work-queue-wave"><WavyProgress value={progress / 100} label={t('app.itemProgress', { name: item.name })} /></span>
                          <span className="mono muted">{progress}%</span>
                        </>
                      )}
                    </div>
                    {!finished && !item.cancelling && item.job?.message &&
                      <p className="small muted">{item.job.message}</p>}
                    {item.connectionLost && <p className="msg warn" role="status">{t('app.reconnecting')}</p>}
                    {item.error && <p className="msg bad pre" role="alert">{item.error}</p>}
                  </div>
                  <div className="work-queue-actions">
                    {!finished && (
                      <button type="button" className="btn danger" disabled={item.cancelling}
                        aria-label={t('app.cancelItem', { name: item.name })} onClick={() => queue.cancel(item.id)}>
                        <I.stop />{t('common.cancel')}
                      </button>
                    )}
                    {(item.status === 'failed' || item.status === 'cancelled') && (
                      <button type="button" className="btn" aria-label={t('app.retryItem', { name: item.name })} onClick={() => queue.retry(item.id)}>
                        <I.refresh />{t('common.retry')}
                      </button>
                    )}
                    {item.status === 'done' && item.projectId && (
                      <button type="button" className="btn" disabled={opening} aria-label={t('app.reviewItem', { name: item.name })}
                        onClick={() => void open(item.projectId!)}>
                        <I.score />{t('app.pageScore')}
                      </button>
                    )}
                  </div>
                </li>
              );
            })}
          </ol>
        </>
      )}
    </section>
  );
}
