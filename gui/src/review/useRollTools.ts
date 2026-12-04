import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { api, Alignment, AlignmentAnchor, CorrectionAdd, CorrectionBar } from '../shared/api';
import { t } from '../shared/i18n';
import type { RollNote, RollTools } from './PianoRoll';
import { loadSpectrum, Spectrum, SpectrumChannel } from './spectrumApi';

const TPB = 960;  // ticks per quarter note (alphaTab)

/** The score↔recording mapping the page draws with (see ScoreView buildMap). */
export type GridMap = { ticks: number[]; secs: number[]; barTicks: number[]; barDen: number[] };

function lastAtOrBefore(list: number[], v: number): number {
  let lo = 0, hi = list.length - 1, ans = 0;
  while (lo <= hi) { const mid = (lo + hi) >> 1; if (list[mid] <= v) { ans = mid; lo = mid + 1; } else hi = mid - 1; }
  return ans;
}
function interp(xs: number[], ys: number[], x: number): number {
  const n = xs.length - 1;
  if (x <= xs[0]) return ys[0];
  if (x >= xs[n]) return ys[n];
  const i = Math.min(lastAtOrBefore(xs, x), n - 1);
  return ys[i] + ((x - xs[i]) * (ys[i + 1] - ys[i])) / (xs[i + 1] - xs[i]);
}
const toSec = (m: GridMap, tick: number) => interp(m.ticks, m.secs, tick);
const toTick = (m: GridMap, sec: number) => interp(m.secs, m.ticks, sec);
const endTick = (m: GridMap) => m.ticks[m.ticks.length - 1];
const barEnd = (m: GridMap, bar: number) => m.barTicks[bar + 1] ?? endTick(m);
const beatOf = (tick: number) => Math.round((tick / TPB) * 1e6) / 1e6;
const ms = (s: number) => Math.round(s * 1000) / 1000;
const gcd = (a: number, b: number): number => (b ? gcd(b, a % b) : a);
const q = (ticks: number) => { const d = gcd(ticks, TPB) || 1; return `${ticks / d}/${TPB / d}`; };

/** Every beat start in seconds, bar lines included. */
export function beatSeconds(m: GridMap): number[] {
  const out: number[] = [];
  m.barTicks.forEach((start, i) => {
    const unit = (TPB * 4) / (m.barDen[i] || 4), end = barEnd(m, i);
    for (let tick = start; tick < end - 1; tick += unit) out.push(toSec(m, tick));
  });
  return out;
}

/** The tick on the grid (div per quarter, counted from the bar line) nearest a tick. */
function snapTick(m: GridMap, tick: number, div: number): number {
  const bar = lastAtOrBefore(m.barTicks, tick), start = m.barTicks[bar], step = TPB / div;
  const snapped = start + Math.round((tick - start) / step) * step;
  return Math.max(0, Math.min(endTick(m), snapped));
}

// A pitch on a TAB track: the lowest fret that reaches it, on the string nearest the middle on ties.
function tabSound(tuning: number[], pitch: number): { string: number; fret: number } | null {
  let best: { string: number; fret: number } | null = null;
  tuning.forEach((open, i) => {
    const fret = pitch - open;
    if (fret < 0 || fret > 24) return;
    if (!best || fret < best.fret) best = { string: i + 1, fret };
  });
  return best;
}

type Inputs = {
  projectId: string;
  enabled: boolean;
  map: GridMap | null;
  /** Seconds the recording is at now (for tapping downbeats), or null when it is not playing. */
  playingAt: () => number | null;
  saved: Alignment | null;
  setSaved: (a: Alignment) => void;
  offset: number;
  anchors: AlignmentAnchor[];
  setAnchors: (a: AlignmentAnchor[]) => void;
  /** The review track id that drawn notes go to, and its alphaTab index; null when nothing can be edited. */
  editTrack: { id: string; index: number } | null;
  spectrumSource: string;
  stereo: boolean;
  refresh: () => Promise<unknown>;
  notify: (text: string, tone?: 'warn') => void;
};

/**
 * The piano roll's 進階模式 tools: the spectrum under it, notes drawn and moved on the beat grid
 * through the corrections API, and bar lines moved by dragging or by tapping downbeats, stored as
 * alignment anchors (the same ones the 對齊 panel edits).
 */
