import { useState } from 'react';
import { api } from '../shared/api';
import { reviewApi } from '../review/reviewApi';
import type { ReviewVersion } from '../review/reviewApi';

type Format = 'gp' | 'gp5' | 'midi' | 'musicxml';

export default function RevisionExports({ projectId, version, disabled }: {
  projectId: string;
  version: ReviewVersion;
  disabled: boolean;
}) {
  const [format, setFormat] = useState<Format>('gp');
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string>();

  async function download() {
    setBusy(true);
    setError(undefined);
    try {
      const { path } = await reviewApi.exportScore(projectId, version, format);
      const link = document.createElement('a');
      link.href = api.fileUrl(projectId, path);
      link.download = path.split('/').pop() ?? `score.${format}`;
      link.click();
    } catch (failure) {
      setError(failure instanceof Error ? failure.message : String(failure));
    } finally {
      setBusy(false);
    }
  }

  return <div className="review-actions">
    <label className="review-field">修訂譜格式
      <select value={format} disabled={busy} onChange={(event) => setFormat(event.target.value as Format)}>
        <option value="gp">Guitar Pro</option>
        <option value="gp5">Guitar Pro 5</option>
        <option value="midi">MIDI</option>
        <option value="musicxml">MusicXML</option>
      </select>
    </label>
    <button type="button" className="btn block" disabled={disabled || busy} onClick={() => void download()}>
      {busy ? '匯出中…' : '下載整份修訂譜'}
    </button>
    {error && <p role="alert" className="al-state">{error}</p>}
  </div>;
}
