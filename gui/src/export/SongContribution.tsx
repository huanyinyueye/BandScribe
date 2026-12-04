import { useCallback, useEffect, useState } from 'react';
import { t } from '../shared/i18n';
import { I } from '../shared/icons';
import { ConsentText } from './ContributionConsent';
import { trackList } from './ContributionSettings';
import { contribApi, kb, type ContributionPreview, type ContributionStatus } from './contributionApi';
import './contribution.css';

/** The review panel's 貢獻 card: this song's share state, what would be sent, and send now. */
export function SongContribution({ projectId, revision, disabled = false }: {
  projectId: string;
  revision: number;
  disabled?: boolean;
}) {
  const [status, setStatus] = useState<ContributionStatus | null>(null);
  const [preview, setPreview] = useState<ContributionPreview | null>(null);
  const [previewError, setPreviewError] = useState('');
  const [error, setError] = useState('');
  const [busy, setBusy] = useState(false);
  const [showJson, setShowJson] = useState(false);

  useEffect(() => { contribApi.status().then(setStatus).catch((failure) => setError(String(failure?.message ?? failure))); }, []);
  useEffect(() => {
    if (!revision) return;
    const controller = new AbortController();
    setPreviewError('');
    contribApi.preview(projectId, controller.signal).then(setPreview).catch((failure) => {
      if (!controller.signal.aborted) { setPreview(null); setPreviewError(failure instanceof Error ? failure.message : String(failure)); }
    });
    return () => controller.abort();
  }, [projectId, revision]);

  const run = useCallback(async (task: () => Promise<ContributionStatus>) => {
    setBusy(true);
    setError('');
    try { setStatus(await task()); } catch (failure) {
      setError(failure instanceof Error ? failure.message : t('export.contribFailed'));
    } finally { setBusy(false); }
  }, []);

  if (!status) return error ? <p className="msg bad" role="alert"><I.error />{error}</p> : null;
  const granted = status.consent === 'granted' && !status.ask;
  const excluded = status.opt_out.includes(projectId);
  const record = status.records.find((item) => item.project === projectId);

  return (
    <div className="ct-song">
      {!granted ? (
        <>
          <p className="msg"><I.lock />{t('export.contribSongNotConsented')}</p>
          <details className="ct-what"><summary>{t('export.contribWhat')}</summary><ConsentText /></details>
          <button type="button" className="btn primary" disabled={busy} onClick={() => void run(() => contribApi.consent(true))}>
            {t('export.contribAccept')}</button>
        </>
      ) : (
        <button type="button" role="switch" aria-checked={!excluded} className="show-row ct-switch" disabled={busy}
          onClick={() => void run(() => contribApi.optOut(projectId, !excluded))}>
          <span>{t('export.contribSongSwitch')}</span><span className={`sw ${excluded ? '' : 'on'}`} aria-hidden />
        </button>
      )}

      {!revision ? <p className="msg"><I.info />{t('export.contribSongNoEdits')}</p>
        : previewError ? <p className="msg"><I.info />{previewError}</p>
        : preview && (
          <div className="ct-preview">
            <p className="msg"><I.eye />{t('export.contribSongPreview', { bars: preview.summary.bars_changed, tracks: trackList(preview.summary.tracks),
              features: preview.summary.feature_bars, size: kb(preview.summary.sealed_bytes) })}</p>
            <button type="button" className="btn link" onClick={() => setShowJson(!showJson)}>{showJson ? t('export.contribHideContent') : t('export.contribShowContent')}</button>
            {showJson && <pre className="ct-json">{JSON.stringify(preview.bundle, null, 1)}</pre>}
          </div>
        )}

      {record && (
        <p className="msg"><I.ok />{t('export.contribSongRecord', { revision: record.revision, state: record.status === 'sent' ? t('export.contribSongSent', { size: kb(record.sealed_bytes) })
          : record.status === 'queued' ? t(status.server_ready ? 'export.contribSongQueued' : 'export.contribSongQueuedNoServer')
          : record.status === 'rejected' ? t('export.contribSongRejected', { error: record.error ?? '' }) : t('export.contribSongDeletePending') })}</p>
      )}
      {granted && !excluded && Boolean(revision) && (
        <button type="button" className="btn" disabled={busy || disabled || !preview}
          onClick={() => void run(async () => (await contribApi.contribute(projectId)).status)}>
          <I.upload />{busy ? t('export.contribSending') : t('export.contribSend')}</button>
      )}
      {disabled && <p className="msg"><I.info />{t('export.contribWaitSave')}</p>}
      {error && <p className="msg bad" role="alert"><I.error />{error}</p>}
    </div>
  );
}
