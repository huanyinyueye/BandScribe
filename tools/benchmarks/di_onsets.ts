// Onset F-measure of the play-along detector (gui/src/review/onsets.ts) on synthetic DI takes with
// known onsets, or on a WAV with an onsets file (one time in seconds per line).
// Run: node tools/benchmarks/di_onsets.ts [--write <dir>] [--wav take.wav --truth onsets.txt]
import { readFileSync, writeFileSync, mkdirSync } from 'node:fs';
import { join } from 'node:path';
import { OnsetDetector, hearAt, pitchClassesHeard } from '../../gui/src/review/onsets.ts';

const SR = 48000;

// Seeded random so takes are the same every run.
let seed = 7;
const rnd = () => ((seed = (seed * 1103515245 + 12345) & 0x7fffffff) / 0x7fffffff);

// Karplus-Strong string into a buffer: pluck at `t`, `dur` seconds, `damp` sets the decay
// (palm mutes decay fast and dark). `bright` is the pick's brightness.
function pluck(out: Float32Array, t: number, midi: number, amp: number, dur: number, damp = 0.996, bright = 0.6, vibrato = 0) {
  const f = 440 * 2 ** ((midi - 69) / 12);
  const start = Math.round(t * SR), len = Math.min(out.length - start, Math.round(dur * SR));
  const p = Math.round(SR / f), line = new Float32Array(p);
  let lp = 0;
  for (let i = 0; i < p; i++) { lp = lp + bright * ((rnd() * 2 - 1) - lp); line[i] = lp; }
  // A string at a fixed pitch, rendered a little longer than needed.
  const raw = new Float32Array(Math.ceil(len * 1.1) + 2);
  let prev = 0;
  for (let i = 0; i < raw.length; i++) {
    const idx = i % p, cur = line[idx];
    line[idx] = damp * 0.5 * (cur + prev);
    prev = cur;
    raw[i] = cur;
  }
  // Vibrato as a smooth change of playback rate (a real finger bends the pitch continuously).
  let pos = 0;
  for (let i = 0; i < len; i++) {
    const k = Math.floor(pos), fr = pos - k;
    const v = k + 1 < raw.length ? raw[k] * (1 - fr) + raw[k + 1] * fr : 0;
    const fade = i > len - 200 ? (len - i) / 200 : 1;
    out[start + i] += amp * v * fade;
    pos += vibrato ? 2 ** ((vibrato * Math.sin(2 * Math.PI * 5.5 * (i / SR)) * Math.min(1, i / SR / 0.3)) / 12) : 1;
  }
}

type Take = { name: string; audio: Float32Array; truth: number[]; pcs: number[][] };

