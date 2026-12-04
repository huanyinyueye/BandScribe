// Play-along judging: onset detection on a live input, matching onsets to the score's notes and
// round-trip latency calibration. Pure code (no DOM), shared by the WebView and the offline checks.

export type Expected = { t: number; pcs: number[] };
export type Verdict = 'ok' | 'early' | 'late' | 'missed';
export type Judged = { verdict: Verdict; dt?: number; onset?: number };
export type MatchOptions = { tolerance?: number; window?: number };

/**
 * Pairs each expected note with at most one played onset, nearest pairs first. A note's window is
 * `window` seconds each side, cut to half the gap to its neighbours so an onset belongs to the note
 * it is nearest. Onsets left over are `extra` (indices into `onsets`).
 */
export function matchOnsets(expected: Expected[], onsets: number[], opts: MatchOptions = {}) {
  const tol = opts.tolerance ?? 0.03;
  const win = opts.window ?? 0.15;
  const pairs: { i: number; j: number; dt: number }[] = [];
  expected.forEach((e, i) => {
    const before = i > 0 ? Math.min(win, (e.t - expected[i - 1].t) / 2) : win;
    const after = i < expected.length - 1 ? Math.min(win, (expected[i + 1].t - e.t) / 2) : win;
    onsets.forEach((o, j) => {
      const dt = o - e.t;
      if (dt >= -before && dt <= after) pairs.push({ i, j, dt });
    });
  });
  pairs.sort((a, b) => Math.abs(a.dt) - Math.abs(b.dt));
  const notes: Judged[] = expected.map(() => ({ verdict: 'missed' }));
  const used = new Set<number>();
  for (const { i, j, dt } of pairs) {
    if (notes[i].verdict !== 'missed' || used.has(j)) continue;
    used.add(j);
    notes[i] = { verdict: Math.abs(dt) <= tol ? 'ok' : dt < 0 ? 'early' : 'late', dt, onset: j };
  }
  const extra = onsets.map((_, j) => j).filter((j) => !used.has(j));
  return { notes, extra };
}

const median = (xs: number[]) => {
  const s = [...xs].sort((a, b) => a - b), m = s.length >> 1;
  return s.length % 2 ? s[m] : (s[m - 1] + s[m]) / 2;
};

/**
 * Round-trip latency from clicks played at `clicks` and onsets heard back (same clock): the median
 * delay of the first onset after each click, keeping delays within 5 ms of it. Null when fewer than
 * half the clicks (or three) came back.
 */
export function estimateLatency(clicks: number[], onsets: number[], maxDelay = 0.5) {
  const sorted = [...onsets].sort((a, b) => a - b);
  const delays: number[] = [];
  for (const c of clicks) {
    const o = sorted.find((x) => x >= c && x < c + maxDelay);
    if (o !== undefined) delays.push(o - c);
  }
  if (!delays.length) return null;
  const first = median(delays);
  const kept = delays.filter((d) => Math.abs(d - first) <= 0.005);
  if (kept.length < Math.max(3, Math.ceil(clicks.length / 2))) return null;
  const latency = median(kept);
  const spread = Math.max(...kept.map((d) => Math.abs(d - latency)));
  return { latency, spread, used: kept.length };
}

// ---- Pitch (shared with the tuner) ----

export const hzToMidi = (hz: number, a4 = 440) => 69 + 12 * Math.log2(hz / a4);

/**
 * Fundamental frequency by normalised autocorrelation (McLeod-style peak picking).
 * Returns null when the frame is too quiet or has no clear period.
 */
