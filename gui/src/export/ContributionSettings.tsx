import { useCallback, useEffect, useState } from 'react';
import { askConfirm } from '../shared/Dialog';
import { currentLang, t, type Key } from '../shared/i18n';
import { I } from '../shared/icons';
import { ConsentText } from './ContributionConsent';
import { contribApi, kb, type ContributionRecord, type ContributionStatus } from './contributionApi';
import './contribution.css';

const STATUS_TEXT: Record<ContributionRecord['status'], Key> = {
  queued: 'export.contribStatusQueued', sent: 'export.contribStatusSent',
  rejected: 'export.contribStatusRejected', delete_pending: 'export.contribStatusDeletePending',
};

const day = (value?: string) => (value ? new Date(value).toLocaleDateString(currentLang()) : '');
/** Track ids as a list in the UI language. */
export const trackList = (tracks: string[]) => tracks.join(currentLang() === 'en' ? ', ' : '、');

/** 設定 → 資料貢獻: the consent switch, what was shared, export and delete. */
export function ContributionSettings() {
  const [status, setStatus] = useState<ContributionStatus | null>(null);
  const [error, setError] = useState('');
  const [busy, setBusy] = useState(false);

  const run = useCallback(async (task: () => Promise<ContributionStatus | void>) => {
    setBusy(true);
    setError('');
    try {
      const next = await task();
      if (next) setStatus(next);
    } catch (failure) {
      setError(failure instanceof Error ? failure.message : t('export.contribFailed'));
    } finally {
      setBusy(false);
    }
  }, []);
  useEffect(() => { void run(contribApi.status); }, [run]);

  if (!status) {
    return (
      <section className="sec ct-set">
        <div className="sec-h"><I.lock /><span className="sec-t">{t('export.contribTitle')}</span></div>
        {error ? <p className="msg bad" role="alert"><I.error />{error}</p> : <p className="msg">{t('export.contribLoading')}</p>}
      </section>
    );
  }
  const granted = status.consent === 'granted' && !status.ask;
  const toggle = () => void run(async () => {
    if (granted) {
      const sent = status.records.some((record) => record.sent);
      const next = await contribApi.consent(false);
      if (sent && await askConfirm({ title: t('export.contribAlsoDeleteTitle'), body: t('export.contribAlsoDeleteBody'),
        confirm: t('export.contribAlsoDeleteConfirm'), cancel: t('export.contribKeep'), danger: true })) {
        return contribApi.remove();
      }
      return next;
    }
    return contribApi.consent(true);
  });
  const remove = (record?: ContributionRecord) => void run(async () => {
    const ok = await askConfirm({
      title: record ? t('export.contribDeleteOneTitle', { title: record.title }) : t('export.contribDeleteAllTitle'),
      body: t('export.contribDeleteBody'),
      confirm: t('common.delete'), danger: true,
    });
    return ok ? contribApi.remove(record?.contribution_id) : undefined;
  });

  return (
    <section className="sec ct-set">
      <div className="sec-h"><I.lock /><span className="sec-t">{t('export.contribTitle')}</span></div>
      <button type="button" role="switch" aria-checked={granted} className="show-row ct-switch" disabled={busy} onClick={toggle}>
        <span>{t('export.contribSwitch')}</span><span className={`sw ${granted ? 'on' : ''}`} aria-hidden />
      </button>
      <details className="ct-what">
        <summary>{t('export.contribWhat')}</summary>
        <ConsentText />
      </details>
      <p className="msg">
        {!status.server_ready
          ? <><I.info />{t('export.contribServerOff')}</>
          : <><I.ok />{t('export.contribToday', { sent: status.uploads_today, limit: status.daily_limit, queued: status.queued, key: status.key_id })}</>}
      </p>
      {status.last_error && <p className="msg warn"><I.warn />{t('export.contribLastError', { error: status.last_error })}{status.next_attempt && t('export.contribRetryAt', { time: new Date(status.next_attempt).toLocaleTimeString(currentLang()) })}</p>}
      {status.records.length > 0 && (
        <table className="tbl ct-tbl">
          <thead><tr><th>{t('export.contribColSong')}</th><th>{t('export.contribColBars')}</th><th>{t('export.contribColSize')}</th><th>{t('export.contribColStatus')}</th><th /></tr></thead>
          <tbody>
            {status.records.map((record) => (
              <tr key={record.contribution_id}>
                <td>{record.title}<div className="dim small">{t('export.contribRowMeta', { tracks: trackList(record.tracks), revision: record.revision })}</div></td>
                <td>{record.bars_changed}</td>
                <td>{kb(record.sealed_bytes)}</td>
                <td title={record.error}>{t(STATUS_TEXT[record.status])}<div className="dim small">{day(record.sent ?? record.built)}</div></td>
                <td className="r ct-acts">
                  {record.status !== 'delete_pending' && (
                    <button type="button" className="tbtn sm" title={t('export.contribExport')} aria-label={t('export.contribExport')}
                      onClick={() => void run(() => contribApi.download(record.contribution_id))}><I.download size={14} /></button>
                  )}
                  <button type="button" className="tbtn sm" title={t('common.delete')} aria-label={t('common.delete')} disabled={busy}
                    onClick={() => remove(record)}><I.trash size={14} /></button>
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      )}
      <div className="actions ct-row">
        {status.server_ready && status.queued > 0 && (
          <button type="button" className="btn" disabled={busy} onClick={() => void run(contribApi.send)}><I.upload />{t('export.contribSendNow')}</button>
        )}
        {status.records.length > 0 && (
          <button type="button" className="btn danger" disabled={busy} onClick={() => remove()}><I.trash />{t('export.contribDeleteAll')}</button>
        )}
      </div>
      {error && <p className="msg bad" role="alert"><I.error />{error}</p>}
    </section>
  );
}
