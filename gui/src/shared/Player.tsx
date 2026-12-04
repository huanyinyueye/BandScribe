import { useEffect, useRef, useState } from 'react';
import { Waveform } from './api';
import { fmtTime } from './display';
import { I } from './icons';
import { drawWave } from './wave';
import { t } from './i18n';

export function Player({ src, wave }: { src: string; wave: Waveform }) {
  const audio = useRef<HTMLAudioElement>(null);
  const box = useRef<HTMLDivElement>(null);
  const canvas = useRef<HTMLCanvasElement>(null);
  const [playing, setPlaying] = useState(false);
  const [time, setTime] = useState(0);
  const [width, setWidth] = useState(0);
  const dragging = useRef(false);
  const duration = wave.duration;

  useEffect(() => {
    const el = box.current;
    if (!el) return;
    const ro = new ResizeObserver(() => setWidth(el.clientWidth));
    ro.observe(el);
    return () => ro.disconnect();
  }, []);

  useEffect(() => {
    if (!playing) return;
    let raf = 0;
    const step = () => { if (audio.current) setTime(audio.current.currentTime); raf = requestAnimationFrame(step); };
    raf = requestAnimationFrame(step);
    return () => cancelAnimationFrame(raf);
  }, [playing]);

  useEffect(() => {
    const c = canvas.current;
    if (!c || !width) return;
    const dpr = window.devicePixelRatio || 1;
    c.width = width * dpr;
    c.height = c.clientHeight * dpr;
    const g = c.getContext('2d')!;
    const css = getComputedStyle(c);
    const W = c.width, H = c.height, split = (time / Math.max(duration, 1e-6)) * W;
    g.clearRect(0, 0, W, H);
    drawWave(g, wave, 0, 2 * dpr, W, H - 4 * dpr, css.getPropertyValue('--wave').trim() || '#8a95a8');
    g.save();
    g.beginPath(); g.rect(0, 0, split, H); g.clip();
    drawWave(g, wave, 0, 2 * dpr, W, H - 4 * dpr, css.getPropertyValue('--accent').trim() || '#1f5fd1');
    g.restore();
  }, [wave, width, time, duration]);

  const seek = (t: number) => {
    const v = Math.max(0, Math.min(duration, t));
    if (audio.current) audio.current.currentTime = v;
    setTime(v);
  };
  const timeAt = (x: number) => {
    const r = box.current!.getBoundingClientRect();
    return (Math.max(0, Math.min(1, (x - r.left) / r.width))) * duration;
  };
  const toggle = () => { const el = audio.current; if (!el) return; if (el.paused) void el.play(); else el.pause(); };

  return (
    <div className="player">
      <button className="tbtn play" onClick={toggle} aria-label={playing ? t('shared.pause') : t('shared.play')} title={playing ? t('shared.pause') : t('shared.play')}>
        {playing ? <I.pause /> : <I.play />}
      </button>
      <span className="pl-time mono">{fmtTime(time)}</span>
      <div className="pl-wave" ref={box} role="slider" tabIndex={0} aria-label={t('shared.playPosition')}
        aria-valuemin={0} aria-valuemax={Math.round(duration)} aria-valuenow={Math.round(time)} aria-valuetext={fmtTime(time)}
        onKeyDown={(e) => {
          if (e.key === 'ArrowRight') { e.preventDefault(); seek(time + 5); }
          else if (e.key === 'ArrowLeft') { e.preventDefault(); seek(time - 5); }
          else if (e.key === ' ') { e.preventDefault(); toggle(); }
        }}
        onPointerDown={(e) => { e.currentTarget.setPointerCapture(e.pointerId); dragging.current = true; seek(timeAt(e.clientX)); }}
        onPointerMove={(e) => { if (dragging.current) seek(timeAt(e.clientX)); }}
        onPointerUp={() => { dragging.current = false; }}
        onPointerCancel={() => { dragging.current = false; }}>
        <canvas ref={canvas} />
        <div className="pl-head" style={{ left: `${(time / Math.max(duration, 1e-6)) * 100}%` }} />
      </div>
      <span className="pl-time mono dim">{fmtTime(duration)}</span>
      <audio ref={audio} src={src} preload="metadata"
        onPlay={() => setPlaying(true)} onPause={() => setPlaying(false)}
        onEnded={() => setPlaying(false)} onTimeUpdate={(e) => !playing && setTime(e.currentTarget.currentTime)} />
    </div>
  );
}
