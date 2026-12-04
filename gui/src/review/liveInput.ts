// Live instrument input for play-along: getUserMedia + an AudioWorklet that hands raw blocks to the
// onset detector, clicks for latency calibration, and the clock that turns an onset into song time.
import { OnsetDetector, estimateLatency } from './onsets';

export type InputDevice = { id: string; label: string };
export type Channel = 'mix' | 0 | 1;
/** An onset on the AudioContext clock (seconds, as captured), with its detector sample. */
export type LiveOnset = { ctxTime: number; sample: number; strength: number };

// Batches 1024 frames of the chosen channel of input 0 (the instrument) and of input 1 (our own
// clicks, as rendered: the reference for calibration) with the context frame of their first sample.
// A missing input counts as silence so frames stay contiguous.
const WORKLET = `
class Tap extends AudioWorkletProcessor {
  constructor(o) { super(); this.ch = o.processorOptions.channel; this.fresh(); }
  fresh() { this.buf = new Float32Array(1024); this.ref = new Float32Array(1024); this.n = 0; }
  process(inputs) {
    const inp = inputs[0] || [], ref = (inputs[1] || [])[0];
    const len = (inp[0] || ref || { length: 128 }).length;
    if (this.n === 0) this.first = currentFrame;
    for (let i = 0; i < len; i++) {
      let v = 0;
      if (inp.length) {
        if (this.ch === 'mix') { for (let c = 0; c < inp.length; c++) v += inp[c][i]; v /= inp.length; }
        else v = (inp[this.ch] || inp[0])[i];
      }
      this.buf[this.n] = v;
      this.ref[this.n++] = ref ? ref[i] : 0;
    }
    if (this.n >= 1024) {
      this.port.postMessage({ first: this.first, data: this.buf, ref: this.ref }, [this.buf.buffer, this.ref.buffer]);
      this.fresh();
    }
    return true;
  }
}
registerProcessor('bs-tap', Tap);
`;

const LATENCY_KEY = 'bs.playalong.latency';

export function savedLatency(deviceLabel: string): number | null {
  try {
    const all = JSON.parse(localStorage.getItem(LATENCY_KEY) ?? '{}');
    return typeof all[deviceLabel] === 'number' ? all[deviceLabel] : null;
  } catch { return null; }
}
function saveLatency(deviceLabel: string, value: number) {
  try {
    const all = JSON.parse(localStorage.getItem(LATENCY_KEY) ?? '{}');
    all[deviceLabel] = value;
    localStorage.setItem(LATENCY_KEY, JSON.stringify(all));
  } catch { /* storage off */ }
}

/** Audio inputs; labels are empty until the page has had microphone permission once. */
export async function listInputs(): Promise<InputDevice[]> {
  const all = await navigator.mediaDevices.enumerateDevices();
  return all.filter((d) => d.kind === 'audioinput')
    .map((d, i) => ({ id: d.deviceId, label: d.label || `#${i + 1}` }));
}

// Test hook: an in-graph loopback (clicks → delay → input) instead of a real device, in ms.
const loopbackMs = () => (window as unknown as { __bsPlayalongLoopbackMs?: number }).__bsPlayalongLoopbackMs;

export class LiveInput {
  readonly ctx: AudioContext;
  readonly detector: OnsetDetector;
  readonly label: string;
  /** Round-trip latency (output → input) in seconds; 0 until calibrated. */
  latency = 0;
  onOnset: ((o: LiveOnset) => void) | null = null;
  /** Peak level of the last block, 0..1. */
  level = 0;
  /** Context frame of the first captured sample (-1 before any). */
  firstFrame = -1;
  private stream: MediaStream | null;
  private clickBus: GainNode;
  private listeners = new Set<(o: LiveOnset) => void>();
  // Our own clicks as rendered, on the same frame clock as the input.
  private refDetector: OnsetDetector;
  private refOnsets: number[] = [];