function guitarTake(): Take {
  const seconds = 64, audio = new Float32Array(seconds * SR), truth: number[] = [], pcs: number[][] = [];
  const std = [40, 45, 50, 55, 59, 64];
  const chords = [[0, 2, 2, 1, 0, 0], [3, 2, 0, 0, 0, 3], [-1, 0, 2, 2, 2, 0], [-1, 3, 2, 0, 1, 0], [0, 2, 2, 0, 0, 0], [1, 3, 3, 2, 1, 1]];
  let t = 0.5;
  const at = (x: number, ...m: number[]) => { truth.push(x); pcs.push(m); return x; };
  for (let i = 0; i < 32; i++, t += 0.25) {
    const m = 52 + [0, 3, 5, 7, 10, 12, 7, 5][i % 8] + (i >= 16 ? 5 : 0);
    pluck(audio, at(t + (rnd() - 0.5) * 0.02, m), m, 0.15 + rnd() * 0.5, 0.3);
  }
  // 2) 16ths at 140 bpm, alternate picking a riff.
  t += 0.5;
  for (let i = 0; i < 48; i++, t += 60 / 140 / 4) {
    const m = [40, 40, 43, 40, 45, 40, 46, 45][i % 8] + 12 * (i % 16 < 8 ? 0 : 1);
    pluck(audio, at(t, m), m, 0.2 + rnd() * 0.4, 0.12, 0.99, 0.7);
  }
  // 3) Strummed open chords: downstrokes low→high, upstrokes high→low, 8–25 ms spread.
  t += 0.5;
  for (let i = 0; i < 24; i++, t += 0.5) {
    const shape = chords[Math.floor(i / 4) % chords.length], up = i % 2 === 1;
    const spread = 0.008 + rnd() * 0.017, strings = [0, 1, 2, 3, 4, 5].filter((s) => shape[s] >= 0);
    const order = up ? [...strings].reverse() : strings;
    const t0 = at(t, ...strings.map((s) => std[s] + shape[s]));
    order.forEach((s, k) => pluck(audio, t0 + (k * spread) / strings.length, std[s] + shape[s], (up ? 0.12 : 0.22) * (0.7 + rnd() * 0.3), 0.6, 0.997, 0.5));
  }
  // 4) Palm-muted chugs (dark, short) with accents.
  t += 0.5;
  for (let i = 0; i < 32; i++, t += 60 / 160 / 2) {
    const t0 = at(t, 40, 47);
    pluck(audio, t0, 40, i % 4 === 0 ? 0.45 : 0.25, 0.09, 0.95, 0.3);
    pluck(audio, t0 + 0.004, 47, i % 4 === 0 ? 0.3 : 0.15, 0.09, 0.95, 0.3);
  }
  // 5) Sustained notes with wide vibrato (no new onsets inside) and a legato pair (hammer-on).
  t += 0.5;
  for (let i = 0; i < 6; i++, t += 1.5) pluck(audio, at(t, 64 + [0, 2, 4, 7, 5, 4][i]), 64 + [0, 2, 4, 7, 5, 4][i], 0.35, 1.4, 0.998, 0.6, 0.6);
  for (let i = 0; i < 12; i++, t += 0.35) {
    pluck(audio, at(t, 57 + (i % 3) * 2), 57 + (i % 3) * 2, 0.35, 0.18, 0.996, 0.6);
    // Hammer-on: no pick noise, a quieter, darker restart a whole tone up.
    pluck(audio, at(t + 0.175, 59 + (i % 3) * 2), 59 + (i % 3) * 2, 0.18, 0.17, 0.996, 0.15);
  }
  // 6) Very soft fingerpicked arpeggio.
  t += 0.5;
  for (let i = 0; i < 24; i++, t += 0.2) { const m = [45, 52, 57, 60, 64, 60, 57, 52][i % 8]; pluck(audio, at(t, m), m, 0.06 + rnd() * 0.04, 0.4, 0.997, 0.4); }
  return finish('guitar-di', audio, truth, pcs, t);
}

function bassTake(): Take {
  const audio = new Float32Array(48 * SR), truth: number[] = [], pcs: number[][] = [];
  const at = (x: number, m: number) => { truth.push(x); pcs.push([m]); return x; };
  let t = 0.5;
  for (let i = 0; i < 64; i++, t += 60 / 120 / 2) { const m = [28, 28, 31, 33, 28, 35, 33, 31][i % 8]; pluck(audio, at(t, m), m, 0.3 + rnd() * 0.3, 0.25, 0.997, 0.4); }
  for (let i = 0; i < 64; i++, t += 60 / 150 / 4) { const m = [33, 33, 45, 33, 36, 38, 40, 31][i % 8]; pluck(audio, at(t, m), m, 0.25 + rnd() * 0.3, 0.1, 0.99, 0.5); }
  for (let i = 0; i < 16; i++, t += 0.6) pluck(audio, at(t, 26 + (i % 5)), 26 + (i % 5), 0.4, 0.58, 0.998, 0.3, 0.3);
  return finish('bass-di', audio, truth, pcs, t);
}

