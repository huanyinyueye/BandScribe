import { useEffect, useRef, useState } from 'react';
import { createPortal } from 'react-dom';
import { t } from '../shared/i18n';
import { I } from '../shared/icons';
import { SHARE_CONSENT_CHANGED, ShareConsentText } from '../review/SharedConsent';
import { sharedApi, type SharedStatus } from '../review/sharedApi';
import { contribApi, type ContributionStatus } from './contributionApi';
import './contribution.css';

/** The consent text, shown on first launch and in 設定. Bump ConsentVersion in internal/contrib when it changes. */
export function ConsentText() {
  return (
    <div className="ct-text">
      <p>{t('export.contribConsentWhat')}</p>
      <p>{t('export.contribConsentNever')}</p>
      <p>{t('export.contribConsentCrypto')}</p>
      <p>{t('export.contribConsentControl')}</p>
    </div>
  );
}

/**
 * The one launch question for both ways of sharing corrections: model contributions and shared
 * corrections, each a checkbox (both ticked by default) with its own stored answer and version.
 * It shows while either answer is missing or its text changed; an answered one keeps its choice.
 * Escape or closing it answers nothing, so it asks again next launch.
 */
export function ConsentDialog() {
  const [contrib, setContrib] = useState<ContributionStatus | null>(null);
  const [shared, setShared] = useState<SharedStatus | null>(null);
  const [open, setOpen] = useState(false);
  const [contribOn, setContribOn] = useState(true);
  const [shareOn, setShareOn] = useState(true);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const confirm = useRef<HTMLButtonElement>(null);

  useEffect(() => {
    Promise.all([contribApi.status(), sharedApi.status()]).then(([c, s]) => {
      setContrib(c);
      setShared(s);
      setContribOn(c.ask || c.consent === 'granted');
      setShareOn(s.ask || s.consent === 'granted');
      setOpen(c.ask || s.ask);
    }).catch(() => setOpen(false));
  }, []);
  useEffect(() => { if (open) confirm.current?.focus(); }, [open]);

  if (!open || !contrib || !shared) return null;
  const submit = async () => {
    setBusy(true);
    setError('');
    try {
      await contribApi.consent(contribOn);
      await sharedApi.consent(shareOn);
      setOpen(false);
      window.dispatchEvent(new Event(SHARE_CONSENT_CHANGED));
    } catch (failure) {
      setError(failure instanceof Error ? failure.message : t('export.contribSaveFailed'));
    } finally {
      setBusy(false);
    }
  };
  return createPortal(
    <div className="dlg-scrim">
      <div className="dlg ct-dlg" role="dialog" aria-modal="true" aria-labelledby="ct-title"
        onKeyDown={(event) => { if (event.key === 'Escape') setOpen(false); }}>
        <span className="dlg-ic"><I.lock size={24} /></span>
        <h2 id="ct-title">{t('community.startTitle')}</h2>
        <p className="ct-lead">{t('community.startLead')}</p>
        <div className="ct-choice">
          <label className="check"><input type="checkbox" checked={contribOn} disabled={busy}
            onChange={(event) => setContribOn(event.target.checked)} /><b>{t('community.startContrib')}</b></label>
          <p>{t('community.startContribHint')}</p>
          <details className="ct-what"><summary>{t('community.startDetails')}</summary><ConsentText /></details>
        </div>
        <div className="ct-choice">
          <label className="check"><input type="checkbox" checked={shareOn} disabled={busy}
            onChange={(event) => setShareOn(event.target.checked)} /><b>{t('community.startShare')}</b></label>
          <p>{t('community.startShareHint')}</p>
          <details className="ct-what"><summary>{t('community.startDetails')}</summary><ShareConsentText /></details>
        </div>
        <p className="ct-later">{t('community.startLater')}</p>
        {error && <p className="msg bad" role="alert"><I.error />{error}</p>}
        <div className="dlg-acts">
          <button type="button" ref={confirm} className="btn primary" disabled={busy} onClick={() => void submit()}>{t('community.startConfirm')}</button>
        </div>
      </div>
    </div>,
    document.body,
  );
}
