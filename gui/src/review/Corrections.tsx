import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import type { MutableRefObject } from 'react';
import { api, BarInfo, CorrectionBar, CorrectionNote, CorrectionSave, NoteAccent, ScoreSummary } from '../shared/api';
import { ChordSuggestionPreview } from './ChordSuggestionPreview';
import { supportsChordReview } from './chordSuggestions';
import type { ChordNote, ChordSuggestion } from './chordSuggestions';
import { DotGlyph, I, NoteGlyph, TripletGlyph } from '../shared/icons';
import { t } from '../shared/i18n';
import type { Key } from '../shared/i18n';
import { SharedOptions, type SharedFixes } from './SharedFixes';
import './Corrections.css';

// All positions and durations are integer ticks, 960 per quarter note, relative to the bar start.
const TPQ = 960;
const WHOLE = TPQ * 4;
const MAX_FRET = 36;
const EMPTY_TUNING: number[] = [];
type Draft = {
  string: number; fret: number; pitch: number; pos: number; dur: number; voice: number;
  staccato: boolean; accent: NoteAccent;
};
type Cursor = { lane: number; pos: number };
type Added = Draft & { id: number };
type BarEdit = { changed: Record<number, Draft>; deleted: number[]; added: Added[]; baseline?: CorrectionBar };
type Item = { key: string; index: number | null; addId: number | null; orig: Draft | null; v: Draft };
// pitch is the sounding pitch of the clicked note head or fret number, when the click hit one.
export type EditorFocus = { track: string; bar: number; tick: number; voice: number; seq: number; pitch?: number };

const NAMES = ['C', 'C#', 'D', 'D#', 'E', 'F', 'F#', 'G', 'G#', 'A', 'A#', 'B'];
const pc = (p: number) => NAMES[((p % 12) + 12) % 12];
const noteName = (p: number) => `${pc(p)}${Math.floor(p / 12) - 1}`;
const DRUMS: [number, Key][] = [
  [36, 'corrections.drum36'], [38, 'corrections.drum38'], [42, 'corrections.drum42'], [44, 'corrections.drum44'],
  [46, 'corrections.drum46'], [50, 'corrections.drum50'], [48, 'corrections.drum48'], [47, 'corrections.drum47'],
  [45, 'corrections.drum45'], [43, 'corrections.drum43'], [49, 'corrections.drum49'], [57, 'corrections.drum57'],
  [51, 'corrections.drum51'], [53, 'corrections.drum53'], [52, 'corrections.drum52'], [55, 'corrections.drum55'],
  [35, 'corrections.drum35'], [37, 'corrections.drum37'], [56, 'corrections.drum56'],
];
const drumNames = new Map(DRUMS);
const drumName = (pitch: number) => {
  const name = drumNames.get(pitch);
  return name ? t(name) : t('corrections.drumN', { n: pitch });
};
const validPitch = (pitch: number) => Number.isInteger(pitch) && pitch >= 0 && pitch <= 127;
const gcd = (a: number, b: number): number => (b ? gcd(b, a % b) : a);
const ratio = (num: number, den: number) => {
  const g = gcd(Math.abs(num), den) || 1;
  return den / g === 1 ? `${num / g}` : `${num / g}/${den / g}`;
};
const toTicks = (q: number) => Math.round(q * TPQ);
const keyOf = (track: string, bar: number) => `${track}/${bar}`;
const parseKey = (k: string) => ({ track: k.slice(0, k.lastIndexOf('/')), bar: Number(k.slice(k.lastIndexOf('/') + 1)) });
const msg = (e: any) => String(e?.message ?? e);
const sameDraft = (a: Draft, b: Draft) => a.string === b.string && Object.is(a.fret, b.fret) &&
  Object.is(a.pitch, b.pitch) && a.pos === b.pos && a.dur === b.dur && a.voice === b.voice &&
  a.staccato === b.staccato && a.accent === b.accent;
const changed = (item: Item) => !item.orig || !sameDraft(item.orig, item.v);
const isEmpty = (e: BarEdit | undefined) => !e || (!Object.keys(e.changed).length && !e.deleted.length && !e.added.length);
const sameBar = (a: CorrectionBar, b: CorrectionBar) =>
  a.score_hash === b.score_hash && a.kind === b.kind &&
  JSON.stringify(a.tuning) === JSON.stringify(b.tuning) && JSON.stringify(a.notes) === JSON.stringify(b.notes);
const EMPTY: BarEdit = { changed: {}, deleted: [], added: [] };

function pitchOf(tuning: readonly number[], draft: Draft): number | null {
  return draft.string >= 1 && draft.string <= tuning.length ? tuning[draft.string - 1] + draft.fret : null;
}

function draftProblem(isTab: boolean, tuning: readonly number[], draft: Draft, len: number, original?: Draft): string | null {
  if (isTab && (!original || draft.string !== original.string || !Object.is(draft.fret, original.fret))) {
    if (!Number.isInteger(draft.string) || draft.string < 1 || draft.string > tuning.length) return t('corrections.pickString');
    if (!Number.isInteger(draft.fret) || draft.fret < 0 || draft.fret > MAX_FRET) return fretRangeProblem();
    if (!validPitch(pitchOf(tuning, draft)!)) return t('corrections.pitchOutOfRange');
  }
  if (!isTab && !validPitch(draft.pitch)) return t('corrections.midiRange');
  const keptTiming = original && draft.pos === original.pos && draft.dur === original.dur;
  if (draft.dur <= 0 || draft.pos < 0 || draft.pos >= len || (!keptTiming && draft.pos + draft.dur > len)) {
    return t('corrections.outsideBar');
  }
  return null;
}
const fretRangeProblem = () => t('corrections.fretRange', { max: MAX_FRET });

