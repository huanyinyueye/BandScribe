import { useEffect, useState } from 'react';
import { api, json, request } from '../shared/api';
import { familyLabel } from '../shared/display';
import { t } from '../shared/i18n';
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

  if (stems.state === 'loading') return <section className="bt" aria-busy="true"><p className="al-state" role="status">{t('export.btLoading')}</p></section>;
  if (stems.state === 'error') return <section className="bt"><div className="msg bad" role="alert"><I.error />{stems.message}</div></section>;
  if (stems.stems.length === 0) return <section className="bt"><p className="al-state">{t('export.btNeedsTranscription')}</p></section>;

  const kept = stems.stems.filter((stem) => !omit.includes(stem));
  const locked = disabled || busy;
  return (
    <section className="bt" aria-label={t('export.btTitle')}>
      <h3 className="bt-title"><I.headphones />{t('export.btTitle')}</h3>
      <div className="bt-stems" role="group" aria-label={t('export.btStemsGroup')}>
        {stems.stems.map((stem) => {
          const on = !omit.includes(stem);
          const name = familyLabel(stem);
          return (
            <button key={stem} type="button" className={`tbtn bt-stem${on ? ' on' : ''}`} aria-pressed={on} disabled={locked}
              title={t(on ? 'export.btStemOn' : 'export.btStemOff', { name })} aria-label={name} onClick={() => toggle(stem)}>
              {familyIcon(stem)}
            </button>
          );
        })}
      </div>
      <label className="bt-field" title={t('export.btSpeedTip')}>
        <span className="bt-label"><I.metronome />{t('export.btSpeed')}</span>
        <input type="range" min={50} max={100} step={5} value={speed} disabled={locked}
          onChange={(event) => setSpeed(Number(event.target.value))} />
        <output className="bt-value">{speed}%</output>
      </label>
      <div className="bt-field" title={t('export.btTransposeTip')}>
        <span className="bt-label"><I.note />{t('export.btTranspose')}</span>
        <span className="bt-stepper">
          <button type="button" className="tbtn sm" title={t('export.btDown')} aria-label={t('export.btDown')} disabled={locked || semitones <= -12}
            onClick={() => setSemitones((v) => v - 1)}><I.minus /></button>
          <output className="bt-value" aria-label={t('export.btSemitones')}>{signed(semitones)}</output>
          <button type="button" className="tbtn sm" title={t('export.btUp')} aria-label={t('export.btUp')} disabled={locked || semitones >= 12}
            onClick={() => setSemitones((v) => v + 1)}><I.plus /></button>
        </span>
      </div>
      <label className="bt-field">
        <span className="bt-label"><I.file />{t('export.btFormat')}</span>
        <select className="tselect" value={format} disabled={locked} onChange={(event) => setFormat(event.target.value as Format)}>
          <option value="mp3">MP3</option>
          <option value="wav">{t('export.btWav')}</option>
        </select>
      </label>
      <button type="button" className="btn primary block" disabled={locked || kept.length === 0} onClick={() => void exportTrack()}
        title={kept.length === 0 ? t('export.btNeedStem') : t('export.btMix', { stems: kept.map(familyLabel).join(t('export.btListSep')) })}>
        <I.download />{busy ? t('export.btBuilding') : t('export.btDownload')}
      </button>
      {busy && <span className="al-state" role="status">{t('export.btBusyNote')}</span>}
      {error && <div className="msg bad" role="alert"><I.error />{error}</div>}
    </section>
  );
}
