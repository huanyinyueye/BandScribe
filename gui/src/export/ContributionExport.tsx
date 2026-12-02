import { useEffect, useRef, useState } from 'react';
import type { ReviewVersion } from '../review/reviewApi';

export function ContributionExport({ projectId, version, disabled = false }: {
  projectId: string;
  version: ReviewVersion | null;
  disabled?: boolean;
}) {
  const [consent, setConsent] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const [downloadStarted, setDownloadStarted] = useState(false);
  const pending = useRef<AbortController | null>(null);

  useEffect(() => () => pending.current?.abort(), []);

  async function download() {
    if (!consent || disabled || !version?.revision || pending.current) return;
    const controller = new AbortController();
    pending.current = controller;
    setBusy(true);
    setError('');
    setDownloadStarted(false);
    try {
      const response = await fetch(`/api/projects/${encodeURIComponent(projectId)}/contribution`, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({
          consent: true,
          consent_scope: 'audio_score_model_improvement',
          base_score_sha256: version.score_hash,
          correction_revision: version.revision,
        }),
        signal: controller.signal,
      });
      if (!response.ok) {
        const body = await response.json().catch(() => null);
        throw new Error(typeof body?.detail === 'string' ? body.detail : '無法建立貢獻包，請重試。');
      }
      if (response.headers.get('Content-Type') !== 'application/zip') {
        throw new Error('未收到貢獻包，請重試。');
      }
      const url = URL.createObjectURL(await response.blob());
      const link = document.createElement('a');
      link.href = url;
      link.download = `bandscribe-contribution-${projectId}.zip`;
      document.body.append(link);
      link.click();
      link.remove();
      window.setTimeout(() => URL.revokeObjectURL(url), 60_000);
      setConsent(false);
      setDownloadStarted(true);
    } catch (failure) {
      if (!controller.signal.aborted) {
        setError(failure instanceof Error ? failure.message : '無法建立貢獻包，請重試。');
      }
    } finally {
      pending.current = null;
      if (!controller.signal.aborted) setBusy(false);
    }
  }

  return (
    <details>
      <summary>貢獻包</summary>
      <p>ZIP 包含完整的原始錄音、所有軌道的 Guitar Pro 修訂譜和配對資料。檔案只會下載到這台電腦，由你決定是否交給 BandScribe 維護者。</p>
      <p>
        <label>
          <input type="checkbox" checked={consent} disabled={disabled || busy}
            onChange={(event) => setConsent(event.target.checked)} />
          {' '}我有權分享這首錄音與修訂譜。如果我交出這份資料，同意 BandScribe 維護者用它評估及改善轉譜模型。
        </label>
      </p>
      <button type="button" className="btn" disabled={!consent || disabled || busy} onClick={() => void download()}>
        {busy ? '打包中…' : '下載貢獻包 ZIP'}
      </button>
      {error && <p className="msg bad" role="alert">{error}</p>}
      {downloadStarted && <p role="status">已開始下載 ZIP。</p>}
    </details>
  );
}
