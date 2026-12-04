import { useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState } from 'react';
import * as alphaTab from '@coderline/alphatab';
import type { Envelope } from '../shared/api';
import { I } from '../shared/icons';
import { t, type Key } from '../shared/i18n';
import { peakNote, type Spectrum, type SpectrumChannel } from './spectrumApi';
import './PianoRoll.css';

/** One sounding note on the recording's clock; tick / endTick are its score positions. */
export type RollNote = { start: number; end: number; pitch: number; track: number; low: boolean; drum: boolean; tick: number; endTick: number };

// Kit pieces as internal/drumkit names them, top row first (cymbals, toms, snare, kick).
const DRUM_ROWS: [number, Key][] = [
  [52, 'review.drumChina'], [55, 'review.drumSplash'], [49, 'review.drumCrash'], [57, 'review.drumCrash2'],
  [53, 'review.drumRideBell'], [51, 'review.drumRide'], [59, 'review.drumRide'],
  [46, 'review.drumHihatOpen'], [42, 'review.drumHihatClosed'], [92, 'review.drumHihatHalf'], [44, 'review.drumHihatPedal'],
  [50, 'review.drumTomHigh'], [48, 'review.drumTomHighMid'], [47, 'review.drumTomMid'], [45, 'review.drumTomLow'],
  [43, 'review.drumTomFloor'], [41, 'review.drumTomFloor'],
  [38, 'review.drumSnare'], [40, 'review.drumSnare'], [37, 'review.drumSideStick'], [91, 'review.drumRimshot'],
  [39, 'review.drumClap'], [54, 'review.drumTambourine'], [56, 'review.drumCowbell'],
  [36, 'review.drumKick'], [35, 'review.drumKick2'],
];
const DRUM_ORDER = new Map(DRUM_ROWS.map(([pitch], i) => [pitch, i]));
const DRUM_NAME = new Map(DRUM_ROWS);
const NAMES = ['C', 'C#', 'D', 'D#', 'E', 'F', 'F#', 'G', 'G#', 'A', 'A#', 'B'];
const pitchName = (p: number) => `${NAMES[p % 12]}${Math.floor(p / 12) - 1}`;
const isBlack = (p: number) => [1, 3, 6, 8, 10].includes(p % 12);
const RULER = 18;
function lastBefore(list: number[], v: number): number {
  let lo = 0, hi = list.length - 1, ans = 0;
  while (lo <= hi) { const mid = (lo + hi) >> 1; if (list[mid] <= v) { ans = mid; lo = mid + 1; } else hi = mid - 1; }
  return ans;
}
const MIN_PX = 8, MAX_PX = 1200;

/** Every note of the given tracks, timed by `toSec` (score tick → recording seconds). Ties merge. */
export function rollNotes(score: alphaTab.model.Score, trackIndexes: number[], toSec: (tick: number) => number): RollNote[] {
  const out: RollNote[] = [];
  for (const ti of trackIndexes) {
    const track = score.tracks[ti];
    if (!track) continue;
    for (const staff of track.staves) {
      const drum = staff.isPercussion;
      for (const bar of staff.bars) for (const voice of bar.voices) for (const beat of voice.beats) {
        if (beat.isRest || !beat.notes.length) continue;
        const low = beat.text === '?';
        const startTick = beat.absolutePlaybackStart;
        for (const note of beat.notes) {
          if (note.isTieDestination) continue;
          let last = note;
          while (last.tieDestination && last.tieDestination !== last) last = last.tieDestination;
          const endTick = last.beat.absolutePlaybackStart + last.beat.playbackDuration;
          const pitch = drum
            ? track.percussionArticulations[note.percussionArticulation]?.outputMidiNumber ?? note.percussionArticulation
            : note.realValue;
          if (!(pitch >= 0)) continue;
          out.push({ start: toSec(startTick), end: toSec(Math.max(endTick, startTick + 1)), pitch, track: ti, low, drum, tick: startTick, endTick });
        }
      }
    }
  }
  return out.sort((a, b) => a.start - b.start);
}

/** A tiny audition synth: a soft piano-like tone for pitches, a filtered noise hit for drums. */
class Audition {
  private ctx: AudioContext | null = null;
  private release: (() => void) | null = null;

  private context() {
    this.ctx ??= new AudioContext();
    void this.ctx.resume();
    return this.ctx;
  }

  tone(pitch: number, seconds?: number) {
    this.stop();
    const ctx = this.context(), now = ctx.currentTime;
    const freq = 440 * 2 ** ((pitch - 69) / 12);
    const gain = ctx.createGain();
    gain.gain.setValueAtTime(0, now);
    gain.gain.linearRampToValueAtTime(0.22, now + 0.008);
    gain.gain.exponentialRampToValueAtTime(0.07, now + 0.7);
    gain.connect(ctx.destination);
    const real = new Float32Array(9), imag = new Float32Array(9);
    for (let h = 1; h < 9; h++) if (freq * h < ctx.sampleRate / 2) imag[h] = 1 / h ** 2;
    const osc = ctx.createOscillator();
    osc.setPeriodicWave(ctx.createPeriodicWave(real, imag));
    osc.frequency.value = freq;
    osc.connect(gain);
    osc.onended = () => { osc.disconnect(); gain.disconnect(); };
    osc.start(now);
    const stop = (at: number) => {
      gain.gain.cancelScheduledValues(at);
      gain.gain.setValueAtTime(gain.gain.value, at);
      gain.gain.linearRampToValueAtTime(0, at + 0.03);
      osc.stop(at + 0.04);
    };
    if (seconds != null) { stop(now + seconds); this.release = null; } else this.release = () => stop(ctx.currentTime);
  }

