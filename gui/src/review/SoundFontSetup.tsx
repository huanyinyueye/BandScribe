import { useEffect, useRef, useState } from 'react';
import { I } from '../shared/icons';
import { t } from '../shared/i18n';
import { SoundFontStatus, downloadSoundFont, soundFontApi } from './soundfont';
import '../export/backingTrack.css';

type State = { state: 'loading' } | { state: 'error'; message: string } | { state: 'ready'; status: SoundFontStatus };

const mb = (bytes: number) => (bytes / 1e6).toFixed(1);

/** Playback-settings row: download the higher-quality SoundFont; onReady lets the player switch to it. */
export default function SoundFontSetup({ onReady }: { onReady?: () => void }) {
  const [view, setView] = useState<State>({ state: 'loading' });
  const controller = useRef<AbortController | undefined>(undefined);

  useEffect(() => {
    const abort = new AbortController();
    controller.current = abort;
    soundFontApi.status(abort.signal).then((status) => {
      setView({ state: 'ready', status });
      if (status.downloading) void follow(abort.signal);
    }, (failure) => {
      if (!abort.signal.aborted) setView({ state: 'error', message: failure instanceof Error ? failure.message : String(failure) });
    });
    return () => abort.abort();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  async function follow(signal: AbortSignal) {
    try {
      const status = await downloadSoundFont((status) => setView({ state: 'ready', status }), signal);
      if (status.ready) onReady?.();
    } catch (failure) {
      if (!signal.aborted) setView({ state: 'error', message: failure instanceof Error ? failure.message : String(failure) });
    }
  }

  if (view.state === 'loading') return <p className="al-state" role="status">{t('review.sfChecking')}</p>;
  if (view.state === 'error') return <div className="msg bad" role="alert"><I.error />{t('review.sfStatusFailed', { message: view.message })}</div>;
  const { status } = view;
  if (status.ready) {
    return <p className="bt-sf ok" title={t('review.sfReadyTip')}><I.ok />{t('review.sfReady')}</p>;
  }
  const percent = status.total > 0 ? Math.round((status.received / status.total) * 100) : 0;
  return (
    <div className="bt-sf">
      {status.downloading ? (
        <>
          <span className="bt-sf-row" role="status"><I.download />{t('review.sfDownloading', { received: mb(status.received), total: mb(status.total) })}</span>
          <span className="bt-meter" role="progressbar" aria-valuemin={0} aria-valuemax={100} aria-valuenow={percent}>
            <span style={{ width: `${percent}%` }} />
          </span>
        </>
      ) : (
        <button type="button" className="btn block" onClick={() => controller.current && void follow(controller.current.signal)}
          title={t('review.sfDownloadTip')}>
          <I.download />{t('review.sfDownload')}
        </button>
      )}
      {status.error && !status.downloading && <div className="msg bad" role="alert"><I.error />{t('review.sfDownloadFailed')}</div>}
    </div>
  );
}