  private constructor(ctx: AudioContext, stream: MediaStream | null, label: string) {
    this.ctx = ctx;
    this.stream = stream;
    this.label = label;
    this.detector = new OnsetDetector(ctx.sampleRate);
    this.refDetector = new OnsetDetector(ctx.sampleRate);
    this.clickBus = ctx.createGain();
    this.clickBus.connect(ctx.destination);
    this.latency = savedLatency(label) ?? 0;
  }

  static async open(device: InputDevice | null, channel: Channel): Promise<LiveInput> {
    const loop = loopbackMs();
    const stream = loop != null ? null : await navigator.mediaDevices.getUserMedia({
      audio: {
        deviceId: device?.id ? { exact: device.id } : undefined,
        echoCancellation: false, noiseSuppression: false, autoGainControl: false,
        channelCount: { ideal: 2 },
      },
    });
    const ctx = new AudioContext({ latencyHint: 'interactive' });
    await ctx.resume();
    const label = stream?.getAudioTracks()[0]?.label || device?.label || 'loopback';
    const input = new LiveInput(ctx, stream, label);
    (window as unknown as { __bsLiveInput?: LiveInput }).__bsLiveInput = input;
    const url = URL.createObjectURL(new Blob([WORKLET], { type: 'text/javascript' }));
    try { await ctx.audioWorklet.addModule(url); } finally { URL.revokeObjectURL(url); }
    const tap = new AudioWorkletNode(ctx, 'bs-tap', {
      numberOfInputs: 2, numberOfOutputs: 1, outputChannelCount: [1],
      processorOptions: { channel },
    });
    input.clickBus.connect(tap, 0, 1);
    if (stream) ctx.createMediaStreamSource(stream).connect(tap);
    else {
      const delay = ctx.createDelay(1);
      delay.delayTime.value = (loop ?? 0) / 1000;
      input.clickBus.connect(delay).connect(tap);
    }
    // Keep the tap pulled by the graph; it outputs silence.
    const mute = ctx.createGain();
    mute.gain.value = 0;
    tap.connect(mute).connect(ctx.destination);
    tap.port.onmessage = (e: MessageEvent<{ first: number; data: Float32Array; ref: Float32Array }>) =>
      input.feed(e.data.first, e.data.data, e.data.ref);
    return input;
  }

  private feed(first: number, data: Float32Array, ref: Float32Array) {
    if (this.firstFrame < 0) this.firstFrame = first - this.detector.position;
    for (const o of this.refDetector.push(ref)) {
      this.refOnsets.push((this.firstFrame + o.sample) / this.ctx.sampleRate);
      if (this.refOnsets.length > 64) this.refOnsets.shift();
    }
    let peak = 0;
    for (let i = 0; i < data.length; i++) peak = Math.max(peak, Math.abs(data[i]));
    this.level = peak;
    for (const o of this.detector.push(data)) {
      const onset = { ctxTime: (this.firstFrame + o.sample) / this.ctx.sampleRate, sample: o.sample, strength: o.strength };
      // For checks from the page: the last onsets heard, on the context clock.
      const log = ((window as unknown as { __bsLiveOnsets?: number[] }).__bsLiveOnsets ??= []);
      log.push(onset.ctxTime);
      if (log.length > 4000) log.shift();
      this.onOnset?.(onset);
      this.listeners.forEach((fn) => fn(onset));
    }
  }

  /** A short broadband click on the context clock at `at` seconds. */
  click(at: number, accent = false) {
    const sr = this.ctx.sampleRate, n = Math.round(sr * 0.012);
    const buf = this.ctx.createBuffer(1, n, sr), d = buf.getChannelData(0);
    for (let i = 0; i < n; i++) {
      const env = Math.exp(-i / (sr * 0.002));
      d[i] = env * (0.6 * Math.sin((2 * Math.PI * (accent ? 2000 : 1500) * i) / sr) + 0.4 * (Math.random() * 2 - 1));
    }
    const src = this.ctx.createBufferSource();
    src.buffer = buf;
    src.connect(this.clickBus);
    src.start(at);
  }