// Pickup hum and noise floor, then trim.
function finish(name: string, audio: Float32Array, truth: number[], pcs: number[][], end: number): Take {
  const len = Math.min(audio.length, Math.round((end + 1) * SR));
  const a = audio.subarray(0, len);
  for (let i = 0; i < len; i++) a[i] += 0.0015 * Math.sin((2 * Math.PI * 50 * i) / SR) + 0.0004 * (rnd() * 2 - 1);
  return { name, audio: a, truth, pcs };
}

// Share of notes whose pitch classes the chroma check accepts, at the true onsets, split into
// single notes and chords; and how often it accepts a note a semitone off (false accepts).
function pitchCheck(take: Take) {
  const d = new OnsetDetector(SR), res = { single: [0, 0], chord: [0, 0], wrongAccepted: [0, 0] };
  let k = 0;
  for (let i = 0; i < take.audio.length; i += 1024) {
    d.push(take.audio.subarray(i, i + 1024));
    while (k < take.truth.length && Math.round(take.truth[k] * SR) + 0.2 * SR < d.position) {
      const gap = k + 1 < take.truth.length ? take.truth[k + 1] - take.truth[k] : 0.5;
      const c = hearAt(d, Math.round(take.truth[k] * SR), gap);
      if (c) {
        const pcs = take.pcs[k], key = new Set(pcs.map((m) => m % 12)).size > 1 ? 'chord' : 'single';
        res[key][1]++;
        const ringing = k > 0 ? take.pcs[k - 1] : [];
        if (pitchClassesHeard(pcs, c, ringing)) res[key][0]++;
        else if (process.env.DEBUG_PITCH && take.name === process.env.DEBUG_PITCH) {
          const top = c.chroma!.map((v, i) => [v, i]).sort((a, b) => b[0] - a[0]).slice(0, 3).map(([v, i]) => `${i}:${v.toFixed(2)}`);
          console.log(take.truth[k].toFixed(2), pcs.map((m) => `${m}(${m % 12})`).join(','), c.midi?.toFixed(2), top.join(' '));
        }
        res.wrongAccepted[1]++;
        if (pitchClassesHeard(pcs.map((m) => m + 1), c, ringing)) res.wrongAccepted[0]++;
      }
      k++;
    }
  }
  const r = (x: number[]) => `${x[0]}/${x[1]}`;
  return { pitchSingle: r(res.single), pitchChord: r(res.chord), semitoneOffAccepted: r(res.wrongAccepted) };
}

export function detect(audio: Float32Array, sr: number, block = 128): number[] {
  const d = new OnsetDetector(sr), out: number[] = [];
  for (let i = 0; i < audio.length; i += block) for (const o of d.push(audio.subarray(i, i + block))) out.push(o.sample / sr);
  return out;
}

// mir_eval style: one-to-one within ±tol, greedy by distance.
export function fmeasure(truth: number[], est: number[], tol = 0.05) {
  const pairs: [number, number, number][] = [];
  truth.forEach((t, i) => est.forEach((e, j) => { if (Math.abs(e - t) <= tol) pairs.push([Math.abs(e - t), i, j]); }));
  pairs.sort((a, b) => a[0] - b[0]);
  const ui = new Set<number>(), uj = new Set<number>(), errs: number[] = [];
  for (const [, i, j] of pairs) if (!ui.has(i) && !uj.has(j)) { ui.add(i); uj.add(j); errs.push(est[j] - truth[i]); }
  const p = est.length ? ui.size / est.length : 0, r = truth.length ? ui.size / truth.length : 0;
  errs.sort((a, b) => a - b);
  const abs = errs.map(Math.abs).sort((a, b) => a - b);
  return { f: p + r ? (2 * p * r) / (p + r) : 0, p, r, n: truth.length, est: est.length,
    medianErrMs: errs.length ? errs[errs.length >> 1] * 1000 : NaN, p90AbsErrMs: abs.length ? abs[Math.floor(abs.length * 0.9)] * 1000 : NaN };
}

