import { useEffect, useRef, useState } from 'react';
import { I } from '../shared/icons';
import { DEFAULT_TRAINER, TUNINGS, Trainer, detectPitch, hzToMidi, midiName, trainerSpeed } from './practice';
import './practice.css';
import { WavyProgress } from '../shared/Loader';
import { t } from '../shared/i18n';
import PlayAlong, { PlayAlongSource } from './PlayAlong';

export type CountIn = { on: boolean; bars: number };

type Props = {
  countIn: CountIn;
  onCountIn: (v: CountIn) => void;
  playing: boolean;
  hasRange: boolean;
  loop: boolean;
  time: number;
  speed: number;
  onSpeed: (v: number) => void;
  onLoop: (on: boolean) => void;
  /** Live input judging, in 進階模式 only. */
  playAlong?: PlayAlongSource;
};

const pct = (v: number) => `${Math.round(v * 100)}%`;

export default function PracticePanel(p: Props) {
  return (
    <div className="practice">
      <CountInSection {...p} />
      <TrainerSection {...p} />
      <TunerSection />
      {p.playAlong && <PlayAlong src={p.playAlong} />}
    </div>
  );
}

function CountInSection({ countIn, onCountIn }: Props) {
  return (
    <section className="pr-sec" aria-label={t('editors.practiceCountIn')}>
      <h3><I.metronome />{t('editors.practiceCountIn')}</h3>
      <div className="pr-row">
        <label className="pr-check"><input type="checkbox" checked={countIn.on}
          onChange={(e) => onCountIn({ ...countIn, on: e.target.checked })} />{t('editors.practiceCountInOn')}</label>
        <select className="tselect" aria-label={t('editors.practiceCountInBars')} title={t('editors.practiceCountInBars')} value={countIn.bars} disabled={!countIn.on}
          onChange={(e) => onCountIn({ ...countIn, bars: Number(e.target.value) })}>
          <option value={1}>{t('editors.practiceBars', { count: 1 })}</option>
          <option value={2}>{t('editors.practiceBars', { count: 2 })}</option>
        </select>
      </div>
    </section>
  );
}

function TrainerSection({ playing, hasRange, loop, time, speed, onSpeed, onLoop }: Props) {
  const [tr, setTr] = useState<Trainer>(DEFAULT_TRAINER);
  const [passes, setPasses] = useState(0);
  const lastTime = useRef(time);

  // A loop wrap shows up as the clock jumping backwards while playing.
  useEffect(() => {
    const prev = lastTime.current;
    lastTime.current = time;
    if (!tr.on || !playing || !hasRange) return;
    if (time < prev - 0.25) setPasses((n) => n + 1);
  }, [time, playing, hasRange, tr.on]);

  useEffect(() => {
    if (!tr.on) return;
    const next = trainerSpeed(tr, passes);
    if (Math.abs(next - speed) > 0.001) onSpeed(next);
  }, [passes, tr]);  // eslint-disable-line react-hooks/exhaustive-deps

  const start = () => {
    setPasses(0);
    setTr({ ...tr, on: true });
    onLoop(true);
    onSpeed(tr.start);
  };
  const stop = () => { setTr({ ...tr, on: false }); };
  const edit = (patch: Partial<Trainer>) => { setTr({ ...tr, ...patch }); setPasses(0); };
  const done = tr.on && speed >= tr.target - 0.001;
  const steps = Math.max(1, Math.ceil((tr.target - tr.start) / Math.max(0.01, tr.step)));
  const progress = tr.on ? Math.min(1, Math.floor(passes / Math.max(1, tr.every)) / steps) : 0;

  return (
    <section className="pr-sec" aria-label={t('editors.practiceTrainer')}>
      <h3><I.trainer />{t('editors.practiceTrainer')}</h3>
      {!hasRange && <p className="pr-hint"><I.info />{t('editors.practiceNeedRange')}</p>}
      <div className="pr-grid">
        <label>{t('editors.practiceStartSpeed')}
          <input type="number" min={25} max={150} step={5} value={Math.round(tr.start * 100)} disabled={tr.on}
            onChange={(e) => edit({ start: Number(e.target.value) / 100 })} /><span>%</span></label>
        <label>{t('editors.practiceTargetSpeed')}
          <input type="number" min={25} max={150} step={5} value={Math.round(tr.target * 100)} disabled={tr.on}
            onChange={(e) => edit({ target: Number(e.target.value) / 100 })} /><span>%</span></label>
        <label>{t('editors.practiceStep')}
          <input type="number" min={1} max={25} step={1} value={Math.round(tr.step * 100)} disabled={tr.on}
            onChange={(e) => edit({ step: Number(e.target.value) / 100 })} /><span>%</span></label>
        <label>{t('editors.practiceEvery')}
          <input type="number" min={1} max={10} step={1} value={tr.every} disabled={tr.on}
            onChange={(e) => edit({ every: Number(e.target.value) })} /><span>{t('editors.practicePassesUnit')}</span></label>
      </div>
      {tr.on && (
        <div className="pr-status" role="status">
          <div className="pr-meter"><WavyProgress value={progress} label={t('editors.practiceProgress')} /></div>
          <span className="pr-now">{done ? <I.ok /> : <I.loop />}{pct(speed)}</span>
          <span className="pr-sub">{t(loop ? 'editors.practicePass' : 'editors.practicePassLoopOff', { n: passes + 1 })}</span>
        </div>
      )}
      <div className="pr-row">
        {tr.on
          ? <button className="btn" onClick={stop}><I.stop />{t('editors.practiceStopTraining')}</button>
          : <button className="btn primary" disabled={!hasRange || tr.target <= tr.start} onClick={start}><I.play />{t('editors.practiceStartTraining')}</button>}
      </div>
    </section>
  );
}

