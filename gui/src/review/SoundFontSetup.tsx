import { useEffect, useRef, useState } from 'react';
import { I } from '../shared/icons';
import { SoundFontStatus, downloadSoundFont, soundFontApi } from './soundfont';
import '../export/backingTrack.css';

type State = { state: 'loading' } | { state: 'error'; message: string } | { state: 'ready'; status: SoundFontStatus };

const mb = (bytes: number) => (bytes / 1e6).toFixed(1);

/** Playback-settings row: download the higher-quality SoundFont; onReady lets the player switch to it. */
export default function SoundFontSetup({ onReady }: { onReady?: () => void }) {
  const [view, setView] = useState<State>({ state: 'loading' });
  const controller = useRef<AbortController>();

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

  if (view.state === 'loading') return <p className="al-state" role="status">正在檢查音色庫…</p>;
  if (view.state === 'error') return <div className="msg bad" role="alert"><I.error />無法取得音色庫狀態：{view.message}</div>;
  const { status } = view;
  if (status.ready) {
    return <p className="bt-sf ok" title="試聽改用 GeneralUser GS 音色庫，吉他破音、貝斯與鼓組更接近真實樂器"><I.ok />已使用高品質音色庫</p>;
  }
  const percent = status.total > 0 ? Math.round((status.received / status.total) * 100) : 0;
  return (
    <div className="bt-sf">
      {status.downloading ? (
        <>
          <span className="bt-sf-row" role="status"><I.download />正在下載音色庫 {mb(status.received)} / {mb(status.total)} MB</span>
          <span className="bt-meter" role="progressbar" aria-valuemin={0} aria-valuemax={100} aria-valuenow={percent}>
            <span style={{ width: `${percent}%` }} />
          </span>
        </>
      ) : (
        <button type="button" className="btn block" onClick={() => controller.current && void follow(controller.current.signal)}
          title="首次使用時下載（約 32 MB），存在本機快取，下載後會核對檔案完整性">
          <I.download />下載高品質音色庫
        </button>
      )}
      {status.error && !status.downloading && <div className="msg bad" role="alert"><I.error />下載失敗，請檢查網路後再試一次。</div>}
    </div>
  );
}