export function detectPitch(buf: Float32Array, sampleRate: number, minHz = 27, maxHz = 1400): number | null {
  const n = buf.length;
  let rms = 0;
  for (let i = 0; i < n; i++) rms += buf[i] * buf[i];
  if (Math.sqrt(rms / n) < 0.01) return null;
  const minLag = Math.floor(sampleRate / maxHz), maxLag = Math.min(n - 1, Math.ceil(sampleRate / minHz));
  const nsdf = new Float32Array(maxLag + 1);
  for (let lag = minLag; lag <= maxLag; lag++) {
    let ac = 0, m = 0;
    for (let i = 0; i + lag < n; i++) { ac += buf[i] * buf[i + lag]; m += buf[i] * buf[i] + buf[i + lag] * buf[i + lag]; }
    nsdf[lag] = m > 0 ? (2 * ac) / m : 0;
  }
  // Highest peak, then the first peak within 90% of it (avoids octave-low errors).
  let best = 0;
  for (let lag = minLag + 1; lag < maxLag; lag++) best = Math.max(best, nsdf[lag]);
  if (best < 0.6) return null;
  for (let lag = minLag + 1; lag < maxLag; lag++) {
    if (nsdf[lag] >= 0.9 * best && nsdf[lag] >= nsdf[lag - 1] && nsdf[lag] >= nsdf[lag + 1]) {
      const a = nsdf[lag - 1], b = nsdf[lag], c = nsdf[lag + 1];
      const shift = (a - c) / (2 * (a - 2 * b + c) || 1);
      return sampleRate / (lag + (Number.isFinite(shift) ? shift : 0));
    }
  }
  return null;
}

// ---- Onset detection ----

/** In-place radix-2 FFT of (re, im); length must be a power of two. */
function fft(re: Float64Array, im: Float64Array) {
  const n = re.length;
  for (let i = 1, j = 0; i < n; i++) {
    let bit = n >> 1;
    for (; j & bit; bit >>= 1) j ^= bit;
    j ^= bit;
    if (i < j) { [re[i], re[j]] = [re[j], re[i]]; [im[i], im[j]] = [im[j], im[i]]; }
  }
  for (let len = 2; len <= n; len <<= 1) {
    const ang = (-2 * Math.PI) / len, wr = Math.cos(ang), wi = Math.sin(ang);
    for (let i = 0; i < n; i += len) {
      let cr = 1, ci = 0;
      for (let k = 0; k < len / 2; k++) {
        const a = i + k, b = a + len / 2;
        const tr = re[b] * cr - im[b] * ci, ti = re[b] * ci + im[b] * cr;
        re[b] = re[a] - tr; im[b] = im[a] - ti; re[a] += tr; im[a] += ti;
        const nr = cr * wr - ci * wi; ci = cr * wi + ci * wr; cr = nr;
      }
    }
  }
}

const hann = (n: number) => Float64Array.from({ length: n }, (_, i) => 0.5 - 0.5 * Math.cos((2 * Math.PI * i) / n));

function magnitudes(buf: Float32Array, start: number, win: Float64Array, out: Float64Array) {
  const n = win.length, re = new Float64Array(n), im = new Float64Array(n), cap = buf.length;
  for (let i = 0; i < n; i++) re[i] = buf[(start + i) % cap] * win[i];
  fft(re, im);
  for (let k = 0; k < out.length; k++) out[k] = Math.hypot(re[k], im[k]);
}

export type DetectorOptions = { threshold?: number; gateDb?: number };
export type Onset = { sample: number; strength: number };

/**
 * Streaming onset detector: log-magnitude spectral flux against a frequency-max-filtered earlier
 * frame (SuperFlux style, so vibrato and bends do not fire), adaptive-threshold peak picking with
 * 10 ms of look-ahead, then the onset moved to where the waveform's envelope starts to rise.
 * `push` blocks of samples; onsets come back with their sample position since the first push.
 */
export class OnsetDetector {
  readonly sr: number;
  private n = 1024;
  private hop: number;
  private win: Float64Array;
  private ring: Float32Array;
  private total = 0;
  private nextFrame: number;
  private prev: Float64Array[] = [];
  private flux: number[] = [];
  private fluxFrame: number[] = [];
  private lastOnset = -Infinity;
  private threshold: number;
  private gate: number;
  private bins: number;

  constructor(sr: number, opts: DetectorOptions = {}) {
    this.sr = sr;
    if (sr > 70000) this.n = 2048;
    this.hop = Math.round(sr * 0.005);
    this.win = hann(this.n);
    this.ring = new Float32Array(1 << Math.ceil(Math.log2(sr * 2)));
    this.nextFrame = 0;
    this.threshold = opts.threshold ?? 0.5;
    this.gate = 10 ** ((opts.gateDb ?? -50) / 20);
    this.bins = Math.min(this.n / 2, Math.ceil((10000 / sr) * this.n));
  }