  // Plays `count` clicks `gap` apart and collects, on the input clock, when each was actually
  // rendered (the reference tap, so a late start on a busy page does not count as latency) and the
  // onsets heard back until the last has had time to return.
  private async clicks(count: number, gap: number, signal?: AbortSignal) {
    const heard: number[] = [];
    const fn = (o: LiveOnset) => heard.push(o.ctxTime);
    this.listeners.add(fn);
    const t0 = this.ctx.currentTime + 0.3;
    const scheduled = Array.from({ length: count }, (_, i) => t0 + i * gap);
    scheduled.forEach((x, i) => this.click(x, i === 0));
    const since = this.refOnsets.length ? this.refOnsets[this.refOnsets.length - 1] : -Infinity;
    await new Promise<void>((resolve) => {
      const timer = window.setTimeout(resolve, (t0 - this.ctx.currentTime + count * gap + 0.6) * 1000);
      signal?.addEventListener('abort', () => { window.clearTimeout(timer); resolve(); });
    });
    this.listeners.delete(fn);
    const rendered = this.refOnsets.filter((x) => x > since);
    return { at: rendered.length === count ? rendered : scheduled, heard };
  }

  /** Measures and keeps the round-trip latency; null when the clicks did not come back clearly. */
  async calibrate(signal?: AbortSignal) {
    const { at, heard } = await this.clicks(8, 0.5, signal);
    const r = estimateLatency(at, heard);
    if (r && r.spread <= 0.003) {
      this.latency = r.latency;
      saveLatency(this.label, r.latency);
    }
    return r;
  }

  /** Plays clicks again and returns how far each, compensated, lands from where it was played (s). */
  async verify(signal?: AbortSignal) {
    const { at, heard } = await this.clicks(6, 0.5, signal);
    return at.map((c) => {
      const o = heard.find((x) => x >= c && x < c + 0.5);
      return o === undefined ? null : o - this.latency - c;
    });
  }

  /**
   * Context time the player heard when they played the onset: the captured time less the input
   * side of the round trip (the output side is what the listener hears late, so it stays).
   */
  heardAt(o: LiveOnset): number {
    return o.ctxTime - this.latency + this.outputLatency();
  }

  /** How long after rendering a sound is heard, from the context's own output timestamp. */
  outputLatency(): number {
    const ts = this.ctx.getOutputTimestamp?.();
    if (ts?.contextTime != null && ts.performanceTime != null && ts.performanceTime > 0) {
      const heardNow = ts.contextTime + (performance.now() - ts.performanceTime) / 1000;
      return Math.max(0, this.ctx.currentTime - heardNow);
    }
    return (this.ctx.baseLatency ?? 0) + ((this.ctx as unknown as { outputLatency?: number }).outputLatency ?? 0);
  }

  /** Context time being heard right now. */
  heardNow(): number {
    return this.ctx.currentTime - this.outputLatency();
  }

  close() {
    this.stream?.getTracks().forEach((x) => x.stop());
    void this.ctx.close();
  }
}

/**
 * Song position as a function of heard context time, from samples (heard time, song time) taken
 * while playing: song = heard * speed + intercept, the intercept the median of the recent samples
 * so frame jitter cancels. A seek (a sample far off the line) starts over.
 */
export class SongClock {
  private samples: number[] = [];
  private speed = 1;

  add(heard: number, song: number, speed: number) {
    if (speed !== this.speed) { this.samples = []; this.speed = speed; }
    const b = song - heard * speed;
    const cur = this.intercept();
    if (cur != null && Math.abs(b - cur) > 0.12) this.samples = [];
    this.samples.push(b);
    if (this.samples.length > 90) this.samples.shift();
  }

  reset() { this.samples = []; }

  private intercept(): number | null {
    if (!this.samples.length) return null;
    const s = [...this.samples].sort((a, b) => a - b);
    return s[s.length >> 1];
  }

  /** Song seconds at heard context time, or null before any sample. */
  songAt(heard: number): number | null {
    const b = this.intercept();
    return b == null || this.samples.length < 5 ? null : heard * this.speed + b;
  }
}