  hit(pitch: number) {
    this.stop();
    const ctx = this.context(), now = ctx.currentTime;
    const low = pitch === 35 || pitch === 36, cymbal = [42, 44, 46, 49, 51, 52, 53, 55, 57, 59, 92].includes(pitch);
    const len = cymbal ? 0.35 : 0.18;
    const buf = ctx.createBuffer(1, Math.ceil(ctx.sampleRate * len), ctx.sampleRate);
    const data = buf.getChannelData(0);
    for (let i = 0; i < data.length; i++) data[i] = (Math.random() * 2 - 1) * (1 - i / data.length) ** (cymbal ? 2 : 4);
    const src = ctx.createBufferSource();
    src.buffer = buf;
    const filter = ctx.createBiquadFilter();
    filter.type = cymbal ? 'highpass' : low ? 'lowpass' : 'bandpass';
    filter.frequency.value = cymbal ? 6000 : low ? 160 : 1800;
    const gain = ctx.createGain();
    gain.gain.value = low ? 0.9 : 0.35;
    src.connect(filter).connect(gain).connect(ctx.destination);
    if (low) {  // a kick needs its thump
      const osc = ctx.createOscillator(), g = ctx.createGain();
      osc.frequency.setValueAtTime(120, now);
      osc.frequency.exponentialRampToValueAtTime(45, now + 0.12);
      g.gain.setValueAtTime(0.6, now);
      g.gain.exponentialRampToValueAtTime(0.001, now + 0.18);
      osc.connect(g).connect(ctx.destination);
      osc.start(now); osc.stop(now + 0.2);
    }
    src.start(now);
  }

  stop() { this.release?.(); this.release = null; }
  dispose() { this.stop(); if (this.ctx && this.ctx.state !== 'closed') void this.ctx.close(); this.ctx = null; }
}

type Props = {
  notes: RollNote[];
  color: (track: number) => string;
  barSecs: number[];
  duration: number;
  time: number;
  playing: boolean;
  onSeek: (sec: number) => void;
  /** The recording under the notes (min/max per column), or null while it loads or without one. */
  envelope: Envelope | null;
  envelopeLabel?: string;
  /** Beat starts in seconds, drawn faintly between the bar lines. */
  beatSecs?: number[];
  /** Zoom and scroll survive a remount while this stays the same (the project). */
  viewKey?: string;
  /** 進階模式 tools: spectrum underlay, drawing notes, dragging bar lines. Without them the roll plays and seeks. */
  tools?: RollTools | null;
};

/** Subdivisions of a quarter note that drawn and moved notes snap to. */
export const ROLL_DIVS = [1, 2, 4, 8, 3, 6] as const;
export type RollTools = {
  spectrum: Spectrum | null;
  spectrumState: 'off' | 'loading' | 'ready' | 'error';
  spectrumOn: boolean;
  setSpectrumOn: (on: boolean) => void;
  channel: SpectrumChannel;
  setChannel: (channel: SpectrumChannel) => void;
  stereo: boolean;
  /** The track (alphaTab index) whose notes clicks add, move and delete; null when none can be edited. */
  editTrack: number | null;
  busy: boolean;
  snap: (sec: number, div: number) => number;
  addNote: (start: number, end: number, pitch: number, div: number) => Promise<boolean>;
  moveNote: (note: RollNote, start: number, pitch: number, div: number) => Promise<boolean>;
  deleteNote: (note: RollNote) => Promise<boolean>;
  /** Drag bar `bar` to `sec`: alone, or with every bar after it (shift). done on release. */
  moveBar: (bar: number, sec: number, shift: boolean, done: boolean) => void;
  undoBar: () => boolean;
};
type Draft = { start: number; end: number; pitch: number };
const VIEW = { pxPerSec: 80, rowH: 9, scroll: { x: 0, y: 0 }, drawing: false, centred: false };
const kept = { ...VIEW, key: '' };
const WAVE = 44;
const CHANNELS: SpectrumChannel[] = ['mix', 'left', 'right', 'side'];
const CHANNEL_KEY = { mix: 'timeline.channel_mix', left: 'timeline.channel_left', right: 'timeline.channel_right', side: 'timeline.channel_side' } as const;
const DIV_LABEL: Record<number, string> = { 1: '1/4', 2: '1/8', 4: '1/16', 8: '1/32', 3: '1/8T', 6: '1/16T' };
const stored = (key: string, fallback: number) => { try { return Number(localStorage.getItem(key)) || fallback; } catch { return fallback; } };
const store = (key: string, value: number) => { try { localStorage.setItem(key, String(value)); } catch { /* storage off */ } };

/**
 * One canvas per stretch of frames: the spectrum as the ink colour, opaque where a row stands out
 * from its neighbours (each frame minus its mean over ±3 semitones), so the ridges of the notes
 * read even in a dense distorted mix. contrast (0–1) narrows the range shown.
 */
type Tile = { canvas: HTMLCanvasElement; f0: number; n: number };
function spectrumTiles(s: Spectrum, ink: [number, number, number], contrast: number): Tile[] {
  const range = 80 - 70 * contrast, alpha = new Uint8ClampedArray(256);
  for (let v = 0; v < 256; v++) alpha[v] = Math.round(235 * Math.min(1, v / range) ** 1.2);
  const out: Tile[] = [], SIZE = 4096, R = s.rows, W = 9, local = new Float32Array(R);
  for (let f0 = 0; f0 < s.frames; f0 += SIZE) {
    const n = Math.min(SIZE, s.frames - f0);
    const canvas = document.createElement('canvas');
    canvas.width = n; canvas.height = R;
    const g = canvas.getContext('2d')!, img = g.createImageData(n, R), px = img.data;
    for (let f = 0; f < n; f++) {
      const col = (f0 + f) * R;
      let sum = 0, a = 0, b = -1;
      for (let r = 0; r < R; r++) {
        while (b < Math.min(R - 1, r + W)) sum += s.data[col + ++b];
        while (a < r - W) sum -= s.data[col + a++];
        local[r] = sum / (b - a + 1);
      }
      for (let r = 0; r < R; r++) {
        const i = ((R - 1 - r) * n + f) * 4;
        px[i] = ink[0]; px[i + 1] = ink[1]; px[i + 2] = ink[2];
        px[i + 3] = alpha[Math.max(0, Math.min(255, Math.round(s.data[col + r] - local[r])))];
      }
    }
    g.putImageData(img, 0, 0);
    out.push({ canvas, f0, n });
  }
  return out;
}
function rgbOf(color: string): [number, number, number] {
  const c = document.createElement('canvas'); c.width = c.height = 1;
  const g = c.getContext('2d')!;
  g.fillStyle = color; g.fillRect(0, 0, 1, 1);
  const d = g.getImageData(0, 0, 1, 1).data;
  return [d[0], d[1], d[2]];
}