export function useRollTools(p: Inputs): { tools: RollTools | null; beatSecs: number[]; tapDownbeat: () => boolean } {
  const { projectId, enabled, map } = p;
  const live = useRef(p);
  live.current = p;

  // --- spectrum ---
  const [spectrumOn, setSpectrumOnState] = useState(() => { try { return localStorage.getItem('bs.rollSpectrum') !== '0'; } catch { return true; } });
  const setSpectrumOn = useCallback((on: boolean) => {
    setSpectrumOnState(on);
    try { localStorage.setItem('bs.rollSpectrum', on ? '1' : '0'); } catch { /* storage off */ }
  }, []);
  const [channel, setChannel] = useState<SpectrumChannel>('mix');
  const cache = useRef(new Map<string, Spectrum>());
  const [spectrum, setSpectrum] = useState<{ key: string; data: Spectrum | null; state: RollTools['spectrumState'] } | null>(null);
  const key = `${projectId}|${p.spectrumSource}|${p.stereo ? channel : 'mix'}`;
  useEffect(() => {
    if (!enabled || !spectrumOn) return;
    const hit = cache.current.get(key);
    if (hit) { setSpectrum({ key, data: hit, state: 'ready' }); return; }
    setSpectrum({ key, data: null, state: 'loading' });
    const abort = new AbortController();
    loadSpectrum(projectId, p.spectrumSource, p.stereo ? channel : 'mix', abort.signal)
      .then((data) => { cache.current.set(key, data); setSpectrum({ key, data, state: 'ready' }); })
      .catch(() => { if (!abort.signal.aborted) setSpectrum({ key, data: null, state: 'error' }); });
    return () => abort.abort();
  }, [enabled, spectrumOn, key]);
  const current = spectrum?.key === key ? spectrum : null;

  // --- bar lines ---
  const undo = useRef<AlignmentAnchor[][]>([]);
  const drag = useRef<{ map: GridMap; anchors: AlignmentAnchor[] } | null>(null);
  const saving = useRef(Promise.resolve());
  const [busy, setBusy] = useState(0);
  const persist = useCallback((anchors: AlignmentAnchor[], bar?: number) => {
    saving.current = saving.current.then(async () => {
      const { saved, offset } = live.current;
      if (!saved) return;
      setBusy((n) => n + 1);
      try {
        const r = await api.saveAlignment(live.current.projectId, { score_hash: saved.score_hash, revision: saved.revision, offset, anchors });
        live.current.setSaved(r);
        if (bar != null) live.current.notify(t('timeline.gridSaved', { bar: bar + 1 }));
      } catch (e) {
        live.current.notify(t('timeline.gridFailed', { error: e instanceof Error ? e.message : String(e) }), 'warn');
      } finally { setBusy((n) => n - 1); }
    });
  }, []);

  const moveBar = useCallback((bar: number, sec: number, shift: boolean, done: boolean) => {
    const now = live.current;
    if (!now.map) return;
    drag.current ??= { map: now.map, anchors: now.anchors };
    const { map: m0, anchors: a0 } = drag.current;
    const at = (b: number) => toSec(m0, m0.barTicks[b]);
    const beat = beatOf(m0.barTicks[bar]);
    const before = at(bar - 1), after = bar + 1 < m0.barTicks.length ? at(bar + 1) : Infinity;
    const s = ms(Math.max(before + 0.05, shift ? sec : Math.min(after - 0.05, sec)));
    const delta = s - at(bar);
    let next = a0.filter((a) => a.beat !== beat);
    const pin = (b: number) => {
      const pb = beatOf(m0.barTicks[b]);
      if (!next.some((a) => a.beat === pb)) next.push({ beat: pb, seconds: ms(at(b)) });
    };
    pin(bar - 1);
    if (shift) next = next.map((a) => (a.beat > beat ? { ...a, seconds: ms(a.seconds + delta) } : a));
    else if (bar + 1 < m0.barTicks.length) pin(bar + 1);
    next.push({ beat, seconds: s });
    next.sort((a, b) => a.beat - b.beat);
    now.setAnchors(next);
    if (done) {
      undo.current.push(a0);
      drag.current = null;
      persist(next, bar);
    }
  }, [persist]);

  const undoBar = useCallback(() => {
    const prev = undo.current.pop();
    if (!prev) return false;
    live.current.setAnchors(prev);
    persist(prev);
    return true;
  }, [persist]);

  // A downbeat tapped while the recording plays: the nearest bar line goes to that moment.
  const tapTimer = useRef(0);
  const tapDownbeat = useCallback(() => {
    const now = live.current, sec = now.playingAt();
    if (!now.enabled || !now.map || sec == null || !now.saved) return false;
    const m = now.map, secs = m.barTicks.map((tick) => toSec(m, tick));
    let bar = lastAtOrBefore(secs, sec);
    if (bar + 1 < secs.length && secs[bar + 1] - sec < sec - secs[bar]) bar += 1;
    if (bar < 1 && secs.length > 1 && sec - secs[0] > (secs[1] - secs[0]) / 2) return false;
    const beat = beatOf(m.barTicks[bar]), s = ms(sec);
    // Anchors on the wrong side of the tap (the old grid there) give way to it.
    const next = now.anchors.filter((a) => a.beat !== beat && (a.beat < beat ? a.seconds < s - 0.05 : a.seconds > s + 0.05));
    next.push({ beat, seconds: s });
    next.sort((a, b) => a.beat - b.beat);
    undo.current.push(now.anchors);
    now.setAnchors(next);
    now.notify(t('timeline.tapped', { bar: bar + 1 }));
    window.clearTimeout(tapTimer.current);
    tapTimer.current = window.setTimeout(() => persist(live.current.anchors), 1200);
    return true;
  }, [persist]);
  useEffect(() => () => window.clearTimeout(tapTimer.current), []);
  useEffect(() => {
    if (!enabled) return;
    const onKey = (e: KeyboardEvent) => {
      if (e.repeat || e.ctrlKey || e.metaKey || e.altKey || e.defaultPrevented || (e.key !== 'b' && e.key !== 'B')) return;
      const tag = (e.target as HTMLElement | null)?.tagName;
      if (tag && ['INPUT', 'SELECT', 'TEXTAREA'].includes(tag)) return;
      if (tapDownbeat()) e.preventDefault();
    };
    window.addEventListener('keydown', onKey);
    return () => window.removeEventListener('keydown', onKey);
  }, [enabled, tapDownbeat]);

  // --- notes ---
  const failed = (key: 'timeline.addFailed' | 'timeline.moveFailed' | 'timeline.deleteFailed', e: unknown) => {
    live.current.notify(t(key, { error: e instanceof Error ? e.message : String(e) }), 'warn');
    return false;
  };
  const sound = (bar: CorrectionBar, pitch: number) => {
    if (bar.kind !== 'tab') return { pitch };
    const tab = tabSound(bar.tuning, pitch);
    if (!tab) throw new Error(t('timeline.outOfRange'));
    return tab;
  };
  const findNote = (bar: CorrectionBar, m: GridMap, note: RollNote, barIndex: number) => {
    const pos = (note.tick - m.barTicks[barIndex]) / TPB;
    const found = bar.notes.find((n) => n.pitch === note.pitch && Math.abs(n.pos_q - pos) < 1e-3);
    if (!found) throw new Error(t('timeline.noNote'));
    return found;
  };
  const save = (track: string, bar: number, data: CorrectionBar, change: { notes?: { index: number; pos_q?: string; dur_q?: string; pitch?: number; string?: number; fret?: number; voice?: number }[]; delete?: number[]; add?: CorrectionAdd[] }) =>
    api.saveCorrections(live.current.projectId, track, bar, {
      score_hash: data.score_hash, revision: data.revision, notes: (change.notes ?? []) as never, delete: change.delete, add: change.add,
    });
  // Where a note from tick a, length len, fits in its bar without breaking the first voice's rhythm:
  // on a chord that starts there it takes the chord's length, otherwise it ends at the next onset;
  // over a note still sounding it goes to the second voice.
  const fit = (data: CorrectionBar, m: GridMap, bar: number, a: number, len: number, skip?: number) => {
    const start = m.barTicks[bar], pos = (a - start) / TPB, room = barEnd(m, bar) - a;
    const first = data.notes.filter((n) => n.index !== skip && Math.max(1, n.voice) === 1);
    const chord = first.find((n) => Math.abs(n.pos_q - pos) < 1e-6);
    if (chord) return { dur: Math.min(room, Math.round(chord.dur_q * TPB)), voice: undefined };
    if (first.some((n) => n.pos_q < pos - 1e-6 && n.pos_q + n.dur_q > pos + 1e-6)) return { dur: Math.min(room, len), voice: 2 };
    const next = Math.min(...first.filter((n) => n.pos_q > pos).map((n) => Math.round(n.pos_q * TPB) + start), Infinity);
    return { dur: Math.min(room, len, next - a), voice: undefined };
  };
  // A note from tick a to tick b, cut at its bar's end, added to that bar; the second voice if the first refuses it.
  const addAt = async (track: string, m: GridMap, a: number, b: number, pitch: number) => {
    const bar = lastAtOrBefore(m.barTicks, a);
    const data = await api.corrections(live.current.projectId, track, bar);
    const { dur, voice } = fit(data, m, bar, a, b - a);
    const note = { ...sound(data, pitch), pos_q: q(a - m.barTicks[bar]), dur_q: q(dur) } as CorrectionAdd;
    try {
      await save(track, bar, data, { add: [voice ? { ...note, voice } : note] });
    } catch (e) {
      if (voice) throw e;
      await save(track, bar, data, { add: [{ ...note, dur_q: q(Math.min(b - a, barEnd(m, bar) - a)), voice: 2 }] });
    }
  };

  const addNote = useCallback(async (start: number, end: number, pitch: number, div: number) => {
    const { map: m, editTrack } = live.current;
    if (!m || !editTrack) return false;
    try {
      const a = snapTick(m, toTick(m, start), div);
      const b = Math.max(a + TPB / div, snapTick(m, toTick(m, end), div));
      await addAt(editTrack.id, m, a, b, pitch);
      await live.current.refresh();
      return true;
    } catch (e) { return failed('timeline.addFailed', e); }
  }, []);

  const moveNote = useCallback(async (note: RollNote, start: number, pitch: number, div: number) => {
    const { map: m, editTrack } = live.current;
    if (!m || !editTrack) return false;
    try {
      const from = lastAtOrBefore(m.barTicks, note.tick);
      const a = snapTick(m, toTick(m, start), div), length = Math.max(TPB / div, note.endTick - note.tick);
      const to = lastAtOrBefore(m.barTicks, a);
      const data = await api.corrections(live.current.projectId, editTrack.id, from);
      const old = findNote(data, m, note, from);
      if (to === from) {
        // A second-voice note keeps its own length; a first-voice one fits the first voice again.
        const { dur, voice } = old.voice >= 2 ? { dur: Math.min(length, barEnd(m, to) - a), voice: undefined } : fit(data, m, to, a, length, old.index);
        await save(editTrack.id, from, data, {
          notes: [{ index: old.index, pos_q: q(a - m.barTicks[to]), dur_q: q(dur), ...sound(data, pitch), ...(voice ? { voice } : {}) }],
        });
      } else {
        await save(editTrack.id, from, data, { delete: [old.index] });
        await addAt(editTrack.id, m, a, a + length, pitch);
      }
      await live.current.refresh();
      return true;
    } catch (e) { return failed('timeline.moveFailed', e); }
  }, []);

  const deleteNote = useCallback(async (note: RollNote) => {
    const { map: m, editTrack } = live.current;
    if (!m || !editTrack) return false;
    try {
      const bar = lastAtOrBefore(m.barTicks, note.tick);
      const data = await api.corrections(live.current.projectId, editTrack.id, bar);
      await save(editTrack.id, bar, data, { delete: [findNote(data, m, note, bar).index] });
      await live.current.refresh();
      return true;
    } catch (e) { return failed('timeline.deleteFailed', e); }
  }, []);

  const snap = useCallback((sec: number, div: number) => {
    const m = live.current.map;
    return m ? toSec(m, snapTick(m, toTick(m, sec), div)) : sec;
  }, []);

  const beatSecs = useMemo(() => (enabled && map ? beatSeconds(map) : []), [enabled, map]);
  const editIndex = p.editTrack?.index ?? null;
  const tools = useMemo<RollTools | null>(() => (!enabled ? null : {
    spectrum: current?.data ?? null, spectrumState: !spectrumOn ? 'off' : current?.state ?? 'loading', spectrumOn, setSpectrumOn,
    channel, setChannel, stereo: p.stereo, editTrack: editIndex, busy: busy > 0,
    snap, addNote, moveNote, deleteNote, moveBar, undoBar,
  }), [enabled, current, spectrumOn, setSpectrumOn, channel, p.stereo, editIndex, busy, snap, addNote, moveNote, deleteNote, moveBar, undoBar]);
  return { tools, beatSecs, tapDownbeat };
}
