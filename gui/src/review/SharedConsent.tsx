import { useCallback, useEffect, useRef, useState } from 'react';
import { createPortal } from 'react-dom';
import { contribApi } from '../export/contributionApi';
import { askConfirm } from '../shared/Dialog';
import { currentLang, t, type Key } from '../shared/i18n';
import { I } from '../shared/icons';
import { CONSENT_ANSWERED, sharedApi, type SharedRecord, type SharedStatus } from './sharedApi';
import '../export/contribution.css';
import './shared.css';

const OPEN = 'bs-share-consent-open';
/** Fired after the sharing answer changes, so open reviews look again. */
export const SHARE_CONSENT_CHANGED = 'bs-share-consent-changed';
/** Shows the sharing question now (the review's "turn on" button). */
export const openShareConsent = () => window.dispatchEvent(new Event(OPEN));

/** The consent text. Bump shared.ConsentVersion in internal/shared when it changes. */
export function ShareConsentText() {
  return (
    <div className="ct-text">
      <p>{t('community.consentWhat')}</p>
      <p>{t('community.consentFingerprint')}</p>
      <p>{t('community.consentNever')}</p>
      <p>{t('community.consentControl')}</p>
    </div>
  );
}

/** Asks once on launch (after the contribution question) and again when the text changes; 不同意 has the focus. */
export function ShareConsentDialog() {
  const [status, setStatus] = useState<SharedStatus | null>(null);
  const [contribPending, setContribPending] = useState(true);
  const [forced, setForced] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const decline = useRef<HTMLButtonElement>(null);

  const check = useCallback(() => {
    sharedApi.status().then(setStatus).catch(() => setStatus(null));
    contribApi.status().then((contrib) => setContribPending(contrib.ask)).catch(() => setContribPending(false));
  }, []);
  useEffect(() => {
    check();
    const open = () => { setForced(true); check(); };
    window.addEventListener(CONSENT_ANSWERED, check);
    window.addEventListener(OPEN, open);
    return () => { window.removeEventListener(CONSENT_ANSWERED, check); window.removeEventListener(OPEN, open); };
  }, [check]);
  const show = !!status && (forced || (status.ask && !contribPending));
  useEffect(() => { if (show) decline.current?.focus(); }, [show]);

  if (!show) return null;
  const answer = async (granted: boolean) => {
    setBusy(true);
    setError('');
    try {
      setStatus(await sharedApi.consent(granted));
      setForced(false);
      window.dispatchEvent(new Event(SHARE_CONSENT_CHANGED));
    } catch (failure) {
      setError(failure instanceof Error ? failure.message : t('community.failed'));
    } finally {
      setBusy(false);
    }
  };
  return createPortal(
    <div className="dlg-scrim">
      <div className="dlg ct-dlg" role="dialog" aria-modal="true" aria-labelledby="sh-title"
        onKeyDown={(event) => { if (event.key === 'Escape') void answer(false); }}>
        <span className="dlg-ic"><I.people size={24} /></span>
        <h2 id="sh-title">{t('community.consentTitle')}</h2>
        <ShareConsentText />
        {error && <p className="msg bad" role="alert"><I.error />{error}</p>}
        <div className="dlg-acts">
          <button type="button" ref={decline} className="btn text" disabled={busy} onClick={() => void answer(false)}>{t('community.decline')}</button>
          <button type="button" className="btn primary" disabled={busy} onClick={() => void answer(true)}>{t('community.accept')}</button>
        </div>
      </div>
    </div>,
    document.body,
  );
}

const STATUS_TEXT: Record<SharedRecord['status'], Key> = { sent: 'community.statusSent', delete_pending: 'community.statusDeletePending' };
const day = (value?: string) => (value ? new Date(value).toLocaleDateString(currentLang()) : '');