/**
 * The shown tracks as a piano roll on the recording's clock. Wheel scrolls pitch, Shift+wheel time,
 * Ctrl+wheel zooms time and Alt+wheel zooms rows, both around the pointer; the middle button pans.
 * Holding a key auditions its pitch; clicking a note plays it and moves playback to it.
 */
export function PianoRoll({ notes, color, barSecs, duration, time, playing, onSeek, envelope, envelopeLabel, beatSecs, tools, viewKey }: Props) {
  const box = useRef<HTMLDivElement>(null);
  const canvas = useRef<HTMLCanvasElement>(null);
  const audition = useRef<Audition | null>(null);
  const [size, setSize] = useState({ w: 0, h: 0 });
  // The view outlives a remount (the edited score reloads after every note edit), so an edit keeps the zoom.
  const [pxPerSec, setPxPerSec] = useState(() => {
    if (kept.key !== (viewKey ?? '')) Object.assign(kept, VIEW, { key: viewKey ?? '' });
    return kept.pxPerSec;
  });
  const [rowH, setRowH] = useState(kept.rowH);
  const [scroll, setScroll] = useState(kept.scroll);  // x in seconds at the left edge, y in pixels
  const [height, setHeight] = useState(() => { try { return Number(localStorage.getItem('bs.rollHeight')) || 260; } catch { return 260; } });
  useEffect(() => { try { localStorage.setItem('bs.rollHeight', String(Math.round(height))); } catch { /* storage off */ } }, [height]);
  const [held, setHeld] = useState<number | null>(null);
  const [picked, setPicked] = useState<RollNote | null>(null);
  const holdUntil = useRef(0);
  const gesture = useRef<{
    kind: 'pan' | 'key' | 'bar' | 'draw' | 'move'; id: number; x: number; y: number;
    bar?: number; shift?: boolean; note?: RollNote; moved?: boolean; start?: number; pitch?: number;
  } | null>(null);
  const [drawing, setDrawing] = useState(kept.drawing);
  useEffect(() => { Object.assign(kept, { pxPerSec, rowH, scroll, drawing }); }, [pxPerSec, rowH, scroll, drawing]);
  const [div, setDiv] = useState(() => stored('bs.rollDiv', 4));
  useEffect(() => store('bs.rollDiv', div), [div]);
  const [contrast, setContrast] = useState(() => stored('bs.rollContrast', 0.55));
  useEffect(() => store('bs.rollContrast', contrast), [contrast]);
  const [draft, setDraft] = useState<Draft | null>(null);
  const [hoverBar, setHoverBar] = useState<number | null>(null);
  // What Ctrl+Z in the roll undoes: a bar-line move here, or a note edit (the page's score undo).
  const undoKinds = useRef<('bar' | 'note')[]>([]);
  const spectrum = tools?.spectrumOn ? tools.spectrum : null;
  const [tiles, setTiles] = useState<Tile[]>([]);
  useEffect(() => {
    if (!spectrum || !canvas.current) { setTiles([]); return; }
    const ink = getComputedStyle(canvas.current).getPropertyValue('--ink').trim() || '#222';
    setTiles(spectrumTiles(spectrum, rgbOf(ink), contrast));
  }, [spectrum, contrast]);
  const canEdit = !!tools && drawing && tools.editTrack != null && !tools.busy;

  const drumMode = notes.length > 0 && notes.every((n) => n.drum);
  const shown = useMemo(() => (drumMode ? notes : notes.filter((n) => !n.drum)), [notes, drumMode]);
  // Rows top to bottom: pitches high to low, or the kit pieces in staff order.
  const rows = useMemo(() => {
    if (drumMode) {
      const used = [...new Set(shown.map((n) => n.pitch))];
      return used.sort((a, b) => (DRUM_ORDER.get(a) ?? 99) - (DRUM_ORDER.get(b) ?? 99) || b - a);
    }
    let lo = 127, hi = 0;
    for (const n of shown) { lo = Math.min(lo, n.pitch); hi = Math.max(hi, n.pitch); }
    if (lo > hi) { lo = 48; hi = 72; }
    lo = Math.max(0, lo - 4); hi = Math.min(127, hi + 4);
    return Array.from({ length: hi - lo + 1 }, (_, i) => hi - i);
  }, [shown, drumMode]);
  const rowOf = useMemo(() => new Map(rows.map((p, i) => [p, i])), [rows]);
  const rowHeight = drumMode ? Math.max(rowH, 14) : rowH;
  const keysW = drumMode ? 92 : 44;
  const gridW = Math.max(0, size.w - keysW);
  const top = RULER + (envelope ? WAVE : 0);
  const gridH = Math.max(0, size.h - top);
  const contentH = rows.length * rowHeight;
  const maxY = Math.max(0, contentH - gridH);
  const minPx = gridW > 0 && duration > 0 ? Math.max(MIN_PX, gridW / duration) : MIN_PX;
  const clampX = useCallback((x: number, pps: number) => Math.max(0, Math.min(Math.max(0, duration - gridW / pps), x)), [duration, gridW]);
  const longest = useMemo(() => shown.reduce((m, n) => Math.max(m, n.end - n.start), 0), [shown]);

  useLayoutEffect(() => {
    const el = box.current;
    if (!el) return;
    const ro = new ResizeObserver(() => setSize({ w: el.clientWidth, h: el.clientHeight }));
    ro.observe(el);
    return () => ro.disconnect();
  }, []);
  useEffect(() => () => { audition.current?.dispose(); audition.current = null; }, []);
  const synth = () => (audition.current ??= new Audition());

  // Open on the middle of what is played.
  const centred = useRef(kept.centred);
  useLayoutEffect(() => {
    if (centred.current || !gridH || !shown.length) return;
    centred.current = kept.centred = true;
    if (drumMode) return;
    const sorted = shown.map((n) => n.pitch).sort((a, b) => a - b);
    const mid = rowOf.get(sorted[sorted.length >> 1]) ?? 0;
    setScroll((s) => ({ ...s, y: Math.max(0, Math.min(maxY, mid * rowHeight - gridH / 2)) }));
  }, [gridH, shown, drumMode, rowOf, rowHeight, maxY]);
  useEffect(() => { setScroll((s) => (s.y > maxY ? { ...s, y: maxY } : s)); }, [maxY]);
  useEffect(() => { if (pxPerSec < minPx) setPxPerSec(minPx); }, [minPx, pxPerSec]);

  // Follow playback page by page, unless the view was moved by hand a moment ago.
  useEffect(() => {
    if (!gridW || gesture.current?.kind === 'pan' || performance.now() < holdUntil.current) return;
    const left = scroll.x, right = left + gridW / pxPerSec;
    if (time < left || time > left + (right - left) * 0.9) {
      const next = clampX(time - (gridW / pxPerSec) * (playing ? 0.1 : 0.3), pxPerSec);
      if (Math.abs(next - scroll.x) > 1e-3) setScroll((s) => ({ ...s, x: next }));
    }
  }, [time, playing, gridW, pxPerSec, scroll.x, clampX]);

  // Draw.
  useEffect(() => {
    const c = canvas.current;
    if (!c || !size.w || !size.h) return;
    const dpr = window.devicePixelRatio || 1;
    if (c.width !== Math.round(size.w * dpr) || c.height !== Math.round(size.h * dpr)) {
      c.width = Math.round(size.w * dpr); c.height = Math.round(size.h * dpr);
    }
    const g = c.getContext('2d')!;
    g.setTransform(dpr, 0, 0, dpr, 0, 0);
    const css = getComputedStyle(c);
    const v = (name: string, fallback: string) => css.getPropertyValue(name).trim() || fallback;
    const ink = v('--ink', '#eee'), faint = v('--faint', '#888'), line = v('--line', '#333'), line2 = v('--line-2', '#444');
    const panel = v('--panel', '#1e1b26'), bg = v('--bg', '#0f0e13'), lowC = v('--low', '#ffb870'), accent = v('--accent', '#cdb4ff');
    g.clearRect(0, 0, size.w, size.h);
    // Readable from the page for checks: where a time and a pitch are drawn.
    (c as unknown as { view: object }).view = { x: scroll.x, y: scroll.y, pxPerSec, rowHeight, keysW, top, high: rows[0], bars: barSecs };
    const X = (t: number) => keysW + (t - scroll.x) * pxPerSec;
    const Y = (row: number) => top + row * rowHeight - scroll.y;
    const firstRow = Math.max(0, Math.floor(scroll.y / rowHeight)), lastRow = Math.min(rows.length - 1, Math.ceil((scroll.y + gridH) / rowHeight));

    // Grid rows.
    g.save();
    g.beginPath(); g.rect(keysW, top, gridW, gridH); g.clip();
    g.fillStyle = bg; g.fillRect(keysW, top, gridW, gridH);
    for (let r = firstRow; r <= lastRow; r++) {
      const p = rows[r], y = Y(r);
      if (!drumMode && isBlack(p)) { g.fillStyle = panel; g.fillRect(keysW, y, gridW, rowHeight); }
      g.fillStyle = !drumMode && p % 12 === 0 ? line2 : line;
      g.fillRect(keysW, Math.round(y + rowHeight) - 0.5, gridW, drumMode || p % 12 === 0 ? 1 : 0.5);
    }
    if (held != null && rowOf.has(held)) { g.fillStyle = accent; g.globalAlpha = 0.16; g.fillRect(keysW, Y(rowOf.get(held)!), gridW, rowHeight); g.globalAlpha = 1; }
    const t0 = scroll.x, t1 = scroll.x + gridW / pxPerSec;
    // The recording's spectrum: a bright ridge on a row is that pitch sounding.
    if (spectrum && !drumMode && rows.length) {
      const edge = (q: number) => top - scroll.y + (rows[0] + 0.5 - q) * rowHeight;
      const y0 = edge(spectrum.low + (spectrum.rows - 0.5) / spectrum.per), h = (spectrum.rows / spectrum.per) * rowHeight;
      g.imageSmoothingEnabled = true;
      for (const tile of tiles) {
        const a = (tile.f0 - 0.5) / spectrum.fps, b = a + tile.n / spectrum.fps;
        if (b < t0 || a > t1) continue;
        g.drawImage(tile.canvas, X(a), y0, (tile.n / spectrum.fps) * pxPerSec, h);
      }
    }
    // Beats, then their subdivisions while drawing, when they are far enough apart to read.
    if (beatSecs?.length) {
      let lo = lastBefore(beatSecs, t0);
      const gap = beatSecs.length > 1 ? (beatSecs[Math.min(beatSecs.length - 1, lo + 1)] - beatSecs[lo]) * pxPerSec : 0;
      if (gap >= 10) {
        g.fillStyle = spectrum ? line2 : line; g.globalAlpha = 0.9;
        for (; lo < beatSecs.length && beatSecs[lo] <= t1; lo++) {
          const a = beatSecs[lo], b = beatSecs[lo + 1];
          g.fillRect(Math.round(X(a)), top, 1, gridH);
          if (canEdit && b != null && (gap / div) >= 7) {
            g.globalAlpha = 0.45;
            for (let k = 1; k < div; k++) g.fillRect(Math.round(X(a + ((b - a) * k) / div)), top, 1, gridH);
            g.globalAlpha = 0.9;
          }
        }
        g.globalAlpha = 1;
      }
    }
    // Bar lines; the one under the pointer or being dragged in the accent colour.
    const every = [1, 2, 4, 8, 16].find((s) => s * pxPerSec * 2 >= 24) ?? 32;
    const dragged = gesture.current?.kind === 'bar' ? gesture.current.bar : hoverBar;
    g.fillStyle = spectrum ? faint : line2;
    barSecs.forEach((t, i) => { if (t >= t0 && t <= t1 && i % Math.max(1, every / 2) === 0) g.fillRect(Math.round(X(t)), top, 1, gridH); });
    if (dragged != null && barSecs[dragged] != null) { g.fillStyle = accent; g.fillRect(Math.round(X(barSecs[dragged])) - 1, 0, 2, size.h); }
    // Notes.
    let i = 0, lo = 0, hi = shown.length;
    while (lo < hi) { const mid = (lo + hi) >> 1; if (shown[mid].start < t0 - longest) lo = mid + 1; else hi = mid; }
    for (i = lo; i < shown.length && shown[i].start <= t1; i++) {
      const n = shown[i];
      if (n.end < t0) continue;
      const row = rowOf.get(n.pitch);
      if (row == null || row < firstRow - 1 || row > lastRow + 1) continue;
      const x = X(n.start), w = drumMode ? Math.max(4, Math.min(10, rowHeight * 0.7)) : Math.max(3, (n.end - n.start) * pxPerSec - 1);
      const y = Y(row) + 1, h = rowHeight - 2;
      // Confident notes are solid; low-confidence ones are hollow, ringed in the low colour.
      g.beginPath();
      if (drumMode) { g.moveTo(x, y); g.lineTo(x + w, y + h / 2); g.lineTo(x, y + h); g.closePath(); }
      else g.roundRect(x, y, w, h, Math.min(3, h / 3));
      g.fillStyle = color(n.track);
      g.globalAlpha = (n.low ? 0.3 : n === picked ? 1 : 0.88) * (canEdit && n.track !== tools!.editTrack ? 0.35 : 1);
      g.fill();
      g.globalAlpha = 1;
      if (n.low) { g.strokeStyle = lowC; g.lineWidth = 1.25; g.stroke(); }
      if (n === picked) { g.strokeStyle = ink; g.lineWidth = 1.5; g.strokeRect(x - 1, y - 1, w + 2, h + 2); }
    }
    // The note being drawn or moved.
    if (draft && rowOf.has(draft.pitch)) {
      const x = X(draft.start), y = Y(rowOf.get(draft.pitch)!) + 1;
      g.beginPath(); g.roundRect(x, y, Math.max(3, (draft.end - draft.start) * pxPerSec - 1), rowHeight - 2, Math.min(3, rowHeight / 3));
      g.fillStyle = tools?.editTrack != null ? color(tools.editTrack) : accent; g.globalAlpha = 0.5; g.fill(); g.globalAlpha = 1;
      g.setLineDash([3, 2]); g.strokeStyle = ink; g.lineWidth = 1.25; g.stroke(); g.setLineDash([]);
    }
    // Playhead.
    if (time >= t0 && time <= t1) { g.fillStyle = accent; g.fillRect(Math.round(X(time)) - 1, top, 2, gridH); }
    g.restore();

    // Ruler: bar numbers.
    g.fillStyle = panel; g.fillRect(0, 0, size.w, RULER);
    g.fillStyle = line; g.fillRect(0, RULER - 1, size.w, 1);
    g.save(); g.beginPath(); g.rect(keysW, 0, gridW, RULER); g.clip();
    g.font = '10px "Segoe UI", system-ui, sans-serif'; g.textBaseline = 'middle'; g.fillStyle = faint;
    barSecs.forEach((t, b) => {
      if (t < t0 - 2 || t > t1 || b % every) return;
      const x = Math.round(X(t));
      g.fillRect(x, RULER - 6, 1, 6);
      g.fillText(String(b + 1), x + 3, RULER / 2);
    });
    if (time >= t0 && time <= t1) {
      const x = X(time); g.fillStyle = accent;
      g.beginPath(); g.moveTo(x - 5, 0); g.lineTo(x + 5, 0); g.lineTo(x, 7); g.fill();
    }
    g.restore();

    // The recording, at the same zoom: transients line up with the hits above them.
    if (envelope) {
      g.fillStyle = bg; g.fillRect(0, RULER, size.w, WAVE);
      g.save(); g.beginPath(); g.rect(keysW, RULER, gridW, WAVE); g.clip();
      const mid = RULER + WAVE / 2, amp = (WAVE / 2 - 3) / Math.max(envelope.peak, 1e-6);
      g.fillStyle = faint;
      const n = envelope.min.length;
      for (let px = 0; px < gridW; px++) {
        const a = Math.floor((t0 + px / pxPerSec) * envelope.rate), b = Math.max(a + 1, Math.floor((t0 + (px + 1) / pxPerSec) * envelope.rate));
        if (a >= n || b <= 0) continue;
        let lo = Infinity, hi = -Infinity;
        for (let k = Math.max(0, a); k < Math.min(n, b); k++) { if (envelope.min[k] < lo) lo = envelope.min[k]; if (envelope.max[k] > hi) hi = envelope.max[k]; }
        if (!Number.isFinite(lo)) continue;
        const y0 = mid - hi * amp, y1 = mid - lo * amp;
        g.fillRect(keysW + px, y0, 1, Math.max(1, y1 - y0));
      }
      g.fillStyle = line2;
      barSecs.forEach((t, i) => { if (t >= t0 && t <= t1 && i % Math.max(1, every / 2) === 0) g.fillRect(Math.round(X(t)), RULER, 1, WAVE); });
      if (time >= t0 && time <= t1) { g.fillStyle = accent; g.fillRect(Math.round(X(time)) - 1, RULER, 2, WAVE); }
      g.restore();
      g.fillStyle = line; g.fillRect(0, top - 1, size.w, 1);
      if (envelopeLabel) {
        g.fillStyle = faint; g.font = '11px "Segoe UI", system-ui, sans-serif'; g.textBaseline = 'middle';
        g.fillText(envelopeLabel, 8, RULER + WAVE / 2);
      }
    }

    // Keys / kit names.
    g.save(); g.beginPath(); g.rect(0, top, keysW, gridH); g.clip();
    g.font = `${Math.max(8, Math.min(11, rowHeight - 2))}px "Segoe UI", system-ui, sans-serif`; g.textBaseline = 'middle';
    for (let r = firstRow; r <= lastRow; r++) {
      const p = rows[r], y = Y(r);
      if (drumMode) {
        g.fillStyle = p === held ? accent : panel; g.fillRect(0, y, keysW, rowHeight);
        g.fillStyle = p === held ? v('--accent-ink', '#000') : ink;
        const name = DRUM_NAME.get(p);
        g.fillText(name ? t(name) : t('review.drumPercN', { n: p }), 8, y + rowHeight / 2);
      } else {
        const black = isBlack(p);
        g.fillStyle = p === held ? accent : black ? '#2a2630' : '#ebe7f0'; g.fillRect(0, y, black ? keysW * 0.62 : keysW, rowHeight);
        if (black) { g.fillStyle = '#ebe7f0'; g.fillRect(keysW * 0.62, y, keysW * 0.38, rowHeight); }
        if (p % 12 === 0 && rowHeight >= 7) { g.fillStyle = '#4a4358'; g.fillText(pitchName(p), keysW - 26, y + rowHeight / 2); }
      }
      g.fillStyle = line2; g.fillRect(0, Math.round(y + rowHeight) - 0.5, keysW, 0.5);
    }
    g.restore();
    g.fillStyle = line; g.fillRect(keysW - 1, 0, 1, size.h);
  }, [size, scroll, pxPerSec, rowHeight, rows, rowOf, shown, longest, barSecs, time, color, keysW, gridW, gridH, top, drumMode, held, picked, envelope, envelopeLabel,
    spectrum, tiles, beatSecs, canEdit, div, draft, hoverBar, tools]);

  // Wheel needs a non-passive listener so Ctrl+wheel does not zoom the page.
  const view = useRef({ pxPerSec, rowHeight, scroll, keysW, gridH, maxY, minPx, clampX, rowsLen: rows.length, top });
  view.current = { pxPerSec, rowHeight, scroll, keysW, gridH, maxY, minPx, clampX, rowsLen: rows.length, top };
  useEffect(() => {
    const el = box.current;
    if (!el) return;
    const wheel = (e: WheelEvent) => {
      e.preventDefault();
      const s = view.current, r = el.getBoundingClientRect();
      const scale = e.deltaMode === 1 ? 16 : e.deltaMode === 2 ? el.clientHeight : 1;
      const dy = e.deltaY * scale, dx = e.deltaX * scale;
      holdUntil.current = performance.now() + 2500;
      if (e.ctrlKey || e.metaKey) {  // time zoom around the pointer
        const px = Math.max(0, e.clientX - r.left - s.keysW);
        const at = s.scroll.x + px / s.pxPerSec;
        const next = Math.max(s.minPx, Math.min(MAX_PX, s.pxPerSec * Math.exp(-Math.max(-200, Math.min(200, dy)) * 0.003)));
        const x = s.clampX(at - px / next, next);
        s.pxPerSec = next; s.scroll = { ...s.scroll, x };  // later events of one burst build on this one
        setPxPerSec(next);
        setScroll((c) => ({ ...c, x }));
      } else if (e.altKey) {  // row zoom around the pointer
        const py = Math.max(0, e.clientY - r.top - s.top);
        const row = (s.scroll.y + py) / s.rowHeight;
        const next = Math.max(5, Math.min(28, Math.round(s.rowHeight * Math.exp(-Math.max(-200, Math.min(200, dy)) * 0.003) * 4) / 4));
        const y = Math.max(0, Math.min(Math.max(0, s.rowsLen * next - s.gridH), row * next - py));
        s.rowHeight = next; s.scroll = { ...s.scroll, y };
        setRowH(next);
        setScroll((c) => ({ ...c, y }));
      } else if (e.shiftKey || Math.abs(dx) > Math.abs(dy)) {
        const d = e.shiftKey ? dy || dx : dx;
        setScroll((c) => ({ ...c, x: s.clampX(c.x + d / s.pxPerSec, s.pxPerSec) }));
      } else {
        setScroll((c) => ({ ...c, y: Math.max(0, Math.min(s.maxY, c.y + dy)) }));
      }
    };
    el.addEventListener('wheel', wheel, { passive: false });
    return () => el.removeEventListener('wheel', wheel);
  }, []);

  const hitTest = (clientX: number, clientY: number) => {
    const r = box.current!.getBoundingClientRect();
    const x = clientX - r.left, y = clientY - r.top;
    const row = Math.floor((y - top + scroll.y) / rowHeight);
    const pitch = y >= top && row >= 0 && row < rows.length ? rows[row] : null;
    return { x, y, pitch, sec: scroll.x + (x - keysW) / pxPerSec };
  };
  const play = (pitch: number, seconds?: number) => {
    if (drumMode) synth().hit(pitch); else synth().tone(pitch, seconds);
  };
  // The bar line within a few pixels of x (never the first), while bars are far enough apart to grab.
  const barNear = (x: number) => {
    if (!tools || barSecs.length < 2) return null;
    const sec = scroll.x + (x - keysW) / pxPerSec, i = lastBefore(barSecs, sec);
    let best: number | null = null, dist = 6;
    for (const j of [i, i + 1]) {
      if (j < 1 || j >= barSecs.length) continue;
      const gapPx = (barSecs[j] - barSecs[j - 1]) * pxPerSec, d = Math.abs((barSecs[j] - sec) * pxPerSec);
      if (gapPx >= 12 && d <= dist) { best = j; dist = d; }
    }
    return best;
  };
  const snap = (sec: number) => (tools ? tools.snap(sec, div) : sec);
  const edit = (kind: 'note', run: Promise<boolean>) => {
    void run.then((ok) => { if (ok) undoKinds.current.push(kind); }).finally(() => setDraft(null));
  };
  const noteAt = (sec: number, pitch: number) => {
    const tol = (drumMode ? 8 : 2) / pxPerSec;
    let best: RollNote | null = null;
    for (const n of shown) {
      if (n.start > sec + tol) break;
      if (n.pitch !== pitch) continue;
      const end = drumMode ? n.start + tol : n.end;
      if (sec >= n.start - tol && sec <= end) best = n;
    }
    return best;
  };

  return (<div className="proll-wrap" style={{ height }}>
    <div className="proll-grip" role="separator" aria-orientation="horizontal" aria-label={t('review.rollResize')} title={t('review.rollResizeTip')}
      onPointerDown={(e) => {
        e.currentTarget.setPointerCapture(e.pointerId);
        const y0 = e.clientY, h0 = height;
        const move = (ev: PointerEvent) => setHeight(Math.max(120, Math.min(window.innerHeight * 0.7, h0 - (ev.clientY - y0))));
        const up = () => { window.removeEventListener('pointermove', move); window.removeEventListener('pointerup', up); };
        window.addEventListener('pointermove', move);
        window.addEventListener('pointerup', up);
      }} />
    {tools && <div className="proll-tools" role="toolbar" aria-label={t('timeline.tools')}>
      <button type="button" className={`tbtn sm ${drawing ? 'on' : ''}`} aria-pressed={drawing} disabled={tools.editTrack == null}
        onClick={() => setDrawing(!drawing)} title={tools.editTrack == null ? t('timeline.drawNoTrack') : t('timeline.drawTitle')}>
        <I.edit size={14} /><span>{t('timeline.draw')}</span></button>
      <label className="proll-field" title={t('timeline.snapTitle')}>
        <I.target size={14} />
        <select aria-label={t('timeline.snapTitle')} value={div} onChange={(e) => setDiv(Number(e.target.value))}>
          {ROLL_DIVS.map((d) => <option key={d} value={d}>{DIV_LABEL[d]}</option>)}
        </select>
      </label>
      <span className="proll-sep" />
      <button type="button" className={`tbtn sm ${tools.spectrumOn ? 'on' : ''}`} aria-pressed={tools.spectrumOn}
        onClick={() => tools.setSpectrumOn(!tools.spectrumOn)} title={t('timeline.spectrumTitle')}>
        <I.contrast size={14} /><span>{t('timeline.spectrum')}</span></button>
      {tools.spectrumOn && <>
        <select aria-label={t('timeline.channel')} title={t('timeline.channel')} value={tools.channel} disabled={!tools.stereo}
          onChange={(e) => tools.setChannel(e.target.value as SpectrumChannel)}>
          {CHANNELS.map((c) => <option key={c} value={c}>{t(CHANNEL_KEY[c])}</option>)}
        </select>
        <input type="range" className="proll-contrast" min={0.2} max={0.95} step={0.05} value={contrast}
          aria-label={t('timeline.contrast')} title={t('timeline.contrast')} onChange={(e) => setContrast(Number(e.target.value))} />
        {tools.spectrumState === 'loading' && <span className="proll-note" role="status">{t('timeline.spectrumLoading')}</span>}
        {tools.spectrumState === 'error' && <span className="proll-note bad" role="alert">{t('timeline.spectrumError')}</span>}
      </>}
      <span className="spacer" />
      <span className="proll-note" title={t('timeline.barHintLong')}>{tools.busy ? t('timeline.saving') : t('timeline.barHint')}</span>
    </div>}
    <div className="proll" ref={box} tabIndex={0} role="application"
      aria-label={t('review.rollLabel')}
      onPointerDown={(e) => {
        const el = e.currentTarget;
        el.focus({ preventScroll: true });
        const hit = hitTest(e.clientX, e.clientY);
        if (e.button === 1) {
          e.preventDefault();
          gesture.current = { kind: 'pan', id: e.pointerId, x: e.clientX, y: e.clientY };
          el.setPointerCapture(e.pointerId);
          el.classList.add('panning');
          return;
        }
        if (e.button !== 0) return;
        if (hit.x < keysW) {
          if (hit.pitch == null) return;
          gesture.current = { kind: 'key', id: e.pointerId, x: e.clientX, y: e.clientY };
          el.setPointerCapture(e.pointerId);
          setHeld(hit.pitch);
          play(hit.pitch);
          return;
        }
        if (hit.y < RULER && tools) {
          const bar = barNear(hit.x);
          if (bar != null) {
            gesture.current = { kind: 'bar', id: e.pointerId, x: e.clientX, y: e.clientY, bar, shift: e.shiftKey };
            el.setPointerCapture(e.pointerId);
            holdUntil.current = performance.now() + 2500;
            return;
          }
        }
        if (hit.y < top) { onSeek(Math.max(0, hit.sec)); return; }
        const note = hit.pitch == null ? null : noteAt(hit.sec, hit.pitch);
        setPicked(note);
        if (canEdit && hit.pitch != null && (!note || note.track === tools!.editTrack)) {
          el.setPointerCapture(e.pointerId);
          holdUntil.current = performance.now() + 2500;
          if (note) {
            gesture.current = { kind: 'move', id: e.pointerId, x: e.clientX, y: e.clientY, note };
            play(note.pitch, Math.min(1.5, Math.max(0.25, note.end - note.start)));
            return;
          }
          // An empty spot: the ridge nearest the click, starting on the grid, as long as it rings.
          const start = snap(Math.max(0, hit.sec));
          const found = spectrum ? peakNote(spectrum, start, hit.pitch) : { pitch: hit.pitch, end: start + 0.25 };
          gesture.current = { kind: 'draw', id: e.pointerId, x: e.clientX, y: e.clientY, start, pitch: found.pitch };
          setDraft({ start, end: Math.max(snap(found.end), start + 0.05), pitch: found.pitch });
          play(found.pitch, 0.4);
          return;
        }
        if (note) { play(note.pitch, Math.min(1.5, Math.max(0.25, note.end - note.start))); onSeek(note.start); }
        else onSeek(Math.max(0, hit.sec));
      }}
      onPointerMove={(e) => {
        const gst = gesture.current;
        if (!gst || gst.id !== e.pointerId) {
          if (!gst && tools) {
            const hit = hitTest(e.clientX, e.clientY);
            const bar = hit.y < RULER ? barNear(hit.x) : null;
            if (bar !== hoverBar) setHoverBar(bar);
            e.currentTarget.style.cursor = bar != null ? 'ew-resize' : canEdit && hit.y >= top && hit.x >= keysW ? 'copy' : '';
          }
          return;
        }
        if (gst.kind === 'bar' || gst.kind === 'draw' || gst.kind === 'move') {
          const hit = hitTest(e.clientX, e.clientY);
          if (!gst.moved && Math.abs(e.clientX - gst.x) < 4 && Math.abs(e.clientY - gst.y) < 4) return;
          gst.moved = true;
          holdUntil.current = performance.now() + 2500;
          if (gst.kind === 'bar') { gst.shift ||= e.shiftKey; tools!.moveBar(gst.bar!, Math.max(0, hit.sec), gst.shift, false); }
          else if (gst.kind === 'draw') setDraft({ start: gst.start!, end: Math.max(snap(hit.sec), gst.start! + 0.05), pitch: gst.pitch! });
          else {
            const n = gst.note!, start = snap(Math.max(0, n.start + (e.clientX - gst.x) / pxPerSec));
            const pitch = Math.max(0, Math.min(127, n.pitch - Math.round((e.clientY - gst.y) / rowHeight)));
            setDraft({ start, end: start + (n.end - n.start), pitch });
          }
          return;
        }
        if (gst.kind === 'pan') {
          const s = view.current;
          setScroll((c) => ({
            x: s.clampX(c.x - (e.clientX - gst.x) / s.pxPerSec, s.pxPerSec),
            y: Math.max(0, Math.min(s.maxY, c.y - (e.clientY - gst.y))),
          }));
          gst.x = e.clientX; gst.y = e.clientY;
          holdUntil.current = performance.now() + 2500;
        } else {
          const { pitch } = hitTest(e.clientX, e.clientY);
          if (pitch != null && pitch !== held) { setHeld(pitch); play(pitch); }
        }
      }}
      onPointerUp={(e) => {
        const gst = gesture.current;
        if (!gst || gst.id !== e.pointerId) return;
        gesture.current = null;
        e.currentTarget.classList.remove('panning');
        if (gst.kind === 'key') { audition.current?.stop(); setHeld(null); }
        if (gst.kind === 'bar') {
          if (gst.moved) { tools!.moveBar(gst.bar!, Math.max(0, hitTest(e.clientX, e.clientY).sec), !!gst.shift || e.shiftKey, true); undoKinds.current.push('bar'); }
          else onSeek(barSecs[gst.bar!]);
        }
        if (gst.kind === 'draw' && draft) {
          edit('note', tools!.addNote(draft.start, draft.end, draft.pitch, div));
        }
        if (gst.kind === 'move') {
          const n = gst.note!;
          if (gst.moved && draft && (draft.pitch !== n.pitch || Math.abs(draft.start - n.start) > 1e-3)) {
            edit('note', tools!.moveNote(n, draft.start, draft.pitch, div));
          } else { setDraft(null); onSeek(n.start); }
        }
      }}
      onKeyDown={(e) => {
        if (!tools) return;
        if ((e.key === 'Delete' || e.key === 'Backspace') && canEdit && picked && picked.track === tools.editTrack) {
          e.preventDefault();
          const note = picked;
          setPicked(null);
          edit('note', tools.deleteNote(note));
        } else if ((e.ctrlKey || e.metaKey) && !e.shiftKey && e.key.toLowerCase() === 'z' && undoKinds.current.at(-1) === 'bar') {
          // A bar-line move is undone here; a note edit falls through to the page's score undo.
          e.preventDefault();
          if (tools.undoBar()) undoKinds.current.pop();
        } else if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === 'z') undoKinds.current.pop();
        else if (!e.ctrlKey && !e.metaKey && !e.altKey && (e.key === 'd' || e.key === 'D')) { e.preventDefault(); setDrawing((on) => !on); }
      }}
      onPointerCancel={() => { gesture.current = null; audition.current?.stop(); setHeld(null); setDraft(null); box.current?.classList.remove('panning'); }}
      onPointerLeave={() => setHoverBar(null)}
      onAuxClick={(e) => e.preventDefault()}>
      <canvas ref={canvas} />
      {!shown.length && <div className="proll-empty">{t('review.rollEmpty')}</div>}
    </div>
  </div>);
}