  /** Samples pushed so far. */
  get position() { return this.total; }

  push(block: Float32Array): Onset[] {
    const out: Onset[] = [];
    const cap = this.ring.length;
    for (let i = 0; i < block.length; i++) this.ring[(this.total + i) % cap] = block[i];
    this.total += block.length;
    while (this.nextFrame + this.n <= this.total) {
      const o = this.frame(this.nextFrame);
      if (o) out.push(o);
      this.nextFrame += this.hop;
    }
    return out;
  }

  private frame(start: number): Onset | null {
    const mag = new Float64Array(this.bins);
    magnitudes(this.ring, start, this.win, mag);
    let rms = 0;
    const cap = this.ring.length;
    for (let i = 0; i < this.n; i++) { const v = this.ring[(start + i) % cap]; rms += v * v; }
    rms = Math.sqrt(rms / this.n);
    const scale = 2 / this.n;
    for (let k = 0; k < mag.length; k++) mag[k] = Math.log1p(1000 * mag[k] * scale);
    // Compare with the frame 10 ms back, max-filtered over ±1 bin.
    const ref = this.prev.length >= 2 ? this.prev[this.prev.length - 2] : null;
    let f = 0;
    if (ref && rms > this.gate) {
      for (let k = 1; k < mag.length - 1; k++) {
        const d = mag[k] - Math.max(ref[k - 1], ref[k], ref[k + 1]);
        if (d > 0) f += d;
      }
      f /= mag.length;
    }
    this.prev.push(mag);
    if (this.prev.length > 2) this.prev.shift();
    this.flux.push(f);
    this.fluxFrame.push(start);
    if (this.flux.length > 40) { this.flux.shift(); this.fluxFrame.shift(); }
    return this.pick();
  }

  // Peak two frames back: the largest of the last 30 ms and the next 10 ms, above the recent mean.
  private pick(): Onset | null {
    const fl = this.flux, n = fl.length, c = n - 3;
    if (c < 1) return null;
    const v = fl[c];
    for (let i = Math.max(0, c - 6); i < n; i++) if (i !== c && fl[i] > v) return null;
    if (fl[c - 1] === v) return null;
    let mean = 0, cnt = 0;
    for (let i = Math.max(0, c - 20); i < c; i++) { mean += fl[i]; cnt++; }
    mean = cnt ? mean / cnt : 0;
    if (v < mean * 1.5 + this.threshold * 0.02) return null;
    const sample = this.refine(this.fluxFrame[c]);
    if (sample - this.lastOnset < this.sr * 0.03) return null;
    this.lastOnset = sample;
    return { sample, strength: v };
  }

  // Where the attack starts inside the window that fired: the first 0.5 ms block whose peak level
  // stays above a third of the way from the quiet before it to the loudest block, walking back from
  // the loudest one so the tail of the note before does not count.
  private refine(frameStart: number): number {
    const blk = Math.max(1, Math.round(this.sr * 0.0005));
    const from = Math.max(this.total - this.ring.length + 1, frameStart - this.n / 2);
    const to = Math.min(this.total, frameStart + this.n + this.n / 2);
    const cap = this.ring.length, env: number[] = [];
    for (let s = from; s + blk <= to; s += blk) {
      let m = 0;
      for (let i = s; i < s + blk; i++) m = Math.max(m, Math.abs(this.ring[i % cap] - this.ring[(i - 1 + cap) % cap]));
      env.push(m);
    }
    if (env.length < 4) return frameStart + this.n / 2;
    let peak = 0, at = 0;
    for (let i = 0; i < env.length; i++) if (env[i] > peak) { peak = env[i]; at = i; }
    const floor = Math.min(...env.slice(0, Math.max(1, at)));
    if (peak < floor * 2) return frameStart + this.n / 2;
    const level = floor + (peak - floor) / 3;
    let i = at;
    while (i > 0 && env[i - 1] >= level) i--;
    return from + i * blk;
  }

