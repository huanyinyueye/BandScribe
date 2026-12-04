import { useEffect, useRef, useState } from 'react';
import { api, Config, Envelope, Project, Waveform } from '../shared/api';
import { drawWave } from '../shared/wave';
import { setShow, useShow } from '../shared/show';
import { familyLabel, fmtTime } from '../shared/display';
import { familyIcon, I } from '../shared/icons';
import { Hint } from '../shared/Hint';
import { t } from '../shared/i18n';

const ORDER = ['vocals', 'guitar', 'piano', 'other', 'bass', 'drums'];

// Confidence colour: low = orange, high = green; inactive windows are neutral.
function heatColor(v: number, active: boolean): string {
  if (!active) return 'var(--line)';
  const hue = 30 + 110 * Math.max(0, Math.min(1, v));
  return `hsl(${hue} 70% 45%)`;
}

// One stem's waveform on the shared clock: where it actually plays, and where it is silent or bleed.
function StemWave({ projectId, stem, duration, time, onSeek }: {
  projectId: string; stem: string; duration: number; time: number; onSeek: (t: number) => void;
}) {
  const box = useRef<HTMLDivElement>(null);
  const canvas = useRef<HTMLCanvasElement>(null);
  const [wave, setWave] = useState<Envelope | null>(null);
  const [failed, setFailed] = useState(false);
  const [width, setWidth] = useState(0);
  useEffect(() => {
    const abort = new AbortController();
    setWave(null); setFailed(false);
    api.envelope(projectId, stem, Math.min(200, Math.max(1, 1600 / Math.max(duration, 1))), abort.signal)
      .then(setWave).catch(() => { if (!abort.signal.aborted) setFailed(true); });
    return () => abort.abort();
  }, [projectId, stem, duration]);
  useEffect(() => {
    const el = box.current;
    if (!el) return;
    const ro = new ResizeObserver(() => setWidth(el.clientWidth));
    ro.observe(el);
    return () => ro.disconnect();
  }, []);
  useEffect(() => {
    const c = canvas.current;
    if (!c || !wave || !width) return;
    const dpr = window.devicePixelRatio || 1;
    c.width = width * dpr; c.height = c.clientHeight * dpr;
    const g = c.getContext('2d')!;
    g.clearRect(0, 0, c.width, c.height);
    // Scale by the song's length, not the stem's, so every stem shares one time axis.
    const w = c.width * Math.min(1, (wave.min.length / wave.rate) / Math.max(duration, 1e-6));
    drawWave(g, wave, 0, 2 * dpr, w, c.height - 4 * dpr, getComputedStyle(c).getPropertyValue('--muted').trim() || '#b4aec0');
  }, [wave, width, duration]);
  return (
    <div className="stem-wave" ref={box} role="slider" aria-label={t('app.stemWave', { name: familyLabel(stem) })} tabIndex={-1}
      aria-valuemin={0} aria-valuemax={Math.round(duration)} aria-valuenow={Math.round(time)}
      onClick={(e) => { const r = e.currentTarget.getBoundingClientRect(); onSeek(((e.clientX - r.left) / r.width) * duration); }}>
      <canvas ref={canvas} />
      {!wave && <span className="stem-wave-state">{failed ? t('app.waveFailed') : t('app.waveLoading')}</span>}
      <i className="stem-wave-head" style={{ left: `${(time / Math.max(duration, 1e-6)) * 100}%` }} />
    </div>
  );
}