function TunerSection() {
  const [presetId, setPresetId] = useState(TUNINGS[0].id);
  const [listening, setListening] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [hz, setHz] = useState<number | null>(null);
  const stopRef = useRef<(() => void) | undefined>(undefined);
  const preset = TUNINGS.find((x) => x.id === presetId) ?? TUNINGS[0];

  useEffect(() => () => stopRef.current?.(), []);

  const start = async () => {
    setError(null);
    try {
      const stream = await navigator.mediaDevices.getUserMedia({ audio: { echoCancellation: false, noiseSuppression: false, autoGainControl: false } });
      const ctx = new AudioContext();
      const src = ctx.createMediaStreamSource(stream);
      const an = ctx.createAnalyser();
      an.fftSize = 4096;
      src.connect(an);
      const buf = new Float32Array(an.fftSize);
      let raf = 0, smooth: number | null = null, lastSet = 0;
      const tick = (now: number) => {
        an.getFloatTimeDomainData(buf);
        const f = detectPitch(buf, ctx.sampleRate);
        if (f) smooth = smooth && Math.abs(hzToMidi(f) - hzToMidi(smooth)) < 0.5 ? smooth * 0.7 + f * 0.3 : f;
        if (now - lastSet > 60) { lastSet = now; setHz(f ? smooth : null); }
        raf = requestAnimationFrame(tick);
      };
      raf = requestAnimationFrame(tick);
      stopRef.current = () => { cancelAnimationFrame(raf); stream.getTracks().forEach((x) => x.stop()); void ctx.close(); };
      setListening(true);
    } catch (e: any) {
      setError(e?.name === 'NotAllowedError' ? t('editors.practiceMicDenied')
        : e?.name === 'NotFoundError' ? t('editors.practiceMicMissing') : t('editors.practiceMicFailed', { error: String(e?.message ?? e) }));
    }
  };
  const stop = () => { stopRef.current?.(); stopRef.current = undefined; setListening(false); setHz(null); };

  const midi = hz ? hzToMidi(hz) : null;
  const target = midi == null ? null : preset.strings.length
    ? preset.strings.reduce((a, b) => (Math.abs(b - midi) < Math.abs(a - midi) ? b : a))
    : Math.round(midi);
  const cents = midi != null && target != null ? Math.round((midi - target) * 100) : null;
  const inTune = cents != null && Math.abs(cents) <= 5;

  return (
    <section className="pr-sec" aria-label={t('editors.practiceTuner')}>
      <h3><I.tuner />{t('editors.practiceTuner')}</h3>
      <div className="pr-row">
        <select className="tselect" aria-label={t('editors.songTuning')} title={t('editors.songTuning')} value={presetId} onChange={(e) => setPresetId(e.target.value)}>
          {TUNINGS.map((x) => <option key={x.id} value={x.id}>{t(x.name)}</option>)}
        </select>
        {listening
          ? <button className="btn" onClick={stop}><I.stop />{t('editors.practiceStop')}</button>
          : <button className="btn primary" onClick={start}><I.vocals />{t('editors.practiceListen')}</button>}
      </div>
      {error && <div className="msg bad" role="alert"><I.error />{error}</div>}
      {listening && (
        <div className={`tuner ${inTune ? 'in' : ''}`} aria-live="polite">
          <div className="tuner-note">{target != null ? midiName(target) : '–'}</div>
          <div className="tuner-scale" aria-hidden>
            <span className="tuner-zero" />
            {cents != null && <span className="tuner-needle" style={{ left: `${50 + Math.max(-50, Math.min(50, cents))}%` }} />}
          </div>
          <div className="tuner-cents">{cents == null ? t('editors.practicePluck') : t('editors.practiceCents', { cents: `${cents > 0 ? '+' : ''}${cents}` })}
            {hz && <small>{hz.toFixed(1)} Hz</small>}</div>
          {preset.strings.length > 0 && (
            <div className="tuner-strings">
              {[...preset.strings].reverse().map((m, i) => (
                <span key={i} className={m === target ? 'on' : ''} title={t('editors.practiceStringN', { n: i + 1 })}>{midiName(m)}</span>
              ))}
            </div>
          )}
        </div>
      )}
    </section>
  );
}
