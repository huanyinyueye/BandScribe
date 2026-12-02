import { useEffect, useState } from 'react';
import { api, json, request } from '../shared/api';
import { familyLabel } from '../shared/display';
import { I, familyIcon } from '../shared/icons';
import './backingTrack.css';

type Format = 'mp3' | 'wav';
type ExportResult = { path: string; stems: string[]; speed: number; semitones: number; format: Format };
type Stems = { state: 'loading' } | { state: 'error'; message: string } | { state: 'ready'; stems: string[] };

export const backingTrackApi = {
  stems: (id: string, signal?: AbortSignal) => request<{ stems: string[] }>(`/api/projects/${id}/practice/stems`, { signal }),
  export: (id: string, body: { omit: string[]; speed: number; semitones: number; format: Format }) =>
    request<ExportResult>(`/api/projects/${id}/practice/backing-track`, json(body)),
};

const signed = (n: number) => (n > 0 ? `+${n}` : n < 0 ? `−${-n}` : '0');

/** Export-drawer section: mix the separated stems without the chosen parts, slowed down and transposed. */
export default function BackingTrackExport({ projectId, disabled = false }: { projectId: string; disabled?: boolean }) {
  const [stems, setStems] = useState<Stems>({ state: 'loading' });
  const [omit, setOmit] = useState<string[]>([]);
  const [speed, setSpeed] = useState(100);
  const [semitones, setSemitones] = useState(0);
  const [format, setFormat] = useState<Format>('mp3');
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string>();

  useEffect(() => {
    const controller = new AbortController();
    setStems({ state: 'loading' });
    setOmit([]);
    backingTrackApi.stems(projectId, controller.signal).then(
      ({ stems }) => {
        setStems({ state: 'ready', stems });
        setOmit(stems.includes('guitar') ? ['guitar'] : []);
      },
      (failure) => {
        if (!controller.signal.aborted) setStems({ state: 'error', message: failure instanceof Error ? failure.message : String(failure) });
      });
    return () => controller.abort();
  }, [projectId]);

  const toggle = (stem: string) =>
    setOmit((current) => (current.includes(stem) ? current.filter((s) => s !== stem) : [...current, stem]));

  async function exportTrack() {
    setBusy(true);
    setError(undefined);
    try {
      const result = await backingTrackApi.export(projectId, { omit, speed: speed / 100, semitones, format });
      const link = document.createElement('a');
      link.href = api.fileUrl(projectId, result.path);
      link.download = result.path.split('/').pop() ?? `backing.${format}`;
      link.click();
    } catch (failure) {
      setError(failure instanceof Error ? failure.message : String(failure));
    } finally {
      setBusy(false);
    }
  }

  if (stems.state === 'loading') return <section className="bt" aria-busy="true"><p className="al-state" role="status">正在讀取分軌…</p></section>;
  if (stems.state === 'error') return <section className="bt"><div className="msg bad" role="alert"><I.error />{stems.message}</div></section>;
  if (stems.stems.length === 0) return <section className="bt"><p className="al-state">完成轉譜後才能匯出練習伴奏。</p></section>;

  const kept = stems.stems.filter((stem) => !omit.includes(stem));
  const locked = disabled || busy;
  return (
    <section className="bt" aria-label="練習伴奏">
      <h3 className="bt-title"><I.headphones />練習伴奏</h3>
      <div className="bt-stems" role="group" aria-label="伴奏裡要保留的分軌">
        {stems.stems.map((stem) => {
          const on = !omit.includes(stem);
          const name = familyLabel(stem);
          return (
            <button key={stem} type="button" className={`tbtn bt-stem${on ? ' on' : ''}`} aria-pressed={on} disabled={locked}
              title={on ? `保留${name}（按一下移除）` : `已移除${name}（按一下保留）`} aria-label={name} onClick={() => toggle(stem)}>
              {familyIcon(stem)}
            </button>
          );
        })}
      </div>
      <label className="bt-field" title="放慢但不改變音高">
        <span className="bt-label"><I.metronome />速度</span>
        <input type="range" min={50} max={100} step={5} value={speed} disabled={locked}
          onChange={(event) => setSpeed(Number(event.target.value))} />
        <output className="bt-value">{speed}%</output>
      </label>
      <div className="bt-field" title="以半音為單位移調，速度不變">
        <span className="bt-label"><I.note />移調</span>
        <span className="bt-stepper">
          <button type="button" className="tbtn sm" title="降半音" aria-label="降半音" disabled={locked || semitones <= -12}
            onClick={() => setSemitones((v) => v - 1)}><I.minus /></button>
          <output className="bt-value" aria-label="移調半音數">{signed(semitones)}</output>
          <button type="button" className="tbtn sm" title="升半音" aria-label="升半音" disabled={locked || semitones >= 12}
            onClick={() => setSemitones((v) => v + 1)}><I.plus /></button>
        </span>
      </div>
      <label className="bt-field">
        <span className="bt-label"><I.file />格式</span>
        <select className="tselect" value={format} disabled={locked} onChange={(event) => setFormat(event.target.value as Format)}>
          <option value="mp3">MP3</option>
          <option value="wav">WAV（無損）</option>
        </select>
      </label>
      <button type="button" className="btn primary block" disabled={locked || kept.length === 0} onClick={() => void exportTrack()}
        title={kept.length === 0 ? '至少要保留一個分軌' : `混合 ${kept.map(familyLabel).join('、')}`}>
        <I.download />{busy ? '正在產生伴奏…' : '下載練習伴奏'}
      </button>
      {busy && <span className="al-state" role="status">正在混音、變速與移調，整首歌約需數秒。</span>}
      {error && <div className="msg bad" role="alert"><I.error />{error}</div>}
    </section>
  );
}