export function StemsPage({ project, waveform, config, running, overrideBusy = false, onOverride, onRerun }: {
  project: Project; waveform: Waveform; config: Pick<Config, 'stem_overrides'>; running: boolean;
  overrideBusy?: boolean;
  onOverride: (stem: string, state: string | null) => Promise<void>; onRerun: () => void;
}) {
  const stems = project.stems?.stems ?? {};
  const names = ORDER.filter((n) => n in stems);
  const audios = useRef<Record<string, HTMLAudioElement | null>>({});
  const [playing, setPlaying] = useState(false);
  const [time, setTime] = useState(0);
  const [muted, setMuted] = useState<Record<string, boolean>>({});
  const [solo, setSolo] = useState<string | null>(null);
  const duration = waveform.duration;
  const selected = config.stem_overrides ?? {};
  const applied: Record<string, string> = project.manifest?.config?.stem_overrides ?? project.config?.stem_overrides ?? {};
  const dirty = Object.keys(selected).length !== Object.keys(applied).length ||
    Object.entries(selected).some(([stem, state]) => applied[stem] !== state);

  // Mute / solo.
  useEffect(() => {
    for (const n of names) {
      const el = audios.current[n];
      if (el) el.muted = solo ? solo !== n : !!muted[n];
    }
  }, [muted, solo, names.join(',')]);  // eslint-disable-line react-hooks/exhaustive-deps

  // Keep every stem on the same clock (the first stem is the reference).
  useEffect(() => {
    const id = window.setInterval(() => {
      const ref = audios.current[names[0]];
      if (!ref) return;
      setTime(ref.currentTime);
      for (const n of names.slice(1)) {
        const el = audios.current[n];
        if (el && Math.abs(el.currentTime - ref.currentTime) > 0.08) el.currentTime = ref.currentTime;
      }
      if (ref.ended) setPlaying(false);
    }, 200);
    return () => window.clearInterval(id);
  }, [names.join(',')]);  // eslint-disable-line react-hooks/exhaustive-deps

  const each = (fn: (el: HTMLAudioElement) => void) => names.forEach((n) => { const el = audios.current[n]; if (el) fn(el); });
  const toggle = () => {
    if (playing) each((el) => el.pause());
    else each((el) => { void el.play(); });
    setPlaying(!playing);
  };
  const seek = (t: number) => { each((el) => { el.currentTime = t; }); setTime(t); };
  const anyConfidence = names.some((n) => stems[n].confidence);
  const show = useShow();

  return (
    <>
      <div className="view-h"><h1>{t('app.pageStems')}</h1>
        <button className={`tbtn ${show.stemWaves ? 'on' : ''}`} aria-pressed={show.stemWaves}
          onClick={() => setShow('stemWaves', !show.stemWaves)} aria-label={t('shared.showStemWaves')}
          title={show.stemWaves ? t('app.hideStemWaves') : t('app.showStemWaves')}><I.wave /></button>
      </div>
      <section className="sec">
        <div className="player">
          <button className="tbtn play" onClick={toggle} aria-label={playing ? t('shared.pause') : t('shared.play')} title={playing ? t('shared.pause') : t('shared.play')}>
            {playing ? <I.pause /> : <I.play />}
          </button>
          <span className="pl-time mono">{fmtTime(time)}</span>
          <input className="pl-range" type="range" min={0} max={duration} step={0.1} value={time}
            aria-label={t('shared.playPosition')} onChange={(e) => seek(Number(e.target.value))} />
          <span className="pl-time mono dim">{fmtTime(duration)}</span>
        </div>
        {anyConfidence ? <div className="legends">
          <span className="legend" title={t('app.legendAgree')}><i style={{ background: heatColor(1, true) }} /></span>
          <span className="legend" title={t('app.legendDisagree')}><i style={{ background: heatColor(0, true) }} /></span>
          <span className="legend" title={t('app.silent')}><i style={{ background: 'var(--line)' }} /></span>
          <Hint text={t('app.confidenceTip')} />
        </div> : <Hint text={t('app.singleModelTip')} />}
      </section>
      <section className="sec">
        {names.map((n) => {
          const s = stems[n];
          const absent = config.stem_overrides?.[n] === 'absent';
          const conf = s.confidence;
          return (
            <div className="stem" key={n}>
              <div className="stem-id">
                {familyIcon(n, { size: 18 })}
                <div>
                  <div className="name">{familyLabel(n)}</div>
                  <div className="small dim">
                    {s.activity ? (s.activity.present ? t('app.stemSignal', { db: s.activity.relative_db }) : t('app.stemNearSilent')) : ''}
                  </div>
                  {s.model_id.startsWith('ensemble:') && <span className="dim" title={t('app.ensemble')}><I.layers size={13} /></span>}
                </div>
              </div>
              <div>
                <div className="row">
                  <button type="button" className={`tbtn solo ${solo === n ? 'on' : ''}`} aria-pressed={solo === n}
                    title={t(solo === n ? 'app.unsoloTip' : 'app.soloTip', { name: familyLabel(n) })} aria-label={t('app.soloLabel', { name: familyLabel(n) })}
                    onClick={() => setSolo(solo === n ? null : n)}><I.headphones size={16} /></button>
                  <button type="button" className={`tbtn mute ${muted[n] ? 'on' : ''}`} aria-pressed={!!muted[n]}
                    title={t(muted[n] ? 'app.unmuteTip' : 'app.muteTip', { name: familyLabel(n) })} aria-label={t('app.muteLabel', { name: familyLabel(n) })}
                    onClick={() => setMuted({ ...muted, [n]: !muted[n] })}>{muted[n] ? <I.mute size={16} /> : <I.speaker size={16} />}</button>
                  <button type="button" className={`tbtn skip ${absent ? 'on' : ''}`} aria-pressed={absent} disabled={overrideBusy}
                    title={t(absent ? 'app.skipOnTip' : 'app.skipOffTip', { name: familyLabel(n) })}
                    aria-label={t('app.skipLabel', { name: familyLabel(n) })}
                    onClick={() => void onOverride(n, absent ? null : 'absent')}><I.ban size={16} /></button>
                </div>
                {show.stemWaves && <StemWave projectId={project.meta.id} stem={n} duration={duration} time={time} onSeek={seek} />}
                {conf ? (
                  <div className="heat" role="img" aria-label={t('app.heatLabel', { name: familyLabel(n) })}
                    onClick={(e) => {
                      const r = e.currentTarget.getBoundingClientRect();
                      seek(((e.clientX - r.left) / r.width) * duration);
                    }}>
                    {conf.values.map((v, i) => (
                      <i key={i} style={{ background: heatColor(v, conf.active[i]) }}
                        title={conf.active[i] ? t('app.heatCell', { time: fmtTime(i * conf.window), value: v.toFixed(2) }) : t('app.heatCellSilent', { time: fmtTime(i * conf.window) })} />
                    ))}
                  </div>
                ) : anyConfidence ? <Hint text={t('app.singleStemTip')} /> : null}
                <audio ref={(el) => { audios.current[n] = el; }} preload="auto"
                  src={api.fileUrl(project.meta.id, `run/stems/${n}.wav`)} />
              </div>
            </div>
          );
        })}
      </section>
      <div className="actions">
        <button className="btn primary" disabled={!dirty || running} onClick={onRerun}>
          <I.refresh />{t('app.rerun')}
        </button>
        <Hint text={dirty ? t('app.rerunTip') : t('app.rerunHint')} />
      </div>
    </>
  );
}
