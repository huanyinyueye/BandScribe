import { useEffect, useRef, type ReactNode } from 'react';
import { createRoot } from 'react-dom/client';
import { I } from './icons';
import { t } from './i18n';

// Our own dialog and notice, in place of window.confirm and the red error bars: a card over a dimmed page,
// and a dismissible card that floats at the bottom of the page.

type ConfirmOptions = {
  title: string;
  body?: string;
  confirm: string;
  cancel?: string;
  danger?: boolean;
  icon?: ReactNode;
};

/** Asks in a dialog card; resolves true when the user confirms. Escape or a click outside cancels. */
export function askConfirm(options: ConfirmOptions): Promise<boolean> {
  return new Promise((resolve) => {
    const host = document.createElement('div');
    document.body.appendChild(host);
    const root = createRoot(host);
    const done = (value: boolean) => {
      host.classList.add('leaving');
      window.setTimeout(() => { root.unmount(); host.remove(); }, 180);
      resolve(value);
    };
    root.render(<ConfirmDialog {...options} onDone={done} />);
  });
}

function ConfirmDialog({ title, body, confirm, cancel = t('common.cancel'), danger, icon, onDone }: ConfirmOptions & { onDone: (value: boolean) => void }) {
  const primary = useRef<HTMLButtonElement>(null);
  const settled = useRef(false);
  const finish = (value: boolean) => { if (!settled.current) { settled.current = true; onDone(value); } };
  useEffect(() => {
    primary.current?.focus();
    const key = (event: KeyboardEvent) => { if (event.key === 'Escape') finish(false); };
    window.addEventListener('keydown', key);
    return () => window.removeEventListener('keydown', key);
  }, []);  // eslint-disable-line react-hooks/exhaustive-deps
  return (
    <div className="dlg-scrim" onMouseDown={(event) => { if (event.target === event.currentTarget) finish(false); }}>
      <div className="dlg" role="alertdialog" aria-modal="true" aria-labelledby="dlg-title" aria-describedby={body ? 'dlg-body' : undefined}>
        <span className={`dlg-ic ${danger ? 'danger' : ''}`}>{icon ?? (danger ? <I.warn size={24} /> : <I.info size={24} />)}</span>
        <h2 id="dlg-title">{title}</h2>
        {body && <p id="dlg-body">{body}</p>}
        <div className="dlg-acts">
          <button type="button" className="btn text" onClick={() => finish(false)}>{cancel}</button>
          <button type="button" ref={primary} className={`btn ${danger ? 'danger-fill' : 'primary'}`} onClick={() => finish(true)}>{confirm}</button>
        </div>
      </div>
    </div>
  );
}

/** A dismissible card at the bottom of the page for an error or a notice, with an optional action. */
export function Notice({ text, kind = 'error', action, onClose }: {
  text: string; kind?: 'error' | 'info'; action?: { label: string; icon?: ReactNode; run: () => void }; onClose?: () => void;
}) {
  return (
    <div className={`notice ${kind}`} role={kind === 'error' ? 'alert' : 'status'}>
      <span className="notice-ic">{kind === 'error' ? <I.warn size={20} /> : <I.info size={20} />}</span>
      <span className="notice-text">{text}</span>
      {action && <button type="button" className="btn" onClick={action.run}>{action.icon}{action.label}</button>}
      {onClose && <button type="button" className="tbtn" onClick={onClose} aria-label={t('common.close')} title={t('common.close')}><I.close size={18} /></button>}
    </div>
  );
}