/** 設定 → 共享修正: the switch, what was shared, delete. */
export function SharedSettings() {
  const [status, setStatus] = useState<SharedStatus | null>(null);
  const [error, setError] = useState('');
  const [busy, setBusy] = useState(false);

  const run = useCallback(async (task: () => Promise<SharedStatus | void>) => {
    setBusy(true);
    setError('');
    try {
      const next = await task();
      if (next) setStatus(next);
    } catch (failure) {
      setError(failure instanceof Error ? failure.message : t('community.failed'));
    } finally {
      setBusy(false);
    }
  }, []);
  useEffect(() => {
    void run(sharedApi.status);
    const reload = () => void run(sharedApi.status);
    window.addEventListener(SHARE_CONSENT_CHANGED, reload);
    return () => window.removeEventListener(SHARE_CONSENT_CHANGED, reload);
  }, [run]);

  if (!status) {
    return (
      <section className="sec ct-set">
        <div className="sec-h"><I.people /><span className="sec-t">{t('community.title')}</span></div>
        {error ? <p className="msg bad" role="alert"><I.error />{error}</p> : <p className="msg">{t('community.loading')}</p>}
      </section>
    );
  }
  const granted = status.consent === 'granted' && !status.ask;
  const changed = <T,>(value: T) => { window.dispatchEvent(new Event(SHARE_CONSENT_CHANGED)); return value; };
  const toggle = () => void run(async () => {
    if (!granted) return changed(await sharedApi.consent(true));
    const next = await sharedApi.consent(false);
    if (next.records.length && await askConfirm({ title: t('community.alsoDeleteTitle'), body: t('community.alsoDeleteBody'),
      confirm: t('community.alsoDeleteConfirm'), cancel: t('community.keep'), danger: true })) {
      return changed(await sharedApi.remove());
    }
    return changed(next);
  });
  const remove = (record?: SharedRecord) => void run(async () => {
    const ok = await askConfirm({
      title: record ? t('community.deleteOneTitle', { title: record.title }) : t('community.deleteAllTitle'),
      body: t('community.deleteBody'), confirm: t('common.delete'), danger: true,
    });
    return ok ? changed(await sharedApi.remove(record?.project)) : undefined;
  });

  return (
    <section className="sec ct-set">
      <div className="sec-h"><I.people /><span className="sec-t">{t('community.title')}</span></div>
      <button type="button" role="switch" aria-checked={granted} className="show-row ct-switch" disabled={busy} onClick={toggle}>
        <span>{t('community.switch')}</span><span className={`sw ${granted ? 'on' : ''}`} aria-hidden />
      </button>
      <details className="ct-what">
        <summary>{t('community.what')}</summary>
        <ShareConsentText />
      </details>
      {granted && <p className="msg"><I.info />{status.records.length ? t('community.songsShared', { count: status.records.length }) : t('community.nothingShared')}</p>}
      {status.last_error && <p className="msg warn"><I.warn />{t('community.lastError', { error: status.last_error })}</p>}
      {status.records.length > 0 && (
        <table className="tbl ct-tbl">
          <tbody>
            {status.records.map((record) => (
              <tr key={record.project}>
                <td>{record.title}<div className="dim small">{t('community.rowMeta', { segments: record.segments, revision: record.revision })}</div></td>
                <td title={record.error}>{t(STATUS_TEXT[record.status])}<div className="dim small">{day(record.sent)}</div></td>
                <td className="r ct-acts">
                  <button type="button" className="tbtn sm" title={t('common.delete')} aria-label={t('common.delete')} disabled={busy}
                    onClick={() => remove(record)}><I.trash size={14} /></button>
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      )}
      {status.records.length > 0 && (
        <div className="actions ct-row">
          <button type="button" className="btn danger" disabled={busy} onClick={() => remove()}><I.trash />{t('community.deleteAll')}</button>
        </div>
      )}
      {error && <p className="msg bad" role="alert"><I.error />{error}</p>}
    </section>
  );
}