  /** MIDI pitch (fractional) of a single note after `sample`, by autocorrelation; null if unclear. */
  notePitch(sample: number, maxSec = 0.17, delaySec = 0.015): number | null {
    const len = Math.max(0.06, Math.min(0.12, maxSec - delaySec));
    const used = Math.round(this.sr * len), start = Math.round(sample + delaySec * this.sr);
    if (start + used > this.total || start < this.total - this.ring.length) return null;
    const buf = new Float32Array(used), cap = this.ring.length;
    for (let i = 0; i < used; i++) buf[i] = this.ring[(start + i) % cap];
    const hz = detectPitch(buf, this.sr, 30, 1400);
    return hz ? hzToMidi(hz) : null;
  }

  /**
   * 12-bin chroma (C = 0) from `delaySec` after `sample`, over at most `maxSec` (the time until the
   * next note, so it does not hear that one) and 170 ms; null when not buffered yet.
   */
  chroma(sample: number, maxSec = 0.17, delaySec = 0.015): number[] | null {
    const len = Math.max(0.04, Math.min(0.17, maxSec - delaySec));
    const n = 1 << Math.ceil(Math.log2(this.sr * len));
    const used = Math.round(this.sr * len);
    const start = Math.round(sample + delaySec * this.sr);
    if (start + used > this.total || start < this.total - this.ring.length) return null;
    // The used part windowed, zero-padded to the FFT size.
    const win = new Float64Array(n), w = hann(used);
    win.set(w);
    const mag = new Float64Array(n / 2);
    magnitudes(this.ring, start, win, mag);
    // Harmonic-sum salience of each note from B0 to C7 (upper harmonics resolve low notes that a
    // short window cannot), folded to its pitch class by the strongest octave.
    const out = new Array(12).fill(0);
    const peak = (hz: number) => {
      const lo = Math.floor((hz * 0.983 * n) / this.sr), hi = Math.ceil((hz * 1.017 * n) / this.sr);
      let m = 0;
      for (let k = Math.max(1, lo); k <= Math.min(mag.length - 1, hi); k++) m = Math.max(m, mag[k]);
      return m;
    };
    for (let midi = 23; midi <= 96; midi++) {
      const f0 = 440 * 2 ** ((midi - 69) / 12);
      let sal = 0;
      for (let h = 1, w = 1; h <= 6 && h * f0 < this.sr / 2; h++, w *= 0.8) sal += w * peak(h * f0);
      const pc = midi % 12;
      out[pc] = Math.max(out[pc], sal);
    }
    return out;
  }
}

export type Heard = { chroma: number[] | null; midi: number | null };

/** What the input sounded like after an onset: chroma for chords, a pitch for single notes. */
export function hearAt(d: OnsetDetector, sample: number, maxSec: number): Heard | null {
  const chroma = d.chroma(sample, maxSec);
  if (!chroma) return null;
  return { chroma, midi: d.notePitch(sample, maxSec) };
}

/**
 * Whether the main pitch classes are there. Evidence: the single pitch found by autocorrelation and
 * the strongest chroma bins (size + 1 for a chord; for a single note only the top one, and only when
 * there is no clear pitch, or the pitch is `ringingPcs`, the note before still sounding). A chord
 * passes when two thirds of its classes are among them.
 */
export function pitchClassesHeard(expectedPcs: number[], heard: Heard, ringingPcs: number[] = []): boolean {
  const pc = (p: number) => ((p % 12) + 12) % 12;
  const pcs = [...new Set(expectedPcs.map(pc))];
  if (!pcs.length || (!heard.chroma && heard.midi == null)) return true;
  const found = new Set<number>();
  if (heard.midi != null) {
    const near = Math.round(heard.midi);
    // The note before, still ringing, is not this note's pitch.
    if (Math.abs(heard.midi - near) <= 0.5 && (pcs.includes(pc(near)) || !ringingPcs.map(pc).includes(pc(near)))) found.add(pc(near));
  }
  // A single note's clear pitch is the answer; chroma only stands in when there is none.
  if (heard.chroma && (pcs.length > 1 || !found.size)) {
    heard.chroma.map((v, i) => ({ v, i })).sort((x, y) => y.v - x.v)
      .slice(0, pcs.length === 1 ? 1 : pcs.length + 1).forEach((x) => found.add(x.i));
  }
  const hit = pcs.filter((p) => found.has(p)).length;
  return hit >= Math.ceil((pcs.length * 2) / 3);
}