const DUR_BASES: { ticks: number; glyph: number; label: Key }[] = [
  { ticks: WHOLE, glyph: 4, label: 'corrections.durWhole' }, { ticks: WHOLE / 2, glyph: 2, label: 'corrections.durHalf' },
  { ticks: WHOLE / 4, glyph: 1, label: 'corrections.durQuarter' }, { ticks: WHOLE / 8, glyph: 0.5, label: 'corrections.durEighth' },
  { ticks: WHOLE / 16, glyph: 0.25, label: 'corrections.dur16th' }, { ticks: WHOLE / 32, glyph: 0.125, label: 'corrections.dur32nd' },
];
const GRIDS = [
  { ticks: 480, label: '1/8' }, { ticks: 240, label: '1/16' }, { ticks: 120, label: '1/32' },
  { ticks: 320, label: '1/8', triplet: true }, { ticks: 160, label: '1/16', triplet: true },
];
type Mod = 'plain' | 'dot' | 'trip';
const applyMod = (base: number, mod: Mod) => (mod === 'dot' ? base * 1.5 : mod === 'trip' ? (base * 2) / 3 : base);
function splitDur(dur: number): { base: number; mod: Mod } | null {
  for (const b of DUR_BASES) for (const mod of ['plain', 'dot', 'trip'] as Mod[]) {
    if (Math.round(applyMod(b.ticks, mod)) === dur) return { base: b.ticks, mod };
  }
  return null;
}

const toDraft = (n: CorrectionNote): Draft => ({
  string: n.string ?? 0, fret: n.fret ?? NaN, pitch: n.pitch, pos: toTicks(n.pos_q), dur: toTicks(n.dur_q), voice: n.voice ?? 1,
  staccato: n.staccato ?? false, accent: n.accent ?? '',
});

// Mini TAB geometry (SVG user units).
const VW = 340, GUT = 26, PADR = 8, TOP = 20, SP = 20;
const innerW = VW - GUT - PADR;