function wav16(audio: Float32Array, sr: number): Buffer {
  const b = Buffer.alloc(44 + audio.length * 2);
  b.write('RIFF', 0); b.writeUInt32LE(36 + audio.length * 2, 4); b.write('WAVEfmt ', 8);
  b.writeUInt32LE(16, 16); b.writeUInt16LE(1, 20); b.writeUInt16LE(1, 22); b.writeUInt32LE(sr, 24);
  b.writeUInt32LE(sr * 2, 28); b.writeUInt16LE(2, 32); b.writeUInt16LE(16, 34); b.write('data', 36); b.writeUInt32LE(audio.length * 2, 40);
  for (let i = 0; i < audio.length; i++) b.writeInt16LE(Math.max(-32768, Math.min(32767, Math.round(audio[i] * 32767))), 44 + i * 2);
  return b;
}

function readWav(path: string): { audio: Float32Array; sr: number } {
  const b = readFileSync(path);
  let o = 12, sr = 0, ch = 1, bits = 16, fmt = 1;
  while (o + 8 <= b.length) {
    const id = b.toString('ascii', o, o + 4), size = b.readUInt32LE(o + 4);
    if (id === 'fmt ') { fmt = b.readUInt16LE(o + 8); ch = b.readUInt16LE(o + 10); sr = b.readUInt32LE(o + 12); bits = b.readUInt16LE(o + 22); }
    if (id === 'data') {
      const bytes = bits / 8, frames = Math.floor(Math.min(size, b.length - o - 8) / (bytes * ch)), a = new Float32Array(frames);
      for (let i = 0; i < frames; i++) {
        let s = 0;
        for (let c = 0; c < ch; c++) {
          const p = o + 8 + (i * ch + c) * bytes;
          s += fmt === 3 ? b.readFloatLE(p) : bits === 16 ? b.readInt16LE(p) / 32768 : bits === 24 ? b.readIntLE(p, 3) / 8388608 : b.readInt32LE(p) / 2147483648;
        }
        a[i] = s / ch;
      }
      return { audio: a, sr };
    }
    o += 8 + size + (size & 1);
  }
  throw new Error('no data chunk');
}

const args = process.argv.slice(2), opt = (k: string) => { const i = args.indexOf(k); return i >= 0 ? args[i + 1] : undefined; };
if (opt('--wav')) {
  const { audio, sr } = readWav(opt('--wav')!);
  const truth = readFileSync(opt('--truth')!, 'utf8').split(/\s+/).filter(Boolean).map(Number);
  console.log(JSON.stringify({ wav: opt('--wav'), ...fmeasure(truth, detect(audio, sr)) }));
} else {
  const dir = opt('--write');
  for (const take of [guitarTake(), bassTake()]) {
    const r = fmeasure(take.truth, detect(take.audio, SR));
    console.log(JSON.stringify({ take: take.name, ...r, ...pitchCheck(take) }));
    if (process.env.DEBUG) {
      const est = detect(take.audio, SR);
      const extra = est.filter((e) => !take.truth.some((t) => Math.abs(t - e) <= 0.05));
      const miss = take.truth.filter((t) => !est.some((e) => Math.abs(t - e) <= 0.05));
      console.log('extra', extra.map((x) => x.toFixed(2)).join(' '));
      const big = take.truth.map((t) => { const e = est.find((x) => Math.abs(x - t) <= 0.05); return e === undefined ? null : [t, (e - t) * 1000]; })
        .filter((x): x is number[] => !!x && Math.abs(x[1]) > 5);
      console.log('err>5ms', big.map(([t, e]) => `${t.toFixed(2)}:${e.toFixed(0)}`).join(' '));
      console.log('missed', miss.map((x) => x.toFixed(2)).join(' '));
    }
    if (dir) {
      mkdirSync(dir, { recursive: true });
      writeFileSync(join(dir, `${take.name}.wav`), wav16(take.audio, SR));
      writeFileSync(join(dir, `${take.name}.onsets.txt`), take.truth.map((x) => x.toFixed(6)).join('\n') + '\n');
    }
  }
}
