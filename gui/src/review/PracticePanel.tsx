import { useEffect, useRef, useState } from 'react';
import { I } from '../shared/icons';
import { DEFAULT_TRAINER, TUNINGS, Trainer, detectPitch, hzToMidi, midiName, trainerSpeed } from './practice';
import './practice.css';
import { WavyProgress } from '../shared/Loader';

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
};

const pct = (v: number) => `${Math.round(v * 100)}%`;

export default function PracticePanel(p: Props) {
  return (
    <div className="practice">
      <CountInSection {...p} />
      <TrainerSection {...p} />
      <TunerSection />
    </div>
  );
}

function CountInSection({ countIn, onCountIn }: Props) {
  return (
    <section className="pr-sec" aria-label="預備拍">
      <h3><I.metronome />預備拍</h3>
      <div className="pr-row">
        <label className="pr-check"><input type="checkbox" checked={countIn.on}
          onChange={(e) => onCountIn({ ...countIn, on: e.target.checked })} />播放前先數拍</label>
        <select className="tselect" aria-label="預備小節數" title="預備小節數" value={countIn.bars} disabled={!countIn.on}
          onChange={(e) => onCountIn({ ...countIn, bars: Number(e.target.value) })}>
          <option value={1}>1 小節</option>
          <option value={2}>2 小節</option>
        </select>
      </div>
    </section>
  );
}

function TrainerSection({ playing, hasRange, loop, time, speed, onSpeed, onLoop }: Props) {
  const [t, setT] = useState<Trainer>(DEFAULT_TRAINER);
  const [passes, setPasses] = useState(0);
  const lastTime = useRef(time);

  // A loop wrap shows up as the clock jumping backwards while playing.
  useEffect(() => {
    const prev = lastTime.current;
    lastTime.current = time;
    if (!t.on || !playing || !hasRange) return;
    if (time < prev - 0.25) setPasses((n) => n + 1);
  }, [time, playing, hasRange, t.on]);

  useEffect(() => {
    if (!t.on) return;
    const next = trainerSpeed(t, passes);
    if (Math.abs(next - speed) > 0.001) onSpeed(next);
  }, [passes, t]);  // eslint-disable-line react-hooks/exhaustive-deps

  const start = () => {
    setPasses(0);
    setT({ ...t, on: true });
    onLoop(true);
    onSpeed(t.start);
  };
  const stop = () => { setT({ ...t, on: false }); };
  const edit = (patch: Partial<Trainer>) => { setT({ ...t, ...patch }); setPasses(0); };
  const done = t.on && speed >= t.target - 0.001;
  const steps = Math.max(1, Math.ceil((t.target - t.start) / Math.max(0.01, t.step)));
  const progress = t.on ? Math.min(1, Math.floor(passes / Math.max(1, t.every)) / steps) : 0;

  return (
    <section className="pr-sec" aria-label="速度訓練">
      <h3><I.trainer />速度訓練</h3>
      {!hasRange && <p className="pr-hint"><I.info />先在波形或譜上拖出要練的範圍。</p>}
      <div className="pr-grid">
        <label>起始速度
          <input type="number" min={25} max={150} step={5} value={Math.round(t.start * 100)} disabled={t.on}
            onChange={(e) => edit({ start: Number(e.target.value) / 100 })} /><span>%</span></label>
        <label>目標速度
          <input type="number" min={25} max={150} step={5} value={Math.round(t.target * 100)} disabled={t.on}
            onChange={(e) => edit({ target: Number(e.target.value) / 100 })} /><span>%</span></label>
        <label>每次加快
          <input type="number" min={1} max={25} step={1} value={Math.round(t.step * 100)} disabled={t.on}
            onChange={(e) => edit({ step: Number(e.target.value) / 100 })} /><span>%</span></label>
        <label>每幾遍加速
          <input type="number" min={1} max={10} step={1} value={t.every} disabled={t.on}
            onChange={(e) => edit({ every: Number(e.target.value) })} /><span>遍</span></label>
      </div>
      {t.on && (
        <div className="pr-status" role="status">
          <div className="pr-meter"><WavyProgress value={progress} label="練習進度" /></div>
          <span className="pr-now">{done ? <I.ok /> : <I.loop />}{pct(speed)}</span>
          <span className="pr-sub">第 {passes + 1} 遍{!loop && '（循環已關閉）'}</span>
        </div>
      )}
      <div className="pr-row">
        {t.on
          ? <button className="btn" onClick={stop}><I.stop />停止訓練</button>
          : <button className="btn primary" disabled={!hasRange || t.target <= t.start} onClick={start}><I.play />開始訓練</button>}
      </div>
    </section>
  );
}

function TunerSection() {
  const [presetId, setPresetId] = useState(TUNINGS[0].id);
  const [listening, setListening] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [hz, setHz] = useState<number | null>(null);
  const stopRef = useRef<() => void>();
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
      setError(e?.name === 'NotAllowedError' ? '沒有麥克風權限。請在系統設定允許 BandScribe 使用麥克風。'
        : e?.name === 'NotFoundError' ? '找不到麥克風。' : `無法開啟麥克風：${e?.message ?? e}`);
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
    <section className="pr-sec" aria-label="調音器">
      <h3><I.tuner />調音器</h3>
      <div className="pr-row">
        <select className="tselect" aria-label="調弦" title="調弦" value={presetId} onChange={(e) => setPresetId(e.target.value)}>
          {TUNINGS.map((x) => <option key={x.id} value={x.id}>{x.name}</option>)}
        </select>
        {listening
          ? <button className="btn" onClick={stop}><I.stop />停止</button>
          : <button className="btn primary" onClick={start}><I.vocals />開始聆聽</button>}
      </div>
      {error && <div className="msg bad" role="alert"><I.error />{error}</div>}
      {listening && (
        <div className={`tuner ${inTune ? 'in' : ''}`} aria-live="polite">
          <div className="tuner-note">{target != null ? midiName(target) : '–'}</div>
          <div className="tuner-scale" aria-hidden>
            <span className="tuner-zero" />
            {cents != null && <span className="tuner-needle" style={{ left: `${50 + Math.max(-50, Math.min(50, cents))}%` }} />}
          </div>
          <div className="tuner-cents">{cents == null ? '請撥一根弦' : `${cents > 0 ? '+' : ''}${cents} 音分`}
            {hz && <small>{hz.toFixed(1)} Hz</small>}</div>
          {preset.strings.length > 0 && (
            <div className="tuner-strings">
              {[...preset.strings].reverse().map((m, i) => (
                <span key={i} className={m === target ? 'on' : ''} title={`第 ${i + 1} 弦`}>{midiName(m)}</span>
              ))}
            </div>
          )}
        </div>
      )}
    </section>
  );
}
