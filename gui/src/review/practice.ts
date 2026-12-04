// Practice helpers: count-in clicks, the A–B speed trainer and the pitch detector behind the tuner.
import type { Key } from '../shared/i18n';

let clickCtx: AudioContext | null = null;

/** Plays `beats` clicks `beatSec` apart (accent on the first) and resolves when the bar is over. */
export function playCountIn(beats: number, beatSec: number, signal?: AbortSignal): Promise<void> {
  clickCtx ??= new AudioContext();
  const ctx = clickCtx;
  return ctx.resume().then(() => new Promise<void>((resolve) => {
    const t0 = ctx.currentTime + 0.05;
    const nodes: OscillatorNode[] = [];
    for (let i = 0; i < beats; i++) {
      const osc = ctx.createOscillator(), gain = ctx.createGain();
      const at = t0 + i * beatSec;
      osc.frequency.value = i === 0 ? 1760 : 1175;
      gain.gain.setValueAtTime(0.0001, at);
      gain.gain.exponentialRampToValueAtTime(i === 0 ? 0.6 : 0.4, at + 0.002);
      gain.gain.exponentialRampToValueAtTime(0.0001, at + 0.06);
      osc.connect(gain).connect(ctx.destination);
      osc.start(at); osc.stop(at + 0.08);
      nodes.push(osc);
    }
    const timer = window.setTimeout(resolve, (t0 - ctx.currentTime + beats * beatSec) * 1000);
    signal?.addEventListener('abort', () => {
      window.clearTimeout(timer);
      for (const n of nodes) { try { n.stop(); } catch { /* already stopped */ } }
      resolve();
    });
  }));
}

/** Seconds per counted beat: quarter notes for x/4, the written unit otherwise. */
export function beatSeconds(bpm: number, denominator: number, speed: number): number {
  return (60 / bpm) * (4 / denominator) / Math.max(0.1, speed);
}

export type Trainer = { on: boolean; start: number; target: number; step: number; every: number };
export const DEFAULT_TRAINER: Trainer = { on: false, start: 0.6, target: 1, step: 0.05, every: 2 };

/** Speed after `passes` completed loops. */
export function trainerSpeed(t: Trainer, passes: number): number {
  const v = t.start + Math.floor(passes / Math.max(1, t.every)) * t.step;
  return Math.round(Math.min(t.target, v) * 100) / 100;
}

// ---- Tuner ----

const NAMES = ['C', 'C♯', 'D', 'D♯', 'E', 'F', 'F♯', 'G', 'G♯', 'A', 'A♯', 'B'];
export const midiName = (m: number) => `${NAMES[((m % 12) + 12) % 12]}${Math.floor(m / 12) - 1}`;
export { hzToMidi } from './onsets';

export type TuningPreset = { id: string; name: Key; strings: number[] };
export const TUNINGS: TuningPreset[] = [
  { id: 'gtr-std', name: 'editors.tuningGtrStd', strings: [40, 45, 50, 55, 59, 64] },
  { id: 'gtr-dropd', name: 'editors.tuningGtrDropD', strings: [38, 45, 50, 55, 59, 64] },
  { id: 'gtr-half', name: 'editors.tuningGtrHalf', strings: [39, 44, 49, 54, 58, 63] },
  { id: 'gtr-7', name: 'editors.tuningGtr7', strings: [35, 40, 45, 50, 55, 59, 64] },
  { id: 'bass-4', name: 'editors.tuningBass4', strings: [28, 33, 38, 43] },
  { id: 'bass-5', name: 'editors.tuningBass5', strings: [23, 28, 33, 38, 43] },
  { id: 'chromatic', name: 'editors.tuningChromatic', strings: [] },
];

export { detectPitch } from './onsets';
