import { useEffect, useRef, useState } from 'react';
import { createPortal } from 'react-dom';
import { t } from '../shared/i18n';
import { I } from '../shared/icons';
import { CONSENT_ANSWERED } from '../review/sharedApi';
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

/** Asks once (and again when the consent text changes). 不同意 has the focus, so Enter or Escape declines. */
export function ConsentDialog() {
  const [status, setStatus] = useState<ContributionStatus | null>(null);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const decline = useRef<HTMLButtonElement>(null);

  useEffect(() => { contribApi.status().then(setStatus).catch(() => setStatus(null)); }, []);
  useEffect(() => { if (status?.ask) decline.current?.focus(); }, [status?.ask]);

  if (!status?.ask) return null;
  const answer = async (granted: boolean) => {
    setBusy(true);
    setError('');
    try {
      setStatus(await contribApi.consent(granted));
      window.dispatchEvent(new Event(CONSENT_ANSWERED)); // the sharing question comes next
    } catch (failure) {
      setError(failure instanceof Error ? failure.message : t('export.contribSaveFailed'));
    } finally {
      setBusy(false);
    }
  };
  return createPortal(
    <div className="dlg-scrim">
      <div className="dlg ct-dlg" role="dialog" aria-modal="true" aria-labelledby="ct-title"
        onKeyDown={(event) => { if (event.key === 'Escape') void answer(false); }}>
        <span className="dlg-ic"><I.lock size={24} /></span>
        <h2 id="ct-title">{t('export.contribConsentTitle')}</h2>
        <ConsentText />
        {error && <p className="msg bad" role="alert"><I.error />{error}</p>}
        <div className="dlg-acts">
          <button type="button" ref={decline} className="btn text" disabled={busy} onClick={() => void answer(false)}>{t('export.contribDecline')}</button>
          <button type="button" className="btn primary" disabled={busy} onClick={() => void answer(true)}>{t('export.contribAccept')}</button>
        </div>
      </div>
    </div>,
    document.body,
  );
}
