import { useRef, useState } from 'react';
import type { Config } from '../shared/api';
import { I } from '../shared/icons';
import { isWorkFinished } from './useWorkQueue';
import type { WorkQueueState } from './useWorkQueue';
import './WorkQueue.css';
import { Hint } from '../shared/Hint';
import { WavyProgress } from '../shared/Loader';

const STATUS_LABEL = {
  waiting: '等待處理', uploading: '匯入音檔中', checking: '檢查既有結果中', starting: '送出轉譜工作中',
  queued: '等待轉譜', running: '轉譜中', done: '已完成', failed: '失敗', cancelled: '已取消',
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
          <h1 id="work-queue-title">批次轉譜 <Hint text="可選取多個 MP3、WAV 或 FLAC，切換頁面後會繼續依序轉譜。同一音檔已有可用樂譜時，會沿用樂譜與修訂；即使後來的重跑取消或失敗，仍可直接開啟審譜。" /></h1>
        </div>
        <input ref={input} type="file" accept=".mp3,.wav,.flac" multiple hidden aria-label="選取音檔"
          onChange={(event) => {
            if (event.currentTarget.files) queue.enqueue(event.currentTarget.files, config);
            event.currentTarget.value = '';
          }} />
        <button type="button" className="btn primary" onClick={() => input.current?.click()}>
          <I.plus />加入音檔
        </button>
      </div>
      {openError && <p className="msg bad" role="alert">無法開啟專案：{openError}</p>}
      {queue.items.length === 0 ? (
        <p className="work-queue-empty muted">還沒有音檔。加入後會自動開始處理。</p>
      ) : (
        <>
          <p className="work-queue-summary muted" role="status">
            待處理中 {queue.pendingCount} · 完成 {completed}{unfinished > 0 && ` · 未完成 ${unfinished}`}
          </p>
          <ol className="work-queue-list">
            {queue.items.map((item) => {
              const finished = isWorkFinished(item.status);
              const progress = item.job ? Math.round(item.job.overall * 100) : null;
              const status = item.cancelling ? '取消中…' : item.reused ? '沿用既有結果' : STATUS_LABEL[item.status];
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
                          <span className="work-queue-wave"><WavyProgress value={progress / 100} label={`${item.name} 的轉譜進度`} /></span>
                          <span className="mono muted">{progress}%</span>
                        </>
                      )}
                    </div>
                    {!finished && !item.cancelling && item.job?.message &&
                      <p className="small muted">{item.job.message}</p>}
                    {item.connectionLost && <p className="msg warn" role="status">暫時無法取得進度，正在重新連線。</p>}
                    {item.error && <p className="msg bad pre" role="alert">{item.error}</p>}
                  </div>
                  <div className="work-queue-actions">
                    {!finished && (
                      <button type="button" className="btn danger" disabled={item.cancelling}
                        aria-label={`取消 ${item.name}`} onClick={() => queue.cancel(item.id)}>
                        <I.stop />取消
                      </button>
                    )}
                    {(item.status === 'failed' || item.status === 'cancelled') && (
                      <button type="button" className="btn" aria-label={`重試 ${item.name}`} onClick={() => queue.retry(item.id)}>
                        <I.refresh />重試
                      </button>
                    )}
                    {item.status === 'done' && item.projectId && (
                      <button type="button" className="btn" disabled={opening} aria-label={`審譜 ${item.name}`}
                        onClick={() => void open(item.projectId!)}>
                        <I.score />審譜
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
