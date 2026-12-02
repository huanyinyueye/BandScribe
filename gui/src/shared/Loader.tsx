import { useEffect, useRef } from 'react';

// Material 3 Expressive loading marks, drawn the same way as the native shell's (desktop/style_windows.go):
// a shape that morphs through soft burst, cookie, pentagon, pill, sunny, four-leaf and oval while it turns,
// and a progress line whose done part waves. One animation frame loop drives every mounted mark.

const SAMPLES = 96;
const SHAPES: ((t: number) => number)[] = [
  (t) => 1 + 0.13 * Math.cos(10 * t),
  (t) => 1 + 0.08 * Math.cos(9 * t),
  (t) => { const k = Math.PI / 5; const a = (((t % (2 * k)) + 2 * k) % (2 * k)) - k; return (0.86 / Math.cos(a)) * 0.93 + 0.07; },
  (t) => 1 / Math.hypot(Math.cos(t), Math.sin(t) / 0.62),
  (t) => 1 + 0.07 * Math.cos(8 * t),
  (t) => 1 + 0.12 * Math.cos(4 * t),
  (t) => 1 / Math.hypot(Math.cos(t) / 0.78, Math.sin(t)),
];
const RADII = SHAPES.map((f) => {
  const r = Array.from({ length: SAMPLES }, (_, i) => f((i / SAMPLES) * Math.PI * 2));
  const top = Math.max(...r);
  return r.map((v) => v / top);
});

/** The loader outline at time t (seconds) in a 40 × 40 box. */
export function loaderPath(t: number, radius = 17): string {
  const seg = t / 0.65, k = Math.floor(seg) % RADII.length;
  let f = Math.min(1, (seg % 1) * 1.35);
  f = f < 0.5 ? 4 * f * f * f : 1 - Math.pow(-2 * f + 2, 3) / 2;
  const a = RADII[k], b = RADII[(k + 1) % RADII.length], rot = t * 2.2 + f * 0.6;
  let d = '';
  for (let i = 0; i < SAMPLES; i++) {
    const v = a[i] + (b[i] - a[i]) * f, angle = (i / SAMPLES) * Math.PI * 2 + rot;
    d += `${i ? 'L' : 'M'}${(20 + Math.cos(angle) * v * radius).toFixed(2)} ${(20 + Math.sin(angle) * v * radius).toFixed(2)}`;
  }
  return d + 'Z';
}

type Frame = (t: number) => void;
const frames = new Set<Frame>();
let running = false;
const reduced = typeof matchMedia === 'function' && matchMedia('(prefers-reduced-motion: reduce)').matches;
function tick(now: number) {
  frames.forEach((f) => f(now / 1000));
  if (frames.size) requestAnimationFrame(tick); else running = false;
}
function useFrame(frame: Frame) {
  useEffect(() => {
    frames.add(frame);
    if (!running) { running = true; requestAnimationFrame(tick); }
    return () => { frames.delete(frame); };
  }, [frame]);
}

export function ShapeLoader({ size = 40, contained = false, label }: { size?: number; contained?: boolean; label?: string }) {
  const path = useRef<SVGPathElement>(null);
  const frame = useRef<Frame>((t) => path.current?.setAttribute('d', loaderPath(reduced ? 0.4 : t, contained ? 11 : 17))).current;
  useFrame(frame);
  return (
    <span className={`shape-loader ${contained ? 'contained' : ''}`} style={{ width: size, height: size }}
      role={label ? 'img' : undefined} aria-label={label} aria-hidden={label ? undefined : true}>
      <svg viewBox="0 0 40 40"><path ref={path} d={loaderPath(0.4, contained ? 11 : 17)} /></svg>
    </span>
  );
}

export function WavyProgress({ value, label }: { value: number; label?: string }) {
  const ind = useRef<SVGPathElement>(null), track = useRef<SVGPathElement>(null);
  const v = Math.max(0, Math.min(1, value));
  const latest = useRef(v);
  latest.current = v;
  const frame = useRef<Frame>((t) => {
    const end = 2 + 396 * latest.current, phase = reduced ? 0 : t * 4;
    let d = 'M2 6';
    for (let x = 2; x <= end; x += 3) d += ` L${x.toFixed(1)} ${(6 + Math.sin(x / 7 + phase) * 2.5).toFixed(2)}`;
    ind.current?.setAttribute('d', latest.current > 0 ? d : '');
    track.current?.setAttribute('d', end + 10 < 398 ? `M${end + 10} 6 L398 6` : '');
  }).current;
  useFrame(frame);
  return (
    <svg className="wavy" viewBox="0 0 400 12" preserveAspectRatio="none" role="progressbar" aria-label={label}
      aria-valuemin={0} aria-valuemax={100} aria-valuenow={Math.round(v * 100)}>
      <path ref={track} className="track" fill="none" strokeWidth={4} strokeLinecap="round" />
      <path ref={ind} className="ind" fill="none" strokeWidth={4} strokeLinecap="round" />
    </svg>
  );
}
