import { useEffect, useRef, useState } from 'react';
import { api, Config, Project, Waveform } from '../shared/api';
import { familyLabel, fmtTime } from '../shared/display';
import { familyIcon, I } from '../shared/icons';
import { Hint } from '../shared/Hint';

const ORDER = ['vocals', 'guitar', 'piano', 'other', 'bass', 'drums'];

// Confidence colour: low = orange, high = green; inactive windows are neutral.
function heatColor(v: number, active: boolean): string {
  if (!active) return 'var(--line)';
  const hue = 30 + 110 * Math.max(0, Math.min(1, v));
  return `hsl(${hue} 70% 45%)`;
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

  return (
    <>
      <div className="view-h"><h1>分軌</h1></div>
      <section className="sec">
        <div className="player">
          <button className="tbtn play" onClick={toggle} aria-label={playing ? '暫停' : '播放'} title={playing ? '暫停' : '播放'}>
            {playing ? <I.pause /> : <I.play />}
          </button>
          <span className="pl-time mono">{fmtTime(time)}</span>
          <input className="pl-range" type="range" min={0} max={duration} step={0.1} value={time}
            aria-label="播放位置" onChange={(e) => seek(Number(e.target.value))} />
          <span className="pl-time mono dim">{fmtTime(duration)}</span>
        </div>
        {anyConfidence ? <div className="legends">
          <span className="legend"><i style={{ background: heatColor(1, true) }} />兩個分離模型一致</span>
          <span className="legend"><i style={{ background: heatColor(0, true) }} />不一致，該段音符信心降低</span>
          <span className="legend"><i style={{ background: 'var(--line)' }} />無聲</span>
          <span className="dim">點色帶跳到該位置</span>
        </div> : <Hint text="這次只用一個分離模型，沒有信心色帶。高精度模式會再用一個模型比對人聲、鼓與貝斯。" />}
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
                    {s.activity ? (s.activity.present ? `有訊號 · ${s.activity.relative_db} dB` : '幾乎無聲，未轉譜') : ''}
                  </div>
                  {s.model_id.startsWith('ensemble:') && <div className="small dim">雙模型合成</div>}
                </div>
              </div>
              <div>
                <div className="row">
                  <button type="button" className={`tbtn solo ${solo === n ? 'on' : ''}`} aria-pressed={solo === n}
                    title={solo === n ? `取消獨奏：${familyLabel(n)}` : `獨奏：${familyLabel(n)}`} aria-label={`獨奏 ${familyLabel(n)}`}
                    onClick={() => setSolo(solo === n ? null : n)}><I.headphones size={16} /></button>
                  <button type="button" className={`tbtn mute ${muted[n] ? 'on' : ''}`} aria-pressed={!!muted[n]}
                    title={muted[n] ? `取消靜音：${familyLabel(n)}` : `靜音：${familyLabel(n)}`} aria-label={`靜音 ${familyLabel(n)}`}
                    onClick={() => setMuted({ ...muted, [n]: !muted[n] })}>{muted[n] ? <I.mute size={16} /> : <I.speaker size={16} />}</button>
                  <button type="button" className={`tbtn skip ${absent ? 'on' : ''}`} aria-pressed={absent} disabled={overrideBusy}
                    title={absent ? `這軌會轉譜成${familyLabel(n)}（按一下恢復）` : `這軌其實不是${familyLabel(n)}：不要轉譜`}
                    aria-label={`不要轉譜 ${familyLabel(n)}`}
                    onClick={() => void onOverride(n, absent ? null : 'absent')}><I.ban size={16} /></button>
                </div>
                {conf ? (
                  <div className="heat" role="img" aria-label={`${familyLabel(n)}信心熱圖`}
                    onClick={(e) => {
                      const r = e.currentTarget.getBoundingClientRect();
                      seek(((e.clientX - r.left) / r.width) * duration);
                    }}>
                    {conf.values.map((v, i) => (
                      <i key={i} style={{ background: heatColor(v, conf.active[i]) }}
                        title={`${fmtTime(i * conf.window)}：${conf.active[i] ? `信心 ${v.toFixed(2)}` : '無聲'}`} />
                    ))}
                  </div>
                ) : anyConfidence ? <Hint text="這軌只有一個分離模型，沒有信心色帶。" /> : null}
                <audio ref={(el) => { audios.current[n] = el; }} preload="auto"
                  src={api.fileUrl(project.meta.id, `run/stems/${n}.wav`)} />
              </div>
            </div>
          );
        })}
      </section>
      <div className="actions">
        <button className="btn primary" disabled={!dirty || running} onClick={onRerun}>
          <I.refresh />套用修正並重跑後段流程
        </button>
        <Hint text={dirty ? '分離結果沿用快取，只重跑轉譜之後的步驟。' : '先在上方標出不要轉譜的分軌（禁止圖示），再重跑。'} />
      </div>
    </>
  );
}