export function CorrectionPanel({ projectId, active, guitars: tracks, trackId, setTrackId, bar, setBar, bars,
  playheadBar, focus, onListen, onDirty, onSaved, cacheEpoch, history, flush, shared, onSharedApplied }: {
  projectId: string; active: boolean; guitars: ScoreSummary['tracks'];
  trackId: string | null; setTrackId: (id: string) => void; bar: number; setBar: (b: number) => void;
  bars: BarInfo[]; playheadBar: number | null; focus: EditorFocus | null;
  onListen: (bar: number) => void; onDirty: (bars: number) => void; onSaved: () => void;
  cacheEpoch?: number;
  // Ctrl+S and exports write the waiting draft into the score first; false when a draft cannot be applied.
  flush?: MutableRefObject<(() => Promise<boolean>) | null>;
  // Ctrl+Z / Ctrl+Y walk the unsaved draft first; they report false when there is nothing left to walk here.
  history?: MutableRefObject<{ undo: () => boolean; redo: () => boolean } | null>;
  // Other people's corrections of the same recording (internal/shared); absent for imported scores.
  shared?: SharedFixes;
  onSharedApplied?: (bars: number) => void;
}) {
  const [cache, setCache] = useState<Record<string, CorrectionBar>>({});
  const [edits, setEdits] = useState<Record<string, BarEdit>>({});
  const [pending, setPending] = useState<Record<string, boolean>>({});
  const [errors, setErrors] = useState<Record<string, string>>({});
  const [saving, setSaving] = useState(false);
  const savingRef = useRef(false);
  const [sel, setSel] = useState<string | null>(null);
  const [cursor, setCursor] = useState<Cursor | null>(null);
  const [grid, setGrid] = useState(240);
  const [lastDur, setLastDur] = useState(480);
  const nextId = useRef(1);
  const typed = useRef<{ key: string; value: number; at: number } | null>(null);
  const svg = useRef<SVGSVGElement>(null);
  const requests = useRef(new Map<string, object>());
  const draftSnapshot = useRef(edits);
  draftSnapshot.current = edits;
  const cacheSnapshot = useRef(cache);
  cacheSnapshot.current = cache;
  const past = useRef<Record<string, BarEdit>[]>([]);
  const future = useRef<Record<string, BarEdit>[]>([]);
  const remember = () => { past.current.push(draftSnapshot.current); future.current = []; };
  const walk = (from: typeof past, to: typeof past) => {
    const previous = from.current.pop();
    if (!previous || saving) return false;
    to.current.push(draftSnapshot.current);
    setEdits(previous);
    setSel(null);
    return true;
  };
  if (history) history.current = { undo: () => walk(past, future), redo: () => walk(future, past) };

  const key = trackId != null ? keyOf(trackId, bar) : null;
  const data = key ? cache[key] : undefined;
  const edit = (key && edits[key]) || EMPTY;
  const dirtyKeys = Object.keys(edits).filter((k) => !isEmpty(edits[k]));
  const info = bars[bar];
  const len = info ? (info.numerator * WHOLE) / info.denominator : 0;
  const beatUnit = info ? WHOLE / info.denominator : TPQ;
  const tuning = data?.tuning ?? EMPTY_TUNING;
  const nStrings = tuning.length;
  const selectedTrack = tracks.find((track) => track.id === trackId);
  const isTab = data?.kind === 'tab';
  const canCorrectChords = supportsChordReview(selectedTrack);
  const isDrums = data?.kind === 'drums';
  const namePitch = isDrums ? drumName : noteName;
  const defaultLane = isTab ? 1 : isDrums ? 36 : 60;

  useEffect(() => onDirty(dirtyKeys.length), [dirtyKeys.length]);  // eslint-disable-line react-hooks/exhaustive-deps
  useEffect(() => {
    if (!dirtyKeys.length) return;
    const warn = (e: BeforeUnloadEvent) => { e.preventDefault(); e.returnValue = ''; };
    window.addEventListener('beforeunload', warn);
    return () => window.removeEventListener('beforeunload', warn);
  }, [dirtyKeys.length]);
  useEffect(() => { setSel(null); setCursor(null); typed.current = null; }, [key]);
  useEffect(() => {
    requests.current.clear();
    setCache({});
    setErrors({});
    setPending({});
  }, [cacheEpoch, projectId]);

  const setErr = (k: string, e: string | null) => setErrors((all) => {
    const next = { ...all };
    if (e) next[k] = e; else delete next[k];
    return next;
  });

  const load = useCallback((track: string, b: number) => {
    const k = keyOf(track, b);
    if (requests.current.has(k)) return;
    const token = {};
    requests.current.set(k, token);
    setPending((p) => ({ ...p, [k]: true }));
    setErr(k, null);
    api.corrections(projectId, track, b)
      .then((r) => {
        if (requests.current.get(k) !== token) return;
        const draft = draftSnapshot.current[k];
        if (draft?.baseline && !isEmpty(draft) && !sameBar(draft.baseline, r)) {
          setCache((all) => { const next = { ...all }; delete next[k]; return next; });
          setErr(k, t('corrections.barChanged'));
          return;
        }
        setCache((c) => ({ ...c, [k]: r }));
      })
      .catch((e) => { if (requests.current.get(k) === token) setErr(k, t('corrections.loadFailed', { error: msg(e) })); })
      .finally(() => {
        if (requests.current.get(k) !== token) return;
        requests.current.delete(k);
        setPending((p) => { const next = { ...p }; delete next[k]; return next; });
      });
  }, [projectId]);

  useEffect(() => {
    if (active && !saving && trackId != null && key && !data && !errors[key]) load(trackId, bar);
  }, [active, saving, trackId, key, data, errors, load, bar, cacheEpoch]);

  const items: Item[] = useMemo(() => {
    if (!data) return [];
    const out: Item[] = data.notes.filter((n) => !edit.deleted.includes(n.index)).map((n) => {
      const orig = toDraft(n);
      return { key: `n${n.index}`, index: n.index, addId: null, orig, v: edit.changed[n.index] ?? orig };
    });
    for (const a of edit.added) out.push({ key: `a${a.id}`, index: null, addId: a.id, orig: null, v: a });
    return out.sort((a, b) => a.v.pos - b.v.pos || (isTab ? a.v.string - b.v.string : b.v.pitch - a.v.pitch));
  }, [data, edit, isTab]);

  // Clicking a beat in the score selects its highest note here; clicking a note head in a chord selects that note.
  useEffect(() => {
    if (!focus || !data || focus.track !== trackId || focus.bar !== bar) return;
    const hits = items.filter((it) => it.v.voice === focus.voice && Math.abs(it.v.pos - focus.tick) <= 5);
    const sounding = (it: Item) => (isTab ? pitchOf(tuning, it.v) : it.v.pitch) ?? it.v.pitch;
    const hit = focus.pitch == null ? hits[0]
      : hits.reduce<Item | undefined>((best, it) => !best || Math.abs(sounding(it) - focus.pitch!) < Math.abs(sounding(best) - focus.pitch!) ? it : best, undefined);
    setSel(hit?.key ?? null);
    setCursor(hit ? null : { lane: defaultLane, pos: Math.max(0, Math.min(len - grid, Math.round(focus.tick / grid) * grid)) });
  }, [focus?.seq, data]);  // eslint-disable-line react-hooks/exhaustive-deps

  const [drag, setDrag] = useState<{ key: string; lane: number; pos: number; moved: boolean } | null>(null);
  const current = items.find((it) => it.key === sel) ?? null;
  const chordNotes = useMemo<ChordNote[]>(() => {
    if (!canCorrectChords) return [];
    const stored = new Map(data?.notes.map((note) => [note.index, note]));
    return items.map(({ key, index, orig, v }) => {
      const unchanged = orig !== null && sameDraft(orig, v);
      const source = index === null ? undefined : stored.get(index);
      const pitch = draftProblem(isTab, tuning, v, len) ? null : isTab ? pitchOf(tuning, v) : v.pitch;
      return { ...v, key, untouched: unchanged && !source?.sources?.includes('human'),
        pitch: isTab && unchanged && (source?.fret == null || source.pitch !== pitch) ? null : pitch };
    });
  }, [canCorrectChords, data, isTab, items, tuning, len]);

  const problems = useMemo(() => {
    const out = new Map<string, string>();
    const seen = new Map<string, Item>();
    for (const it of items) {
      const d = it.v;
      const touched = changed(it);
      if (touched) {
        const problem = draftProblem(isTab, tuning, d, len, it.orig ?? undefined);
        if (problem) out.set(it.key, problem);
      }
      if (isTab ? d.string < 1 : !validPitch(d.pitch)) continue;
      const slot = isTab ? `${d.string}@${d.pos}` : `${d.voice}/${d.pitch}@${d.pos}`;
      const prior = seen.get(slot);
      if (prior && (touched || changed(prior))) {
        const problem = t(isTab ? 'corrections.sameStringTwice' : isDrums ? 'corrections.sameDrumTwice' : 'corrections.samePitchTwice');
        if (!out.has(it.key)) out.set(it.key, problem);
        if (!out.has(prior.key)) out.set(prior.key, problem);
      }
      if (!prior || touched) seen.set(slot, it);
    }
    return out;
  }, [isTab, isDrums, items, tuning, len]);

  const putEdit = (fn: (e: BarEdit) => BarEdit) => {
    if (!key || !data || saving || requests.current.has(key)) return;
    remember();
    setEdits((all) => ({ ...all, [key]: { ...fn(all[key] ?? EMPTY), baseline: data } }));
  };
  const update = (it: Item, patch: Partial<Draft>) => {
    const v = { ...it.v, ...patch };
    if (patch.dur) setLastDur(patch.dur);
    putEdit((e) => {
      if (it.addId != null) return { ...e, added: e.added.map((a) => (a.id === it.addId ? { ...v, id: a.id } : a)) };
      const changed = { ...e.changed };
      if (it.orig && sameDraft(it.orig, v)) delete changed[it.index!]; else changed[it.index!] = v;
      return { ...e, changed };
    });
  };
  const applyChordSuggestion = (suggestion: ChordSuggestion) => {
    const item = items.find((it) => it.key === suggestion.key);
    if (!item) return;
    update(item, suggestion.tab ? { fret: suggestion.tab.toFret } : { pitch: suggestion.toPitch });
    setSel(item.key);
    setCursor(null);
  };
  const remove = (it: Item) => {
    const order = items.findIndex((x) => x.key === it.key);
    putEdit((e) => {
      if (it.addId != null) return { ...e, added: e.added.filter((a) => a.id !== it.addId) };
      const changed = { ...e.changed };
      delete changed[it.index!];
      return { ...e, changed, deleted: [...e.deleted, it.index!] };
    });
    const next = items[order + 1] ?? items[order - 1];
    setSel(next && next.key !== it.key ? next.key : null);
    setCursor({ lane: isTab ? it.v.string || defaultLane : it.v.pitch, pos: it.v.pos });
  };
  const add = (at: Cursor, fret = 0) => {
    if (!key || saving || requests.current.has(key) || at.pos >= len) return;
    const id = nextId.current++;
    const dur = Math.min(lastDur, len - at.pos);
    const draft: Added = {
      id, string: isTab ? at.lane : 0, fret, pitch: isTab ? 0 : at.lane, pos: at.pos, dur, voice: 1,
      staccato: false, accent: '',
    };
    putEdit((e) => ({ ...e, added: [...e.added, draft] }));
    setSel(`a${id}`);
    setCursor(null);
  };
  // Moving to another string keeps the pitch: the usual fix for a wrong TAB position.
  const fretOn = (it: Item, s: number) => {
    const p = pitchOf(tuning, it.v);
    return (p != null && Number.isFinite(p) ? p : it.v.pitch) - tuning[s - 1];
  };
  const moveString = (it: Item, s: number) => {
    if (s < 1 || s > nStrings) return;
    const f = fretOn(it, s);
    if (f >= 0 && f <= MAX_FRET) update(it, { string: s, fret: f });
  };
  const nudge = (it: Item, dir: 1 | -1) => {
    const pos = Math.max(0, Math.min(len - it.v.dur, it.v.pos + dir * grid));
    if (pos !== it.v.pos) update(it, { pos });
  };
  const revertBar = () => {
    if (!key) return;
    if (!isEmpty(edits[key])) remember();
    setEdits((all) => { const next = { ...all }; delete next[key]; return next; });
    setSel(null);
    setErr(key, null);
  };

  // GP-style keys: digits type the fret, arrows walk notes / move strings, Delete removes.
  useEffect(() => {
    if (!active || !data || saving || (key && pending[key])) return;
    const onKey = (e: KeyboardEvent) => {
      const t = e.target as HTMLElement | null;
      if (t && (['INPUT', 'SELECT', 'TEXTAREA'].includes(t.tagName) || t.closest('[role=slider]'))) return;
      if (e.ctrlKey || e.metaKey || e.altKey) return;
      const at = current;
      if (isTab && /^[0-9]$/.test(e.key)) {
        e.preventDefault();
        const d = Number(e.key), now = performance.now(), prev = typed.current;
        if (at) {
          const v = prev && prev.key === at.key && now - prev.at < 700 && prev.value * 10 + d <= MAX_FRET ? prev.value * 10 + d : d;
          typed.current = { key: at.key, value: v, at: now };
          update(at, { fret: v });
        } else if (cursor) {
          add(cursor, d);
        }
        return;
      }
      const order = at ? items.findIndex((x) => x.key === at.key) : -1;
      switch (e.key) {
        case 'ArrowLeft': case 'ArrowRight': {
          e.preventDefault();
          const dir = e.key === 'ArrowLeft' ? -1 : 1;
          if (at && e.shiftKey) { nudge(at, dir); return; }
          const next = items[order < 0 ? (dir > 0 ? 0 : items.length - 1) : order + dir];
          if (next) { setSel(next.key); setCursor(null); }
          return;
        }
        case 'ArrowUp': case 'ArrowDown': {
          if (!at || isDrums) return;
          e.preventDefault();
          const dir = e.key === 'ArrowUp' ? -1 : 1;
          if (!isTab) update(at, { pitch: Math.max(0, Math.min(127, at.v.pitch - dir)) });
          else if (e.shiftKey) update(at, { fret: Math.max(0, Math.min(MAX_FRET, (at.v.fret || 0) - dir)) });
          else moveString(at, at.v.string + dir);
          return;
        }
        case 'Delete': case 'Backspace':
          if (at) { e.preventDefault(); remove(at); }
          return;
        case 'Enter':
          if (!at && cursor && !t?.closest('button, a')) { e.preventDefault(); add(cursor); }
          return;
        case 'Escape':
          setSel(null); setCursor(null);
      }
    };
    window.addEventListener('keydown', onKey);
    return () => window.removeEventListener('keydown', onKey);
  });

  // Edits apply to the score on their own: a bar's draft is written as a revision once the hand
  // rests (long enough for a two-digit fret) or when another bar is picked.
  const commit = async (k: string): Promise<boolean> => {
    const e = draftSnapshot.current[k];
    const data = cacheSnapshot.current[k];
    if (isEmpty(e)) return true;
    if (!data || savingRef.current || requests.current.size) return false;
    const { track: trackId, bar } = parseKey(k);
    const isTab = data.kind === 'tab';
    const byIndex = new Map(data.notes.map((n) => [n.index, toDraft(n)]));
    const body: CorrectionSave = {
      score_hash: data.score_hash, revision: data.revision,
      notes: Object.entries(e!.changed).map(([i, d]) => {
        const o = byIndex.get(Number(i))!;
        return {
          index: Number(i),
          ...(isTab ? (d.string !== o.string || !Object.is(d.fret, o.fret) ? { string: d.string, fret: d.fret } : {})
            : (d.pitch !== o.pitch ? { pitch: d.pitch } : {})),
          ...(d.pos !== o.pos ? { pos_q: ratio(d.pos, TPQ) } : {}),
          ...(d.dur !== o.dur ? { dur_q: ratio(d.dur, TPQ) } : {}),
          ...(d.voice !== o.voice ? { voice: d.voice } : {}),
          ...(d.staccato !== o.staccato ? { staccato: d.staccato } : {}),
          ...(d.accent !== o.accent ? { accent: d.accent } : {}),
        };
      }),
      delete: e!.deleted,
      add: e!.added.map((a) => ({
        ...(isTab ? { string: a.string, fret: a.fret } : { pitch: a.pitch }),
        pos_q: ratio(a.pos, TPQ), dur_q: ratio(a.dur, TPQ), voice: a.voice,
        staccato: a.staccato, accent: a.accent,
      })),
    };
    savingRef.current = true;
    setSaving(true);
    setErr(k, null);
    try {
      const r = await api.saveCorrections(projectId, trackId, bar, body);
      // Revision is per score, note indices per track: later bars of this track shift by the net insert count.
      const delta = e!.added.length - e!.deleted.length;
      const later = (ck: string) => { const p = parseKey(ck); return p.track === trackId && p.bar > bar; };
      const shift = (i: number) => i + delta;
      const cache = cacheSnapshot.current;
      const next: Record<string, CorrectionBar> = {};
      for (const [ck, v] of Object.entries(cache)) {
        if (v.score_hash !== data.score_hash || v.revision !== data.revision) continue;
        next[ck] = { ...v, revision: r.revision,
          notes: delta && later(ck) ? v.notes.map((n) => ({ ...n, index: shift(n.index) })) : v.notes };
      }
      next[k] = r;
      cacheSnapshot.current = next;
      setCache(next);
      const drafts: Record<string, BarEdit> = {};
      for (const [ek, v] of Object.entries(draftSnapshot.current)) {
        if (ek === k) continue;
        const cached = cache[ek];
        if (!cached || !v.baseline || !sameBar(v.baseline, cached) ||
          cached.score_hash !== data.score_hash || cached.revision !== data.revision) {
          drafts[ek] = v;
          continue;
        }
        const baseline = next[ek];
        drafts[ek] = delta && later(ek) ? {
          changed: Object.fromEntries(Object.entries(v.changed).map(([i, d]) => [shift(Number(i)), d])),
          deleted: v.deleted.map(shift), added: v.added, baseline,
        } : { ...v, baseline };
      }
      draftSnapshot.current = drafts;
      setEdits(drafts);
      // Applied drafts become a server revision; from here Ctrl+Z goes to the revision history.
      past.current = []; future.current = [];
      if (k === key) setSel(null);
      onSaved();
      return true;
    } catch (err) {
      setErr(k, t('corrections.applyFailed', { error: msg(err) }));
      return false;
    } finally {
      savingRef.current = false;
      setSaving(false);
    }
  };

  const problemFree = useRef(new Set<string>());
  if (key) { if (problems.size) problemFree.current.delete(key); else problemFree.current.add(key); }
  const flushAll = async () => {
    for (const k of Object.keys(draftSnapshot.current)) {
      if (isEmpty(draftSnapshot.current[k])) continue;
      if (!problemFree.current.has(k) || !(await commit(k))) return false;
    }
    return true;
  };
  if (flush) flush.current = flushAll;

  // Apply the bar's draft after a pause, and right away when the editor moves to another bar.
  const draftKey = key && !isEmpty(edits[key]) ? JSON.stringify(edits[key]) : '';
  useEffect(() => {
    if (!key || !draftKey || problems.size || saving) return;
    const timer = window.setTimeout(() => void commit(key), 900);
    return () => window.clearTimeout(timer);
  }, [key, draftKey, problems.size, saving]);  // eslint-disable-line react-hooks/exhaustive-deps
  const leaving = useRef<string | null>(null);
  useEffect(() => {
    const previous = leaving.current;
    leaving.current = key;
    if (previous && previous !== key && !isEmpty(draftSnapshot.current[previous]) && problemFree.current.has(previous)) {
      void commit(previous);
    }
  }, [key]);  // eslint-disable-line react-hooks/exhaustive-deps

  if (!tracks.length) return <div className="ne-empty">{t('corrections.noTracks')}</div>;

  const err = key ? errors[key] : undefined;
  const loading = key ? !!pending[key] : false;
  const trackName = (id: string) => tracks.find((t) => t.id === id)?.name ?? id;
  const others = dirtyKeys.filter((k) => k !== key);
  const changes = Object.keys(edit.changed).length + edit.deleted.length + edit.added.length;
  const firstProblem = problems.size ? [...problems.values()][0] : null;

  // --- mini TAB ---
  const H = TOP + Math.max(0, nStrings - 1) * SP + 16;
  const X = (pos: number) => GUT + (len ? (pos / len) * innerW : 0);
  const Y = (s: number) => TOP + (s - 1) * SP;
  const pointAt = (clientX: number, clientY: number) => {
    const r = svg.current!.getBoundingClientRect();
    const vx = ((clientX - r.left) / r.width) * VW, vy = ((clientY - r.top) / r.height) * H;
    const string = Math.max(1, Math.min(nStrings, Math.round((vy - TOP) / SP) + 1));
    const raw = ((vx - GUT) / innerW) * len;
    const pos = Math.max(0, Math.min(len - grid, Math.floor((raw + grid * 0.35) / grid) * grid));
    return { lane: string, pos };
  };
  // Dragging a fret number moves it in time (snapped to the grid) and to another string at the same pitch.
  const dropOf = (it: Item, d: { lane: number; pos: number }) => {
    const patch: Partial<Draft> = {};
    const pos = Math.max(0, Math.min(len - grid, d.pos));
    if (pos !== it.v.pos) {
      patch.pos = pos;
      // A note dragged toward the bar line is shortened to fit rather than pushed back.
      if (pos + it.v.dur > len) patch.dur = len - pos;
    }
    if (d.lane !== it.v.string && it.v.string >= 1) {
      const fret = fretOn(it, d.lane);
      if (fret >= 0 && fret <= MAX_FRET) { patch.string = d.lane; patch.fret = fret; }
    }
    return patch;
  };
  const shown = (it: Item) => drag?.key === it.key && drag.moved ? { ...it.v, ...dropOf(it, drag) } : it.v;
  const beatLines: number[] = [];
  for (let t = 0; t < len; t += beatUnit) beatLines.push(t);
  const subLines: number[] = [];
  for (let t = grid; t < len; t += grid) if (t % beatUnit) subLines.push(t);

  const posLabel = (pos: number) => {
    const beat = Math.floor(pos / beatUnit) + 1, rem = pos % beatUnit;
    return rem ? t('corrections.beatPosPlus', { beat, frac: ratio(rem, WHOLE) }) : t('corrections.beatPos', { beat });
  };
  const durParts = current ? splitDur(current.v.dur) : null;
  const setDur = (base: number, mod: Mod) => current && update(current, { dur: Math.round(applyMod(base, mod)) });
  const curPitch = current ? (isTab && current.v.string ? pitchOf(tuning, current.v) : current.v.pitch) : null;
  const origPitch = current?.orig?.pitch;
  const cursorAt = cursor ?? { lane: defaultLane, pos: 0 };
  const addDisabled = saving || loading || !len;

  return (
    <div className="ne" aria-label={t('corrections.panel')}>
      {tracks.length > 1 && (
        <label className="ne-track">
          <span>{t('corrections.trackToEdit')}</span>
          <select aria-label={t('common.track')} title={selectedTrack?.name} value={trackId ?? ''} onChange={(e) => setTrackId(e.target.value)}>
            {tracks.map((t) => <option key={t.id} value={t.id}>{t.name}</option>)}
          </select>
        </label>
      )}
      <div className="ne-nav">
        <div className="ne-bar">
          <button className="tbtn" disabled={bar <= 0} onClick={() => setBar(bar - 1)} aria-label={t('corrections.prevBar')} title={t('corrections.prevBar')}><I.left /></button>
          <span className="ne-barnum"><b>{bar + 1}</b><span>/ {bars.length}</span></span>
          <button className="tbtn" disabled={bar >= bars.length - 1} onClick={() => setBar(bar + 1)} aria-label={t('corrections.nextBar')} title={t('corrections.nextBar')}><I.right /></button>
        </div>
        <span className="spacer" />
        <button className="tbtn" disabled={playheadBar == null || playheadBar === bar} title={t('corrections.jumpToPlayhead')}
          aria-label={t('corrections.jumpToPlayhead')} onClick={() => playheadBar != null && setBar(playheadBar)}><I.target /></button>
        <button className="tbtn" onClick={() => onListen(bar)} title={t('corrections.loopBar')} aria-label={t('corrections.loopBar')}><I.headphones /></button>
        <button className="tbtn" disabled={saving || loading || trackId == null} title={t('corrections.reload')} aria-label={t('corrections.reload')}
          onClick={() => trackId != null && load(trackId, bar)}><I.refresh /></button>
      </div>

      {err && <div className="msg bad" role="alert"><I.error />{err}</div>}
      {loading && !data && <div className="ne-empty">{t('corrections.reading')}</div>}
      {!data && changes > 0 && <button className="btn" disabled={loading || saving} onClick={revertBar}><I.undo />{t('corrections.revertDraft')}</button>}

      {data && (
        <>
          {isTab ? <svg ref={svg} className="ne-tab" viewBox={`0 0 ${VW} ${H}`} role="group" aria-label={t('corrections.tabLabel', { bar: bar + 1 })}
            onPointerDown={(e) => { if (nStrings && len) { setCursor(pointAt(e.clientX, e.clientY)); setSel(null); } }}
            onDoubleClick={(e) => { if (!(e.target as Element).closest('[data-note]') && nStrings && len) add(pointAt(e.clientX, e.clientY)); }}>
            <title>{t('corrections.tabHelp')}</title>
            {beatLines.map((t, i) => (
              <g key={`b${t}`}>
                <line className="ne-beat" x1={X(t)} x2={X(t)} y1={TOP - 6} y2={H - 10} />
                <text className="ne-beatnum" x={X(t) + 3} y={11}>{i + 1}</text>
              </g>
            ))}
            {subLines.map((t) => <line key={`s${t}`} className="ne-sub" x1={X(t)} x2={X(t)} y1={TOP - 4} y2={H - 12} />)}
            <line className="ne-beat" x1={X(len)} x2={X(len)} y1={TOP - 6} y2={H - 10} />
            {tuning.map((p, i) => (
              <g key={`t${i}`}>
                <line className="ne-string" x1={GUT} x2={X(len)} y1={Y(i + 1)} y2={Y(i + 1)} />
                <text className="ne-tuning" x={GUT - 7} y={Y(i + 1) + 4}>{pc(p)}</text>
              </g>
            ))}
            {items.map((it) => { const v = shown(it); return v.string >= 1 && v.string <= nStrings && (
              <rect key={`d${it.key}`} className={`ne-dur ${it.key === sel ? 'sel' : ''}`} x={X(v.pos)} y={Y(v.string) - 1.5}
                width={Math.max(2, X(v.pos + v.dur) - X(v.pos))} height={3} />
            ); })}
            {cursor && <rect className="ne-cursor" x={X(cursor.pos) + 0.5} y={Y(cursor.lane) - 7} width={13} height={14} rx={2} />}
            {items.map((it) => {
              const v = shown(it);
              const s = Math.max(1, Math.min(nStrings, v.string)), label = v.string < 1 ? '?' : Number.isFinite(v.fret) ? String(v.fret) : '·';
              const w = label.length > 1 ? 18 : 13;
              const state = [it.key === sel ? 'sel' : '', !it.orig ? 'added' : !sameDraft(it.orig, it.v) ? 'changed' : '',
                problems.has(it.key) ? 'bad' : '', drag?.key === it.key && drag.moved ? 'dragging' : ''].join(' ');
              return (
                <g key={it.key} data-note className={`ne-note ${state}`}
                  onPointerDown={(e) => {
                    e.stopPropagation(); setSel(it.key); setCursor(null);
                    if (e.button !== 0 || saving || loading) return;
                    try { e.currentTarget.setPointerCapture(e.pointerId); } catch { /* the drag still works without capture */ }
                    setDrag({ key: it.key, lane: it.v.string, pos: it.v.pos, moved: false });
                  }}
                  onPointerMove={(e) => {
                    if (drag?.key !== it.key) return;
                    const at = pointAt(e.clientX, e.clientY);
                    if (at.lane !== drag.lane || at.pos !== drag.pos) setDrag({ key: it.key, ...at, moved: true });
                  }}
                  onPointerUp={() => {
                    if (drag?.key === it.key && drag.moved) {
                      const patch = dropOf(it, drag);
                      if (Object.keys(patch).length) update(it, patch);
                    }
                    setDrag(null);
                  }}
                  onPointerCancel={() => setDrag(null)}>
                  <rect x={X(v.pos) + 0.5} y={Y(s) - 7} width={w} height={14} rx={2} />
                  <text x={X(v.pos) + 0.5 + w / 2} y={Y(s) + 4}>{label}</text>
                </g>
              );
            })}
          </svg> : (
            <div className="ne-beats" role="group" aria-label={t('corrections.notesPreview', { bar: bar + 1 })}>
              {beatLines.map((start, index) => (
                <div className="ne-beat-row" key={start}>
                  <button type="button" className="ne-beat-pick" aria-pressed={cursor?.pos === start}
                    onClick={() => { setCursor({ lane: defaultLane, pos: start }); setSel(null); }}>
                    {t('corrections.beatN', { n: index + 1 })}
                  </button>
                  <div className="ne-beat-notes">
                    {items.filter(({ v }) => v.pos >= start && v.pos < start + beatUnit).map((it) => (
                      <button type="button" className={`ne-event ${problems.has(it.key) ? 'bad' : ''}`} key={it.key}
                        aria-pressed={it.key === sel} onClick={() => { setSel(it.key); setCursor(null); }}>
                        <strong>{validPitch(it.v.pitch) ? namePitch(it.v.pitch) : '？'}</strong>
                        <small>{it.v.voice === 2
                          ? t('corrections.eventDetailVoice', { pos: posLabel(it.v.pos), dur: ratio(it.v.dur, WHOLE), voice: 2 })
                          : t('corrections.eventDetail', { pos: posLabel(it.v.pos), dur: ratio(it.v.dur, WHOLE) })}</small>
                      </button>
                    ))}
                  </div>
                </div>
              ))}
            </div>
          )}

          {current ? (
            <fieldset className="ne-fields ne-control-fields" disabled={saving || loading}>
              <div className="ne-row">
                <span className="ne-k">{t(isDrums ? 'corrections.drumPiece' : 'corrections.pitch')}</span>
                {isDrums ? (
                  <select aria-label={t('corrections.drumPiece')} value={current.v.pitch} onChange={(e) => update(current, { pitch: Number(e.target.value) })}>
                    {!drumNames.has(current.v.pitch) && <option value={current.v.pitch}>{drumName(current.v.pitch)}</option>}
                    {DRUMS.map(([pitch, name]) => <option key={pitch} value={pitch}>{t(name)}</option>)}
                  </select>
                ) : (
                  <>
                    <span className="ne-v mono">{curPitch != null && validPitch(curPitch) ? noteName(curPitch) : '–'}</span>
                    {!isTab && (
                      <div className="stepper">
                        <button aria-label={t('corrections.semitoneDown')} disabled={!validPitch(current.v.pitch) || current.v.pitch === 0}
                          onClick={() => update(current, { pitch: current.v.pitch - 1 })}><I.minus /></button>
                        <input type="number" aria-label={t('corrections.midiPitch')} min={0} max={127} step={1}
                          aria-invalid={!validPitch(current.v.pitch)} value={Number.isFinite(current.v.pitch) ? current.v.pitch : ''}
                          onChange={(e) => update(current, { pitch: e.target.value === '' ? NaN : Number(e.target.value) })} />
                        <button aria-label={t('corrections.semitoneUp')} disabled={!validPitch(current.v.pitch) || current.v.pitch === 127}
                          onClick={() => update(current, { pitch: current.v.pitch + 1 })}><I.plus /></button>
                      </div>
                    )}
                  </>
                )}
                {origPitch != null && curPitch != null && validPitch(curPitch) && curPitch !== origPitch &&
                  <span className="ne-was">{t('corrections.was', { name: namePitch(origPitch) })}</span>}
                <span className="spacer" />
                <button className="tbtn" title={t('corrections.deleteNoteTip')} aria-label={t('corrections.deleteNote')} onClick={() => remove(current)}><I.trash /></button>
              </div>
              <label className="ne-row">
                <span className="ne-k">{t('corrections.voice')}</span>
                <select aria-label={t('corrections.noteVoice')} value={current.v.voice} onChange={(e) => update(current, { voice: Number(e.target.value) })}>
                  <option value={1}>{t('common.voiceN', { n: 1 })}</option>
                  <option value={2}>{t('common.voiceN', { n: 2 })}</option>
                </select>
              </label>
              <div className="ne-row">
                <span className="ne-k">{t('corrections.articulation')}</span>
                <label>
                  <input type="checkbox" checked={current.v.staccato}
                    onChange={(e) => update(current, { staccato: e.target.checked })} /> {t('corrections.staccato')}
                </label>
                <select aria-label={t('corrections.accentMark')} value={current.v.accent}
                  onChange={(e) => update(current, { accent: e.target.value as NoteAccent })}>
                  <option value="">{t('corrections.noAccent')}</option>
                  <option value="accent">{t('corrections.accentOption')}</option>
                  <option value="marcato">{t('corrections.marcatoOption')}</option>
                </select>
              </div>
              {isTab && <>
              <div className="ne-row">
                <span className="ne-k">{t('corrections.string')}</span>
                <div className="seg" role="group" aria-label={t('corrections.stringKeepPitch')}>
                  {tuning.map((p, i) => {
                    const s = i + 1, f = fretOn(current, s);
                    return (
                      <button key={s} className={current.v.string === s ? 'on' : ''} aria-pressed={current.v.string === s}
                        disabled={f < 0 || f > MAX_FRET} onClick={() => moveString(current, s)}
                        title={f >= 0 && f <= MAX_FRET ? t('corrections.stringFret', { string: s, note: pc(p), fret: f }) : t('corrections.stringOutOfReach', { string: s })}>
                        <b>{s}</b><small>{pc(p)}</small>
                      </button>
                    );
                  })}
                </div>
              </div>
              <div className="ne-row">
                <span className="ne-k">{t('corrections.fret')}</span>
                <div className="stepper">
                  <button aria-label={t('corrections.semitoneDown')} disabled={current.v.fret <= 0} onClick={() => update(current, { fret: current.v.fret - 1 })}><I.minus /></button>
                  <input type="number" aria-label={t('corrections.fret')} min={0} max={MAX_FRET} step={1}
                    aria-invalid={problems.get(current.key) === fretRangeProblem()}
                    value={Number.isFinite(current.v.fret) ? current.v.fret : ''}
                    onChange={(e) => update(current, { fret: e.target.value === '' ? NaN : Number(e.target.value) })} />
                  <button aria-label={t('corrections.semitoneUp')} disabled={current.v.fret >= MAX_FRET} onClick={() => update(current, { fret: current.v.fret + 1 })}><I.plus /></button>
                </div>
              </div>
              </>}
              <div className="ne-row">
                <span className="ne-k">{t('corrections.position')}</span>
                <div className="stepper wide">
                  <button aria-label={t('corrections.earlier')} title={t('corrections.earlierTip')} disabled={current.v.pos <= 0} onClick={() => nudge(current, -1)}><I.left /></button>
                  <span className="mono">{posLabel(current.v.pos)}</span>
                  <button aria-label={t('corrections.later')} title={t('corrections.laterTip')} disabled={current.v.pos + current.v.dur >= len} onClick={() => nudge(current, 1)}><I.right /></button>
                </div>
                <select aria-label={t('corrections.grid')} value={grid} onChange={(e) => setGrid(Number(e.target.value))}>
                  {GRIDS.map((g) => <option key={g.ticks} value={g.ticks}>{g.triplet ? t('corrections.gridTriplet', { grid: g.label }) : g.label}</option>)}
                </select>
              </div>
              <div className="ne-row">
                <span className="ne-k">{t('corrections.duration')}</span>
                <div className="seg glyphs" role="group" aria-label={t('corrections.duration')}>
                  {DUR_BASES.map((b) => (
                    <button key={b.ticks} title={t(b.label)} aria-label={t(b.label)} aria-pressed={durParts?.base === b.ticks}
                      className={durParts?.base === b.ticks ? 'on' : ''} onClick={() => setDur(b.ticks, durParts?.mod ?? 'plain')}>
                      <NoteGlyph value={b.glyph} />
                    </button>
                  ))}
                </div>
                <div className="seg glyphs" role="group" aria-label={t('corrections.dotTriplet')}>
                  <button title={t('corrections.dotted')} aria-label={t('corrections.dotted')} aria-pressed={durParts?.mod === 'dot'} className={durParts?.mod === 'dot' ? 'on' : ''}
                    disabled={!durParts} onClick={() => durParts && setDur(durParts.base, durParts.mod === 'dot' ? 'plain' : 'dot')}><DotGlyph /></button>
                  <button title={t('corrections.triplet')} aria-label={t('corrections.triplet')} aria-pressed={durParts?.mod === 'trip'} className={durParts?.mod === 'trip' ? 'on' : ''}
                    disabled={!durParts} onClick={() => durParts && setDur(durParts.base, durParts.mod === 'trip' ? 'plain' : 'trip')}><TripletGlyph /></button>
                </div>
                {!durParts && <span className="ne-was">{ratio(current.v.dur, WHOLE)}</span>}
              </div>
            </fieldset>
          ) : (
            <div className="ne-fields idle">
              <div className="ne-row">
                <span className="ne-k">{t('corrections.position')}</span>
                <span className="mono">{isTab ? t('corrections.cursorOnString', { string: cursorAt.lane, pos: posLabel(cursorAt.pos) }) : posLabel(cursorAt.pos)}</span>
                <span className="spacer" />
                <button className="btn" disabled={addDisabled} onClick={() => add(cursorAt)}><I.plus />{t('corrections.addNote')}</button>
              </div>
            </div>
          )}

          {canCorrectChords &&
            <ChordSuggestionPreview key={key} notes={chordNotes} tab={isTab} maxGap={2 * TPQ} disabled={saving || loading}
              posLabel={posLabel} noteName={noteName} onApply={applyChordSuggestion} />}

          <div className="ne-foot">
            <span className={`ne-status ${firstProblem ? 'bad' : changes ? 'dirty' : ''}`} role="status">
              {saving ? t('corrections.applying') : firstProblem ?? t(changes ? 'corrections.applySoon' : data.revision ? 'corrections.applied' : 'corrections.clickToStart')}
            </span>
            {firstProblem && <button className="btn" disabled={saving || loading} onClick={revertBar}><I.undo />{t('corrections.revertBar')}</button>}
          </div>
        </>
      )}

      {shared && (
        <SharedOptions shared={shared} track={trackId} bar={bar} barLength={len / TPQ}
          version={data ? { score_hash: data.score_hash, revision: data.revision } : null}
          blocked={saving || loading || dirtyKeys.length > 0} onApplied={(count) => onSharedApplied?.(count)} />
      )}

      {others.length > 0 && (
        <div className="ne-others">
          <span>{t('corrections.notApplied')}</span>
          {others.map((k) => {
            const p = parseKey(k);
            return (
              <button key={k} className="btn link" onClick={() => { setTrackId(p.track); setBar(p.bar); }}>
                {tracks.length > 1 ? `${trackName(p.track)} ` : ''}{p.bar + 1}
              </button>
            );
          })}
        </div>
      )}

    </div>
  );
}
