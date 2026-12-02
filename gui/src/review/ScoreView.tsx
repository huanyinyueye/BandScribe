import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import * as alphaTab from '@coderline/alphatab';
import { Alignment, AlignmentAnchor, api, BarInfo, Project, Waveform } from '../shared/api';
import { familyLabel, fmtTime } from '../shared/display';
import { CorrectionPanel, EditorFocus } from './Corrections';
import { PageLoading } from '../app/Loading';
import { ShapeLoader } from '../shared/Loader';
import { ContributionExport } from '../export/ContributionExport';
import { familyIcon, I, NoteGlyph } from '../shared/icons';
import { normalizeSinglePassRepeat } from './playbackRepeats';
import PracticePanel, { CountIn } from './PracticePanel';
import SongScoreEditor from './SongScoreEditor';
import TechniqueEditor from './TechniqueEditor';
import KeyboardEditor from './KeyboardEditor';
import DrumNoteEditor from './DrumNoteEditor';
import NotationMarksEditor from './NotationMarksEditor';
import PdfExport from '../export/PdfExport';
import BackingTrackExport from '../export/BackingTrackExport';
import { applyDownloadedSoundFont } from './soundfont';
import SoundFontSetup from './SoundFontSetup';
import { beatSeconds, playCountIn } from './practice';
import { readReference } from '../scoreio/reference';
import { RegionReview } from './RegionReview';
import { ReviewTrackForm } from './ReviewTrackForm';
import { reviewApi } from './reviewApi';
import TempoMapEditor from './TempoMapEditor';
import RevisionExports from '../export/RevisionExports';
import type { NewReviewTrack, Review } from './reviewApi';
import { REFERENCE_FORMATS } from '../scoreio/ScoreConverter';
import { downloadScorePart, exportFilename, exportScorePart, PartFormat } from '../export/scorePartExport';
import { drawWave } from '../shared/wave';
import { Hint } from '../shared/Hint';

const LOW_COLOR = '#c96a00';
const TICKS_PER_BEAT = 960;
const SPEEDS = [0.25, 0.4, 0.5, 0.6, 0.7, 0.75, 0.8, 0.9, 1, 1.1, 1.25, 1.5, 2];
const ZOOMS = [0.6, 0.7, 0.8, 0.9, 1, 1.15, 1.3, 1.5];
const NUDGES = [-1, -0.1, -0.01, 0.01, 0.1, 1];
const STEM_ORDER = ['guitar', 'bass', 'piano', 'vocals', 'other', 'drums'];
const STAFF = {
  both: { label: '標準＋TAB', profile: alphaTab.StaveProfile.Default },
  tab: { label: 'TAB', profile: alphaTab.StaveProfile.Tab },
  score: { label: '標準', profile: alphaTab.StaveProfile.Score },
  original: { label: '原譜', profile: alphaTab.StaveProfile.Default },
  numbered: { label: '簡譜', profile: alphaTab.StaveProfile.Default },
};
type StaffMode = keyof typeof STAFF;
type ScoreTrack = {
  index: number; name: string; family: string; strings: number;
  hasTab: boolean; allTab: boolean; canShowNumbered: boolean;
};
type StaffNotation = Pick<alphaTab.model.Staff, 'showStandardNotation' | 'showTablature' | 'showNumbered' | 'showSlash'>;
const originalNotation = new WeakMap<alphaTab.model.Staff, StaffNotation>();
const NUMBERED_NOTATION: StaffNotation = {
  showStandardNotation: false, showTablature: false, showNumbered: true, showSlash: false,
};

function supportsNumbered(staff: alphaTab.model.Staff): boolean {
  if (staff.isPercussion) return false;
  let hasNotes = false;
  for (const bar of staff.bars) {
    for (const voice of bar.voices) for (const beat of voice.beats) {
      if (beat.notes.length === 0) continue;
      if (voice.index !== 0 || beat.notes.length > 1 || beat.notes[0].isDead) return false;
      hasNotes = true;
    }
  }
  return hasNotes;
}

function notationOptions(tracks: ScoreTrack[], visible: number[] | null): StaffMode[] {
  const shown = visible === null ? tracks : tracks.filter((track) => visible.includes(track.index));
  const options: StaffMode[] = shown.some((track) => track.hasTab)
    ? shown.every((track) => track.allTab) ? ['both', 'tab', 'score'] : ['both', 'score']
    : [];
  if (shown.length && shown.every((track) => track.canShowNumbered)) {
    if (options.length === 0) options.push('original');
    options.push('numbered');
  }
  return options;
}

function notationMode(options: StaffMode[], preferred: StaffMode): StaffMode {
  return options.includes(preferred) ? preferred : options[0] ?? 'both';
}

function setStaffNotation(score: alphaTab.model.Score | null, numberedTracks: readonly alphaTab.model.Track[]): boolean {
  let changed = false;
  for (const track of score?.tracks ?? []) {
    for (const staff of track.staves) {
      if (!originalNotation.has(staff)) {
        originalNotation.set(staff, {
          showStandardNotation: staff.showStandardNotation, showTablature: staff.showTablature,
          showNumbered: staff.showNumbered, showSlash: staff.showSlash,
        });
      }
      const notation = numberedTracks.includes(track) ? NUMBERED_NOTATION : originalNotation.get(staff)!;
      if (Object.entries(notation).some(([key, value]) => staff[key as keyof StaffNotation] !== value)) {
        Object.assign(staff, notation);
        changed = true;
      }
    }
  }
  return changed;
}

function updateNotation(at: alphaTab.AlphaTabApi, mode: StaffMode, tracks: readonly alphaTab.model.Track[], zoom?: number): boolean {
  const changed = setStaffNotation(at.score, mode === 'numbered' ? tracks : []);
  const profile = STAFF[mode].profile;
  if (!changed && at.settings.display.staveProfile === profile && (zoom == null || at.settings.display.scale === zoom)) return false;
  at.settings.display.staveProfile = profile;
  if (zoom != null) at.settings.display.scale = zoom;
  at.updateSettings();
  return true;
}

// tx = this run's transcription, fixed = the last exported corrected .gp, ref = the user's reference score.
type View = 'tx' | 'fixed' | 'ref';
type Panel = 'edit' | 'region' | 'align' | 'song' | 'marks' | 'practice' | 'export';
const PANEL_TITLES: Record<Panel, string> = { edit: '改音', region: '選區', align: '對齊', song: '樂曲', marks: '奏法與記號', practice: '練習', export: '匯出' };
// The mixer lives in the track rail, as in Guitar Pro: each score track (synth) has volume, mute and solo,
// and the recording (original or a stem) has its own row. With a recording the recording keeps the clock
// and the synth, when on, follows it; `solo: 'rec'` keeps only the recording.
type TrackMix = { muted?: boolean; volume?: number };
type Mix = { followVisible: boolean; solo: number | 'rec' | null; tracks: Record<number, TrackMix>; rec: TrackMix; synth: TrackMix };
const DEFAULT_MIX: Mix = { followVisible: true, solo: null, tracks: {}, rec: {}, synth: { muted: true } };
const gain = (mix: TrackMix) => (mix.muted ? 0 : (mix.volume ?? 100) / 100);
// The synth may lag or lead the recording by this much before it is moved back under the recording.
const FOLLOW_SLACK = 0.12;
// How well the synth keeps up with the recording, readable from the page for checks (window.__bsFollow).
const followStats = { samples: 0, seeks: 0, maxDrift: 0 };
(window as unknown as { __bsFollow: typeof followStats }).__bsFollow = followStats;
type Clip = { trackId: string; kind: string; name: string; first: number; last: number };
type Flash = { text: string; tone?: 'warn'; seq: number };
type Low = { tick: number; track: number };
type Range = { startTick: number; endTick: number };
type RefInfo = { meters: [number, number][]; tempo: number };
type PlayedBar = { index: number; start: number; end: number };

// Baseline timing: bar starts from the beat tracker, one knot per bar plus the end of the last bar.
type Base = { barTicks: number[]; barDen: number[]; endTick: number; ticks: number[]; secs: number[] };
// The one score<->recording mapping used everywhere: strictly increasing knots, linear in between.
type TimeMap = { ticks: number[]; secs: number[]; barTicks: number[]; barDen: number[] };

function buildBase(score: alphaTab.model.Score, bars: BarInfo[]): Base | null {
  const mbs = score.masterBars;
  if (!bars.length || !mbs.length) return null;
  const base: Base = { barTicks: [], barDen: [], endTick: 0, ticks: [], secs: [] };
  let bpm = bars[0].bpm, prev = -Infinity;
  const push = (tick: number, s: number) => { prev = Math.max(s, prev + 1e-3); base.ticks.push(tick); base.secs.push(prev); };
  mbs.forEach((mb, i) => {
    const b = bars[i];
    if (b) bpm = b.bpm;
    base.barTicks.push(mb.start);
    base.barDen.push(mb.timeSignatureDenominator);
    push(mb.start, b ? b.start_time : prev + (mbs[i - 1].calculateDuration() / TICKS_PER_BEAT) * (60 / bpm));
    if (b?.beat_times?.length === b.numerator + 1) {
      const step = TICKS_PER_BEAT * 4 / b.denominator;
      for (let j = 1; j < b.numerator; j++) {
        const time = b.beat_times[j];
        if (Number.isFinite(time) && time > prev && time < (b.end_time ?? Infinity)) push(mb.start + j * step, time);
      }
    }
  });
  const n = mbs.length - 1, dur = mbs[n].calculateDuration();
  base.endTick = mbs[n].start + dur;
  push(base.endTick, bars[n]?.end_time ?? prev + (dur / TICKS_PER_BEAT) * (60 / bpm));
  return base;
}

function lastAtOrBefore(list: number[], v: number): number {
  let lo = 0, hi = list.length - 1, ans = 0;
  while (lo <= hi) {
    const mid = (lo + hi) >> 1;
    if (list[mid] <= v) { ans = mid; lo = mid + 1; } else hi = mid - 1;
  }
  return ans;
}
function interp(xs: number[], ys: number[], x: number): number {
  const n = xs.length - 1;
  if (x <= xs[0]) return ys[0];
  if (x >= xs[n]) return ys[n];
  const i = Math.min(lastAtOrBefore(xs, x), n - 1);
  return ys[i] + ((x - xs[i]) * (ys[i + 1] - ys[i])) / (xs[i + 1] - xs[i]);
}

// Offset shifts the baseline. Anchors are pinned exactly; between two anchors the baseline is
// stretched to fit, before the first / after the last it is shifted to meet the nearest anchor.
function buildMap(base: Base, offset: number, anchors: AlignmentAnchor[]): TimeMap {
  const bx = base.ticks;
  const by = base.secs.map((s) => s + offset);
  const out = { barTicks: base.barTicks, barDen: base.barDen };
  const pts = anchors.map((a) => ({ tick: Math.round(a.beat * TICKS_PER_BEAT), sec: a.seconds }))
    .filter((p) => p.tick >= 0 && p.tick <= base.endTick).sort((a, b) => a.tick - b.tick);
  if (!pts.length) return { ...out, ticks: bx, secs: by };
  const B = (t: number) => interp(bx, by, t);
  const f = (t: number) => {
    const k = pts[0].tick > t ? -1 : lastAtOrBefore(pts.map((p) => p.tick), t);
    if (k < 0) return B(t) + pts[0].sec - B(pts[0].tick);
    if (k === pts.length - 1) return B(t) + pts[k].sec - B(pts[k].tick);
    const a = pts[k], b = pts[k + 1], ba = B(a.tick), bb = B(b.tick);
    return a.sec + ((B(t) - ba) * (b.sec - a.sec)) / (bb - ba);
  };
  const ticks = [...new Set([...bx, ...pts.map((p) => p.tick)])].sort((a, b) => a - b);
  return { ...out, ticks, secs: ticks.map(f) };
}

const tickToSec = (m: TimeMap, tick: number) => interp(m.ticks, m.secs, tick);
const secToTick = (m: TimeMap, sec: number) => Math.round(interp(m.secs, m.ticks, sec));
const barAtTick = (m: TimeMap, tick: number) => lastAtOrBefore(m.barTicks, tick);
const barAtSec = (m: TimeMap, sec: number) => barAtTick(m, secToTick(m, sec));
const endTickOf = (m: TimeMap) => m.ticks[m.ticks.length - 1];
const tickToBeat = (tick: number) => Math.round((tick / TICKS_PER_BEAT) * 1e6) / 1e6;

function describeTick(m: TimeMap, tick: number): string {
  const i = barAtTick(m, tick);
  const unit = (TICKS_PER_BEAT * 4) / (m.barDen[i] || 4);
  const beat = Math.round(((tick - m.barTicks[i]) / unit + 1) * 100) / 100;
  return `${i + 1} 小節 ${beat} 拍`;
}
const fmtPrecise = (s: number) => {
  const sign = s < 0 ? '-' : '';
  const a = Math.abs(s);
  return `${sign}${Math.floor(a / 60)}:${(a % 60).toFixed(2).padStart(5, '0')}`;
};
const fmtDelta = (d: number) => `${d >= 0 ? '+' : '−'}${Math.abs(d).toFixed(2)}s`;
const sameAlignment = (a: { offset: number; anchors: AlignmentAnchor[] }, b: { offset: number; anchors: AlignmentAnchor[] }) =>
  a.offset === b.offset && a.anchors.length === b.anchors.length
  && a.anchors.every((p, i) => p.beat === b.anchors[i].beat && p.seconds === b.anchors[i].seconds);
const encPath = (p: string) => p.split('/').map(encodeURIComponent).join('/');
const scoreFile = (files: string[]) => files.find((name) => /\.gp$/i.test(name))
  ?? files.find((name) => /\.(gp[345]|gpx)$/i.test(name))
  ?? files.find((name) => /\.(musicxml|mxl)$/i.test(name));

// Colour the notes of every beat that carries the low-confidence mark ("?") and list where they are.
function markLowConfidence(score: alphaTab.model.Score): Low[] {
  const found: Low[] = [];
  const m = alphaTab.model as any;
  const color = m.Color?.fromJson ? m.Color.fromJson(LOW_COLOR) : null;
  score.tracks.forEach((track, ti) => {
    for (const staff of track.staves) for (const bar of staff.bars) for (const voice of bar.voices)
      for (const beat of voice.beats) {
        if (beat.text !== '?') continue;
        found.push({ tick: beat.absolutePlaybackStart, track: ti });
        if (!color || !m.NoteStyle || !m.NoteSubElement) continue;
        for (const note of beat.notes) {
          const style = new m.NoteStyle();
          for (const key of ['StandardNotationNoteHead', 'GuitarTabFretNumber', 'StandardNotationAccidentals']) {
            if (m.NoteSubElement[key] !== undefined) style.colors.set(m.NoteSubElement[key], color);
          }
          (note as any).style = style;
        }
      }
  });
  return found.sort((a, b) => a.tick - b.tick);
}

// Instrument family of a track in a foreign Guitar Pro file, from its General MIDI program.
function refFamily(t: alphaTab.model.Track): string {
  if (t.staves.some((s) => s.isPercussion)) return 'drums';
  const p = t.playbackInfo.program;
  if (p >= 24 && p <= 31) return 'guitar';
  if (p >= 32 && p <= 39) return 'bass';
  if (p <= 7) return 'piano';
  if (p >= 52 && p <= 54) return 'vocals';
  return 'other';
}

export function ScorePage({ project, active, onUnsavedChange, onAttachReference, onClearReference, onImportScore }: {
  active: boolean; onUnsavedChange: (dirty: boolean) => void;
  project: Project; onAttachReference: (file: File) => Promise<void>;
  onClearReference: () => Promise<void>; onImportScore: () => void;
}) {
  const host = useRef<HTMLDivElement>(null);
  const wrap = useRef<HTMLDivElement>(null);
  const audio = useRef<HTMLAudioElement>(null);
  const refInput = useRef<HTMLInputElement>(null);
  const atRef = useRef<alphaTab.AlphaTabApi | null>(null);
  const curTick = useRef(0);
  const synthTick = useRef(0);
  const followRef = useRef(false);
  const correctionHistory = useRef<{ undo: () => boolean; redo: () => boolean } | null>(null);
  const nextRange = useRef<[number, number] | null>(null);
  const pendingSeek = useRef(0);
  const lastBar = useRef(-1);
  const focusSeq = useRef(0);
  const restoreReview = useRef<{
    seconds: number; bars: [number, number] | null; sheetTick: number | null; sheetRange: Range | null;
  } | null>(null);
  const pid = project.meta.id;
  // A rerun of this song: the previous score stays readable, edits wait for the new one.
  const rerunning = !!project.job && ['queued', 'running'].includes(project.job.status);
  const scoreOnly = project.meta.kind === 'score';

  const stems = project.stems?.stems ?? {};
  const stemNames = STEM_ORDER.filter((n) => n in stems);
  const [source, setSource] = useState<string>(scoreOnly ? 'synth' : stemNames.includes('guitar') ? 'guitar' : 'input');
  const sourceRef = useRef(source);
  sourceRef.current = source;
  const recSource = useRef(source);

  const [view, setView] = useState<View>('tx');
  const viewRef = useRef(view);
  viewRef.current = view;
  const choseView = useRef(false);
  const [atGen, setAtGen] = useState(0);
  const [fixedPath, setFixedPath] = useState<string | null>(null);
  const [fixedRev, setFixedRev] = useState(0);
  const [fixedStale, setFixedStale] = useState(false);
  const [refInfo, setRefInfo] = useState<RefInfo | null>(null);
  const [sheetPlayback, setSheetPlayback] = useState<{ bars: PlayedBar[]; endSeconds: number } | null>(null);
  const [sheetTick, setSheetTick] = useState(0);
  const [attaching, setAttaching] = useState(false);
  const [attachError, setAttachError] = useState<string | null>(null);

  const [tracks, setTracks] = useState<ScoreTrack[]>([]);
  const [visible, setVisible] = useState<number[] | null>(null);
  const [reviewMix, setReviewMix] = useState<Mix>(DEFAULT_MIX);
  const [referenceMix, setReferenceMix] = useState<Mix>(DEFAULT_MIX);
  const [metronome, setMetronome] = useState(false);
  const mix = view === 'ref' ? referenceMix : reviewMix;
  const setMix = view === 'ref' ? setReferenceMix : setReviewMix;
  const [lows, setLows] = useState<Low[]>([]);
  const [base, setBase] = useState<Base | null>(null);
  const [ready, setReady] = useState(false);
  const [loadedUrl, setLoadedUrl] = useState<string | null>(null);
  const loadedScore = useRef<{ api: alphaTab.AlphaTabApi; url: string } | null>(null);
  const [playerReady, setPlayerReady] = useState(false);
  const [loadError, setLoadError] = useState<string | null>(null);
  const [playError, setPlayError] = useState<string | null>(null);
  const [referencePlaybackBlocked, setReferencePlaybackBlocked] = useState(false);
  const [playing, setPlaying] = useState(false);
  const [time, setTime] = useState(0);
  const [speed, setSpeed] = useState(1);
  const [countIn, setCountIn] = useState<CountIn>({ on: false, bars: 1 });
  const [counting, setCounting] = useState(false);
  const [railOpen, setRailOpen] = useState(() => { try { return localStorage.getItem('bs.rail') !== '0'; } catch { return true; } });
  const [viewMenu, setViewMenu] = useState(false);
  const [sourceMenu, setSourceMenu] = useState(false);
  useEffect(() => { try { localStorage.setItem('bs.rail', railOpen ? '1' : '0'); } catch { /* storage off */ } }, [railOpen]);
  const countInAbort = useRef<AbortController | null>(null);
  const countInfo = useRef<{ tempo?: number; meter?: number[] }>({});
  const [loop, setLoop] = useState(false);
  const loopRef = useRef(loop);
  loopRef.current = loop;
  const [range, setRange] = useState<Range | null>(null);
  const rangeRef = useRef(range);
  rangeRef.current = range;
  const [staff, setStaff] = useState<StaffMode>('both');
  const staffRef = useRef(staff);
  const staffOptions = notationOptions(tracks, visible);
  const displayedStaff = notationMode(staffOptions, staff);
  const [zoom, setZoom] = useState(0.9);
  const [panel, setPanel] = useState<Panel | null>(null);
  const panelRef = useRef(panel);
  panelRef.current = panel;
  const [partTrack, setPartTrack] = useState<number | null>(null);
  const [partVoice, setPartVoice] = useState(0);
  const [exportError, setExportError] = useState<string | null>(null);
  const [exporting, setExporting] = useState(false);
  const partRequest = useRef<AbortController | null>(null);
  const visibleRef = useRef(visible);
  visibleRef.current = visible;

  // Manual alignment: what the server has, and the working copy being edited.
  const [saved, setSaved] = useState<Alignment | null>(null);
  const [offset, setOffset] = useState(0);
  const [anchors, setAnchors] = useState<AlignmentAnchor[]>([]);
  const [alignError, setAlignError] = useState<string | null>(null);
  const [alignNote, setAlignNote] = useState<string | null>(null);
  const [saving, setSaving] = useState(false);
  const [selTick, setSelTick] = useState<number | null>(null);

  const [corrTrack, setCorrTrack] = useState<string | null>(null);
  const [corrBar, setCorrBar] = useState(0);
  const [corrDirty, setCorrDirty] = useState(0);
  const [focus, setFocus] = useState<EditorFocus | null>(null);
  const [review, setReview] = useState<Review | null>(null);
  const [reviewError, setReviewError] = useState<string | null>(null);
  const [reviewAttempt, setReviewAttempt] = useState(0);
  const [openingReview, setOpeningReview] = useState(true);
  const [reviewBusy, setReviewBusy] = useState(false);
  const [newTrackId, setNewTrackId] = useState<string | null>(null);
  const [cacheEpoch, setCacheEpoch] = useState(0);
  const reviewTracks = review?.tracks ?? project.score?.tracks ?? [];
  const reviewTracksRef = useRef(reviewTracks);
  reviewTracksRef.current = reviewTracks;
  // Until a track is picked, edit the one the score shows on its own (the guitar on first load).
  const shownTrack = visible?.length === 1 ? reviewTracks.find((track) => track.name === tracks[visible[0]]?.name) : undefined;
  const editorTrack = reviewTracks.some((track) => track.id === corrTrack) ? corrTrack
    : shownTrack?.id ?? reviewTracks[0]?.id ?? null;
  const editTrack = review?.tracks.find((track) => track.id === editorTrack);

  const map = useMemo(() => (base && view !== 'ref' ? buildMap(base, offset, anchors) : null), [base, offset, anchors, view]);
  const mapRef = useRef(map);
  mapRef.current = map;
  const transcriptionFile = scoreFile(project.exports);
  const scoreVersion = project.score_version ?? '';
  const bars = (view === 'fixed' ? review?.bars : undefined) ?? project.score?.bars ?? [];
  const duration = project.waveform?.duration ?? bars.at(-1)?.end_time ?? 0;
  const ext = project.meta.filename.slice(project.meta.filename.lastIndexOf('.')).toLowerCase();
  const audioSrc = source === 'synth' ? undefined
    : source === 'input' ? api.fileUrl(pid, `input${ext}`)
      : api.fileUrl(pid, `run/stems/${source}.wav`);
  const reference = project.reference;
  const scoreUrl = openingReview && view !== 'ref' ? null
    : view === 'tx' ? (transcriptionFile ? `${api.fileUrl(pid, `run/exports/${encodeURIComponent(transcriptionFile)}`)}?v=${scoreVersion}` : null)
    : view === 'fixed' ? (fixedPath ? `${api.fileUrl(pid, encPath(fixedPath))}?v=${scoreVersion}-${fixedRev}` : null)
      : reference ? api.fileUrl(pid, encPath(reference.path)) : null;
  const scoreReady = ready && loadedUrl === scoreUrl;

  // Keep the played beat on screen when the recording drives the cursor or after a jump.
  const reveal = useCallback((bounds: { y: number; h: number } | null | undefined) => {
    const w = wrap.current;
    if (!w || !bounds) return;
    if (bounds.y < w.scrollTop || bounds.y + bounds.h > w.scrollTop + w.clientHeight) {
      w.scrollTo({ top: Math.max(0, bounds.y - 24) });
    }
  }, []);
  const ensureVisible = useCallback((beat: alphaTab.model.Beat) => {
    reveal(atRef.current?.boundsLookup?.findBeat(beat)?.barBounds.masterBarBounds.realBounds);
  }, [reveal]);

  const loadAlignment = useCallback(() => {
    if (scoreOnly) return;
    setAlignError(null);
    setAlignNote(null);
    api.alignment(pid)
      .then((a) => { setSaved(a); setOffset(a.offset); setAnchors(a.anchors); })
      .catch((e) => { setSaved(null); setAlignError(`讀取對齊失敗：${e.message ?? e}`); });
  }, [pid, scoreOnly]);
  useEffect(loadAlignment, [loadAlignment, scoreVersion]);

  const loadReview = useCallback(async (signal?: AbortSignal) => {
    const result = await reviewApi.load(pid, signal);
    if (signal?.aborted) return;
    setReview(result);
    setFixedStale(result.revision > 0 && !result.export_current);
    if (result.export_current) setFixedPath(`corrections/${result.score_hash}/corrected.gp`);
    return result;
  }, [pid]);

  useEffect(() => {
    setFixedPath(null);
    setReview(null);
    setReviewError(null);
    if (!transcriptionFile) return;
    setOpeningReview(true);
    const controller = new AbortController();
    void loadReview(controller.signal).then(async (result) => {
      if (!result || controller.signal.aborted) return;
      if (!result.revision) {
        if (viewRef.current === 'fixed') setView('tx');
        return;
      }
      if (!result.export_current) {
        const { path } = await api.exportCorrections(pid);
        if (controller.signal.aborted) return;
        setFixedPath(path);
        setFixedStale(false);
        setFixedRev((version) => version + 1);
      }
      if (!choseView.current && viewRef.current === 'tx') setView('fixed');
    }).catch((error: Error) => {
      if (!controller.signal.aborted) {
        setReviewError(error.message);
        if (viewRef.current === 'fixed') setView('tx');
      }
    }).finally(() => {
      if (!controller.signal.aborted) setOpeningReview(false);
    });
    return () => controller.abort();
  }, [loadReview, pid, reviewAttempt, transcriptionFile, scoreVersion]);

  useEffect(() => {
    if (active) return;
    audio.current?.pause();
    atRef.current?.pause();
    setPlaying(false);
  }, [active]);

  useEffect(() => {
    if (!host.current || !transcriptionFile) return;
    setPlayerReady(false);
    const at = new alphaTab.AlphaTabApi(host.current, {
      core: { fontDirectory: '/font/', tracks: 'all' },
      player: {
        playerMode: alphaTab.PlayerMode.EnabledSynthesizer, soundFont: '/soundfont/sonivox.sf2',
        scrollElement: wrap.current ?? undefined, enableCursor: true,
        enableSeekToClick: true, enablePlaybackRangeSelection: true, resetPlaybackRangeOnClick: false,
      },
      display: { layoutMode: alphaTab.LayoutMode.Page, scale: zoom },
    } as any);
    atRef.current = at;
    const soundFontAbort = new AbortController();
    applyDownloadedSoundFont(at, soundFontAbort.signal);
    at.scoreLoaded.on((score) => {
      const isRef = viewRef.current === 'ref';
      const summary = viewRef.current === 'fixed' ? reviewTracksRef.current : project.score?.tracks ?? [];
      const list = score.tracks.map((t, i) => {
        const info = summary.find((s) => s.name === t.name);
        const tabStaves = t.staves.filter((stave) => stave.showTablature && stave.isStringed && !stave.isPercussion);
        return { index: i, name: t.name, family: isRef || !info ? refFamily(t) : info.family,
          strings: t.staves[0]?.tuning.length ?? 0, hasTab: tabStaves.length > 0, allTab: tabStaves.length === t.staves.length,
          canShowNumbered: t.staves.length > 0 && t.staves.every(supportsNumbered) };
      });
      if (isRef) {
        setLows([]);
        setBase(null);
        setRefInfo({ meters: score.masterBars.map((mb) => [mb.timeSignatureNumerator, mb.timeSignatureDenominator]),
          tempo: score.tempo });
      } else {
        setLows(markLowConfidence(score));
        setBase(buildBase(score, bars));
        setRefInfo(null);
      }
      setTracks(list);
      const g = list.filter((t) => t.family === 'guitar').map((t) => t.index);
      const selected = visibleRef.current;
      const initial = selected?.every((index) => list[index]) ? selected
        : viewRef.current === 'fixed' ? null : g.length && g.length < list.length ? g : null;
      setVisible(initial);
      setPartTrack(initial?.length === 1 ? initial[0] : list.length === 1 ? 0 : null);
      updateNotation(at, notationMode(notationOptions(list, at.tracks.map((track) => track.index)), staffRef.current), at.tracks);
      window.setTimeout(() => {
        if (atRef.current !== at || at.score !== score) return;
        const requested = initial ? initial.map((i) => score.tracks[i]) : score.tracks;
        const changed = updateNotation(at, notationMode(notationOptions(list, initial), staffRef.current), requested);
        if (!changed && requested.length === at.tracks.length && requested.every((track, index) => track === at.tracks[index])) return;
        clearScoreHighlight(at);
        at.renderTracks(requested);
      }, 0);
    });
    at.renderStarted.on(() => setReady(false));
    at.postRenderFinished.on(() => setReady(true));
    at.midiLoaded.on((e) => {
      if (!scoreOnly && viewRef.current !== 'ref') return;
      const played = at.tickCache?.masterBars ?? [];
      setSheetPlayback({
        bars: played.map((bar) => ({ index: bar.masterBar.index, start: bar.start, end: bar.end })),
        endSeconds: e.endTime / 1000,
      });
    });
    at.playerReady.on(() => setPlayerReady(true));
    at.playerStateChanged.on((e: any) => { if (sourceRef.current === 'synth') setPlaying(e.state === 1); });
    at.playerPositionChanged.on((e) => {
      if (sourceRef.current !== 'synth') { synthTick.current = e.currentTick; return; }
      curTick.current = e.currentTick;
      if (scoreOnly || viewRef.current === 'ref') {
        setSheetTick(e.currentTick);
        setTime(e.currentTime / 1000);
        return;
      }
      const m = mapRef.current;
      if (m) setTime(tickToSec(m, e.currentTick));
    });
    at.playbackRangeChanged.on((e) => {
      const r = e.playbackRange;
      rangeRef.current = r ? { startTick: r.startTick, endTick: r.endTick } : null;
      setRange(rangeRef.current);
      const m = mapRef.current, el = audio.current;
      if (r && m && el && sourceRef.current !== 'synth' && !restoreReview.current) {
        el.currentTime = Math.max(0, tickToSec(m, r.startTick));
        setTime(el.currentTime);
      }
    });
    at.beatMouseDown.on((beat) => {
      const tick = beat.absolutePlaybackStart;
      if (viewRef.current === 'ref') return;
      if (!scoreOnly) curTick.current = tick;
      const m = mapRef.current, el = audio.current;
      setSelTick(tick);
      const bar = beat.voice.bar, track = bar.staff.track;
      const info = reviewTracksRef.current.find((item) => item.name === track.name);
      setCorrBar(bar.index);
      if (info) {
        setCorrTrack(info.id);
        setFocus({ track: info.id, bar: bar.index, tick: beat.playbackStart, voice: beat.voice.index + 1, seq: ++focusSeq.current });
      }
      // While aligning, a click only picks the beat; the recording stays where the ear put it.
      if (panelRef.current === 'align' || !m || !el || sourceRef.current === 'synth') return;
      const r = rangeRef.current;
      const clamped = r ? Math.max(r.startTick, Math.min(r.endTick - 1, tick)) : tick;
      el.currentTime = Math.max(0, tickToSec(m, clamped));
      setTime(el.currentTime);
    });
    at.playedBeatChanged.on((beat) => {
      const bar = beat.voice.bar.index;
      if (bar === lastBar.current) return;
      lastBar.current = bar;
      ensureVisible(beat);
    });
    at.error.on((e: any) => setLoadError(String(e?.message ?? e)));
    setAtGen((g) => g + 1);
    return () => { soundFontAbort.abort(); at.destroy(); atRef.current = null; loadedScore.current = null; };
  }, [pid, transcriptionFile, scoreVersion]);  // eslint-disable-line react-hooks/exhaustive-deps

  useEffect(() => {
    const at = atRef.current;
    if (!at || !active || !scoreUrl || (loadedScore.current?.api === at && loadedScore.current.url === scoreUrl)) return;
    loadedScore.current = null;
    const controller = new AbortController();
    setReady(false); setLoadedUrl(null); setLoadError(null); setPlayError(null); setReferencePlaybackBlocked(false);
    setBase(null); setRefInfo(null); setSheetPlayback(null); setSheetTick(0); setSelTick(null); lastBar.current = -1;
    if (!restoreReview.current) { setTime(0); curTick.current = 0; }
    setRange(null); rangeRef.current = null;
    at.playbackRange = null;
    clearScoreHighlight(at);
    fetch(scoreUrl, { signal: controller.signal })
      .then((r) => (r.ok ? r.arrayBuffer() : Promise.reject(new Error(`讀取樂譜失敗（${r.status}）`))))
      .then((buf) => {
        if (controller.signal.aborted) return;
        const bytes = new Uint8Array(buf);
        if (view === 'ref' && reference) {
          const original = readReference(buf, reference.filename, alphaTab, at.settings);
          let score = original;
          try {
            score = normalizeSinglePassRepeat(original, alphaTab);
          } catch {
            setReferencePlaybackBlocked(true);
          }
          at.renderScore(score);
        } else if (!at.load(bytes)) {
          throw new Error('無法開啟這份樂譜。');
        }
        loadedScore.current = { api: at, url: scoreUrl };
        setLoadedUrl(scoreUrl);
      })
      .catch((e) => { if (!controller.signal.aborted) setLoadError(String(e.message ?? e)); });
    return () => controller.abort();
  }, [active, atGen, scoreUrl, view, reference?.filename]);

  useEffect(() => {
    setExportError(null);
    return () => partRequest.current?.abort();
  }, [scoreUrl, partTrack, partVoice, panel]);

  useEffect(() => {
    const at = atRef.current;
    if (!at) return;
    at.settings.player.enableSeekToClick = panel !== 'align' && !referencePlaybackBlocked;
    at.settings.player.enablePlaybackRangeSelection = panel !== 'align' && !referencePlaybackBlocked;
  }, [panel, atGen, referencePlaybackBlocked]);

  useEffect(() => { if (view === 'ref' && !reference) switchView(fixedPath ? 'fixed' : 'tx'); }, [reference]);  // eslint-disable-line react-hooks/exhaustive-deps
  useEffect(() => setReferenceMix(DEFAULT_MIX), [reference?.path]);
  useEffect(() => setReviewMix(DEFAULT_MIX), [scoreVersion]);

  useEffect(() => {
    const at = atRef.current;
    if (!at?.score || !playerReady || !scoreReady) return;
    const all = at.score.tracks;
    at.changeTrackSolo(all, false);
    const audible = typeof mix.solo === 'number' ? [mix.solo] : mix.followVisible ? visible : null;
    if (audible?.length) at.changeTrackSolo(audible.map((index) => all[index]).filter(Boolean), true);
    for (const track of all) {
      const settings = mix.tracks[track.index];
      at.changeTrackMute([track], settings?.muted === true);
      at.changeTrackVolume([track], (track.playbackInfo.volume / 16) * ((settings?.volume ?? 100) / 100));
    }
    at.metronomeVolume = metronome ? 0.7 : 0;
  }, [visible, playerReady, scoreReady, tracks, mix, metronome]);

  const [clip, setClip] = useState<Clip | null>(null);
  const [flash, setFlash] = useState<Flash | null>(null);
  const notify = useCallback((text: string, tone?: 'warn') => setFlash((f) => ({ text, tone, seq: (f?.seq ?? 0) + 1 })), []);
  useEffect(() => {
    if (!flash) return;
    const timer = window.setTimeout(() => setFlash(null), 1800);
    return () => window.clearTimeout(timer);
  }, [flash]);

  useEffect(() => { if (atRef.current) atRef.current.playbackSpeed = speed; }, [speed, playerReady]);
  useEffect(() => { if (atRef.current) atRef.current.isLooping = loop; }, [loop, playerReady]);

  // While the recording plays it owns the clock: loop it, and drag the score cursor along.
  useEffect(() => {
    if (!playing || source === 'synth') return;
    let raf = 0, lastPush = 0;
    const step = (now: number) => {
      const el = audio.current, m = mapRef.current, r = rangeRef.current;
      if (el) {
        if (m && r && el.currentTime < Math.max(0, tickToSec(m, r.startTick))) {
          el.currentTime = Math.max(0, tickToSec(m, r.startTick));
        }
        if (m && r && el.currentTime >= tickToSec(m, r.endTick)) {
          if (loopRef.current) el.currentTime = Math.max(0, tickToSec(m, r.startTick));
          else el.pause();
        }
        setTime(el.currentTime);
        if (m && now - lastPush > 80) {
          lastPush = now;
          const tick = secToTick(m, el.currentTime);
          curTick.current = tick;
          const at = atRef.current;
          if (at && followRef.current) {
            // The synth plays along: start it, and move it back under the recording when it drifts.
            if (at.playerState !== alphaTab.synth.PlayerState.Playing) { at.tickPosition = tick; at.play(); }
            else {
              const drift = Math.abs(tickToSec(m, synthTick.current) - el.currentTime);
              followStats.samples++; followStats.maxDrift = Math.max(followStats.maxDrift, drift);
              if (drift > FOLLOW_SLACK * Math.max(1, speed)) { followStats.seeks++; at.tickPosition = tick; }
            }
          } else if (at) {
            at.tickPosition = tick;
            // alphaTab only reports played beats for its own synth, so follow the recording's bar here.
            const bar = barAtTick(m, tick);
            if (bar !== lastBar.current) {
              lastBar.current = bar;
              reveal(at.boundsLookup?.findMasterBarByIndex(bar)?.realBounds);
            }
          }
        }
      }
      raf = requestAnimationFrame(step);
    };
    raf = requestAnimationFrame(step);
    return () => cancelAnimationFrame(raf);
  }, [playing, source, speed]);

  const sheetOnly = scoreOnly || view === 'ref';
  const recGain = typeof reviewMix.solo === 'number' ? 0 : gain(reviewMix.rec);
  const synthFollows = !sheetOnly && source !== 'synth' && playerReady && scoreReady
    && reviewMix.solo !== 'rec' && !reviewMix.synth.muted;
  followRef.current = synthFollows;
  useEffect(() => { if (audio.current) audio.current.volume = recGain; }, [recGain, audioSrc]);
  useEffect(() => {
    const at = atRef.current;
    if (!at || !playerReady) return;
    at.masterVolume = sheetOnly || source === 'synth' ? (mix.synth.volume ?? 100) / 100 : synthFollows ? gain(reviewMix.synth) : 0;
    if (!synthFollows && !sheetOnly && source !== 'synth') at.pause();
  }, [synthFollows, sheetOnly, source, mix.synth.volume, reviewMix.synth, playerReady]);
  const playbackBars = sheetOnly && !referencePlaybackBlocked ? sheetPlayback?.bars : undefined;
  const playbackStarts = useMemo(() => playbackBars?.map((bar) => bar.start) ?? [], [playbackBars]);
  const playingBar = playbackBars?.[lastAtOrBefore(playbackStarts, sheetTick)];

  const seekSec = useCallback((sec: number, moveCursor = true) => {
    const m = mapRef.current, at = atRef.current, el = audio.current;
    if (sheetOnly) {
      const t = Math.max(0, Math.min(sheetPlayback?.endSeconds ?? 0, sec));
      if (at && moveCursor) at.timePosition = t * 1000;
      setTime(t);
      return;
    }
    const t = Math.max(0, Math.min(duration, sec));
    if (m && at && moveCursor) {
      const tick = secToTick(m, t);
      curTick.current = tick;
      lastBar.current = -1;
      at.tickPosition = tick;
      // A paused seek fires no playedBeatChanged, so bring its bar into view here.
      reveal(at.boundsLookup?.findMasterBarByIndex(barAtTick(m, tick))?.realBounds);
    }
    if (el && sourceRef.current !== 'synth') el.currentTime = t;
    setTime(t);
  }, [duration, sheetOnly, sheetPlayback?.endSeconds, reveal]);

  const pauseAll = () => { audio.current?.pause(); atRef.current?.pause(); };

  const playRecording = useCallback((el: HTMLAudioElement) => {
    setPlayError(null);
    void el.play().catch((error) => {
      if (error.name !== 'AbortError' && el === audio.current) {
        setPlayError('無法播放這個音源，請切換播放來源後再試一次。');
      }
    });
  }, []);

  const startStop = useCallback(() => {
    const at = atRef.current, el = audio.current, m = mapRef.current, r = rangeRef.current;
    if (!scoreReady || referencePlaybackBlocked) return;
    if (sourceRef.current === 'synth') { if (at && playerReady) at.playPause(); return; }
    if (!el) return;
    if (!el.paused) { el.pause(); return; }
    if (r && m) {
      const s = tickToSec(m, r.startTick), e = tickToSec(m, r.endTick);
      if (el.currentTime < s - 0.05 || el.currentTime >= e) el.currentTime = Math.max(0, s);
    }
    playRecording(el);
  }, [scoreReady, playerReady, playRecording, referencePlaybackBlocked]);

  // Play/pause, with an optional count-in before playback starts. Pressing again during the count-in cancels it.
  const toggle = useCallback(() => {
    if (countInAbort.current) { countInAbort.current.abort(); return; }
    // A bar with an implausible detected tempo or a one-beat meter falls back to the song's average and 4 counts.
    const { tempo: barBpm, meter: barSig } = countInfo.current;
    const avg = project.analysis?.global_bpm;
    const bpm = barBpm && barBpm >= 30 && barBpm <= 300 ? barBpm : avg;
    const sig = barSig && barSig[0] >= 2 ? barSig : [4, 4];
    if (playing || !countIn.on || !bpm || !sig || !scoreReady || referencePlaybackBlocked) { startStop(); return; }
    const ac = new AbortController();
    countInAbort.current = ac;
    setCounting(true);
    void playCountIn(sig[0] * countIn.bars, beatSeconds(bpm, sig[1], speed), ac.signal).then(() => {
      countInAbort.current = null;
      setCounting(false);
      if (!ac.signal.aborted) startStop();
    });
  }, [playing, countIn, speed, scoreReady, referencePlaybackBlocked, startStop]);

  const stop = () => {
    pauseAll();
    if (sheetOnly) {
      const at = atRef.current;
      if (at) at.tickPosition = range?.startTick ?? 0;
      return;
    }
    seekSec(range && map ? tickToSec(map, range.startTick) : 0);
  };

  // Previous / next bar: the first press of "previous" returns to the start of the current bar.
  const stepBar = (dir: 1 | -1) => {
    const at = atRef.current;
    if (sheetOnly) {
      if (!playbackBars?.length || !playingBar || !at) return;
      const i = lastAtOrBefore(playbackStarts, sheetTick);
      const atStart = sheetTick - playingBar.start < 120;
      const target = Math.max(0, Math.min(playbackBars.length - 1, dir > 0 ? i + 1 : atStart ? i - 1 : i));
      const tick = playbackBars[target].start;
      if (range && (tick < range.startTick || tick >= range.endTick)) clearRange();
      at.tickPosition = tick;
      return;
    }
    if (!map) return;
    const i = barAtSec(map, time), start = tickToSec(map, map.barTicks[i]);
    const target = Math.max(0, Math.min(map.barTicks.length - 1, dir > 0 ? i + 1 : time - start < 0.3 ? i - 1 : i));
    seekSec(tickToSec(map, map.barTicks[target]));
  };

  const changeSource = (s: string) => {
    pauseAll();
    setPlaying(false);
    setPlayError(null);
    pendingSeek.current = time;
    if (s === 'synth') seekSec(time);
    setSource(s);
  };

  const switchView = (v: View) => {
    choseView.current = true;
    if (v === view) return;
    pauseAll();
    setPlaying(false);
    curTick.current = 0;
    if (audio.current) audio.current.currentTime = 0;
    pendingSeek.current = 0;
    if (v === 'ref') {
      // The reference has its own timeline; only its synth playback is meaningful.
      if (sourceRef.current !== 'synth') recSource.current = sourceRef.current;
      setSource('synth');
      if (panel !== 'export') setPanel(null);
      setVisible(null);
    } else if (view === 'ref') {
      setSource(recSource.current);
      setVisible(null);
    }
    setView(v);
  };

  const changeSpeed = (v: number) => {
    setSpeed(v);
    const el = audio.current;
    if (el) { el.playbackRate = v; el.defaultPlaybackRate = v; }
  };

  const toggleLoop = useCallback(() => {
    if (!referencePlaybackBlocked) setLoop((v) => !v);
  }, [referencePlaybackBlocked]);

  const applyPlaybackRange = (next: Range, first: number, last: number) => {
    const at = atRef.current;
    if (!at) return false;
    rangeRef.current = next;
    at.playbackRange = next;
    const staff = at.tracks[0]?.staves[0];
    const startBeat = staff?.bars[first]?.voices[0]?.beats[0];
    const endBeat = staff?.bars[last]?.voices[0]?.beats.at(-1);
    if (first <= last && startBeat && endBeat && at.boundsLookup?.findBeat(startBeat) && at.boundsLookup.findBeat(endBeat)) {
      at.highlightPlaybackRange(startBeat, endBeat);
    }
    setRange(next);
    if (!sheetOnly && map) seekSec(tickToSec(map, next.startTick));
    else at.tickPosition = next.startTick;
    return true;
  };

  const setBarRange = (first: number, last: number) => {
    if (first < 0 || last < first) return false;
    if (!sheetOnly) {
      if (!map || last >= map.barTicks.length) return false;
      return applyPlaybackRange({ startTick: map.barTicks[first], endTick: map.barTicks[last + 1] ?? endTickOf(map) }, first, last);
    }
    if (!playbackBars) return false;
    const startPass = first === last && playingBar?.index === first
      ? lastAtOrBefore(playbackStarts, sheetTick)
      : playbackBars.findIndex((bar, index) => bar.index === first
        && playbackBars[index + last - first]?.index === last
        && playbackBars.slice(index, index + last - first + 1).every((played, offset) => played.index === first + offset));
    const start = playbackBars[startPass];
    const end = playbackBars[startPass + last - first];
    return !!start && !!end && applyPlaybackRange({ startTick: start.start, endTick: end.end }, first, last);
  };

  const setRangeFromSeconds = (a: number, b: number) => {
    if (!map) return;
    const first = barAtSec(map, Math.min(a, b));
    const lastTick = Math.max(map.barTicks[first], secToTick(map, Math.max(a, b)) - 1);
    if (setBarRange(first, barAtTick(map, lastTick))) setLoop(true);
  };

  const listenBar = (b: number) => {
    if (!setBarRange(b, b)) return;
    loopRef.current = true;
    setLoop(true);
    if (source === 'synth') {
      if (atRef.current && playerReady) {
        atRef.current.isLooping = true;
        atRef.current.play();
      }
    } else if (audio.current) playRecording(audio.current);
  };

  const clearRange = () => {
    const at = atRef.current;
    if (at) { at.playbackRange = null; clearScoreHighlight(at); }
    rangeRef.current = null;
    setRange(null);
  };

  const show = (sel: number[] | null) => {
    const at = atRef.current;
    setVisible(sel);
    if (sel?.length === 1) {
      setPartTrack(sel[0]);
      const track = reviewTracks.find((item) => item.name === tracks[sel[0]]?.name);
      if (track && view !== 'ref') setCorrTrack(track.id);
    }
    if (!at?.score) return;
    clearScoreHighlight(at);
    const requested = sel === null ? at.score.tracks : sel.map((i) => at.score!.tracks[i]);
    updateNotation(at, notationMode(notationOptions(tracks, sel), staffRef.current), requested);
    at.renderTracks(requested);
  };

  const applyDisplay = (nextStaff: StaffMode, nextZoom: number) => {
    staffRef.current = nextStaff;
    setStaff(nextStaff); setZoom(nextZoom);
    const at = atRef.current;
    if (!at) return;
    if (updateNotation(at, notationMode(staffOptions, nextStaff), at.tracks, nextZoom)) at.render();
  };
  const zoomStep = (dir: 1 | -1) => {
    const i = ZOOMS.indexOf(zoom), next = ZOOMS[Math.max(0, Math.min(ZOOMS.length - 1, (i < 0 ? 3 : i) + dir))];
    if (next !== zoom) applyDisplay(staff, next);
  };

  const shownLows = useMemo(() => {
    const ticks = lows.filter((l) => visible === null || visible.includes(l.track)).map((l) => l.tick);
    return [...new Set(ticks)];
  }, [lows, visible]);

  const jumpLow = (dir: 1 | -1) => {
    const m = mapRef.current;
    if (!m) return;
    const cur = curTick.current;
    const target = dir > 0 ? shownLows.find((t) => t > cur + 10) : [...shownLows].reverse().find((t) => t < cur - 10);
    if (target !== undefined) {
      const r = rangeRef.current;
      if (r && (target < r.startTick || target >= r.endTick)) clearRange();
      seekSec(tickToSec(m, target));
    }
  };

  // --- alignment editing ---
  const canAnchor = selTick != null && source !== 'synth' && !!map && !!saved && !saving;
  const addAnchor = useCallback(() => {
    const el = audio.current, m = mapRef.current;
    if (!canAnchor || selTick == null || !el || !m) return;
    el.pause();
    setTime(el.currentTime);
    const beat = tickToBeat(selTick);
    const seconds = Math.round(el.currentTime * 1000) / 1000;
    const next = anchors.filter((a) => a.beat !== beat).concat({ beat, seconds }).sort((a, b) => a.beat - b.beat);
    const i = next.findIndex((a) => a.beat === beat);
    const before = next[i - 1], after = next[i + 1];
    if ((before && before.seconds >= seconds) || (after && after.seconds <= seconds)) {
      const other = before && before.seconds >= seconds ? before : after!;
      setAlignNote(`順序相反：${describeTick(m, selTick)}（${fmtPrecise(seconds)}）與 ${describeTick(m, other.beat * TICKS_PER_BEAT)}（${fmtPrecise(other.seconds)}）。`);
      return;
    }
    setAnchors(next);
    setAlignNote(null);
    // The selected beat now maps exactly to the current time; put the cursor there.
    if (atRef.current) atRef.current.tickPosition = selTick;
  }, [anchors, canAnchor, selTick]);

  const removeAnchor = (beat: number) => { setAnchors(anchors.filter((a) => a.beat !== beat)); setAlignNote(null); };
  const jumpAnchor = (a: AlignmentAnchor) => { setSelTick(Math.round(a.beat * TICKS_PER_BEAT)); seekSec(a.seconds); };
  const changeOffset = (v: number) => {
    if (!Number.isFinite(v) || Math.abs(v) > 3600) return;
    setOffset(Math.round(v * 1000) / 1000);
  };

  const saveAlignment = async () => {
    if (!saved) return;
    setSaving(true);
    setAlignError(null);
    try {
      const r = await api.saveAlignment(pid, { score_hash: saved.score_hash, revision: saved.revision, offset, anchors });
      setSaved(r); setOffset(r.offset); setAnchors(r.anchors); setAlignNote(null);
    } catch (e: any) {
      setAlignError(`儲存失敗：${e.message ?? e}`);
    } finally {
      setSaving(false);
    }
  };
  const revertAlignment = () => {
    if (!saved) return;
    setOffset(saved.offset); setAnchors(saved.anchors); setAlignNote(null);
  };

  // Guitar Pro style keys: Space plays/pauses, L loops, ←/→ step a bar (the note editor keeps the arrows),
  // Home returns to the start, [ and ] step the speed, M toggles the metronome, A adds an anchor while aligning.
  // Ctrl+C / Ctrl+V copy and paste the selected bars of a track, Ctrl+Z / Ctrl+Y (or Ctrl+Shift+Z) undo and redo.
  const keyActions = useRef({ stepBar, stop, changeSpeed, speed });
  keyActions.current = { stepBar, stop, changeSpeed, speed };
  const editKeys = useRef<{ undo: () => void; redo: () => void; copy: () => void; paste: () => void } | null>(null);
  useEffect(() => {
    if (!active) return;
    const onKey = (e: KeyboardEvent) => {
      const tag = (e.target as HTMLElement | null)?.tagName;
      if (tag && ['INPUT', 'SELECT', 'TEXTAREA'].includes(tag)) return;
      if ((e.ctrlKey || e.metaKey) && !e.altKey && !e.defaultPrevented && editKeys.current) {
        const key = e.key.toLowerCase(), edit = editKeys.current;
        if (key === 'z' && !e.shiftKey) { e.preventDefault(); edit.undo(); }
        else if (key === 'y' || (key === 'z' && e.shiftKey)) { e.preventDefault(); edit.redo(); }
        else if (key === 'c' && !window.getSelection()?.toString()) { e.preventDefault(); edit.copy(); }
        else if (key === 'v') { e.preventDefault(); edit.paste(); }
        return;
      }
      if (tag && ['BUTTON', 'A'].includes(tag)) return;
      if (e.ctrlKey || e.metaKey || e.altKey || e.defaultPrevented) return;
      const keys = keyActions.current;
      const editing = panelRef.current === 'edit';
      if (!editing && (e.key === 'ArrowLeft' || e.key === 'ArrowRight')) {
        e.preventDefault();
        keys.stepBar(e.key === 'ArrowLeft' ? -1 : 1);
        return;
      }
      if (e.repeat) return;
      if (e.code === 'Space') { e.preventDefault(); toggle(); }
      else if (e.key === 'Home') { e.preventDefault(); keys.stop(); }
      else if (e.key === '[' || e.key === ']') {
        const index = SPEEDS.findIndex((s) => s >= keys.speed);
        const next = SPEEDS[Math.max(0, Math.min(SPEEDS.length - 1, (index < 0 ? SPEEDS.length - 1 : index) + (e.key === ']' ? 1 : -1)))];
        keys.changeSpeed(e.key === '[' && index > 0 && SPEEDS[index] !== keys.speed ? SPEEDS[index - 1] : next);
      }
      else if (e.key === 'm' || e.key === 'M') setMetronome((on) => !on);
      else if (e.key === 'l' || e.key === 'L') toggleLoop();
      else if ((e.key === 'a' || e.key === 'A') && panelRef.current === 'align') addAnchor();
    };
    window.addEventListener('keydown', onKey);
    return () => window.removeEventListener('keydown', onKey);
  }, [active, toggle, toggleLoop, addAnchor]);

  // Memoised so the waveform canvas is not redrawn on every clock tick.
  const lowSecs = useMemo(() => (map ? shownLows.map((t) => tickToSec(map, t)) : []), [map, shownLows]);
  const barSecs = useMemo(() => (map ? map.barTicks.map((t) => tickToSec(map, t)) : []), [map]);
  const anchorSecs = useMemo(() => anchors.map((a) => a.seconds), [anchors]);
  const plainMap = useMemo(() => (base ? buildMap(base, offset, []) : null), [base, offset]);
  const editSpan = useMemo<[number, number] | null>(() => {
    if (panel !== 'edit' || !map || corrBar >= map.barTicks.length) return null;
    return [tickToSec(map, map.barTicks[corrBar]), tickToSec(map, map.barTicks[corrBar + 1] ?? endTickOf(map))];
  }, [panel, map, corrBar]);

  const summary = project.score;
  const baseBpm = project.analysis?.global_bpm;
  const isRef = view === 'ref';
  const dirty = !!saved && !sameAlignment(saved, { offset, anchors });
  const selPredicted = selTick != null && map ? tickToSec(map, selTick) : null;
  const selAnchor = selTick != null ? anchors.find((a) => a.beat === tickToBeat(selTick)) : undefined;
  const barTicks = sheetOnly ? playbackStarts : map?.barTicks;
  const rangeStart = range && barTicks?.length ? lastAtOrBefore(barTicks, range.startTick) : null;
  const rangeEnd = range && barTicks?.length ? lastAtOrBefore(barTicks, range.endTick - 1) : null;
  const firstRangeBar = rangeStart == null ? null : playbackBars ? playbackBars[rangeStart].index : rangeStart;
  const lastRangeBar = rangeEnd == null ? null : playbackBars ? playbackBars[rangeEnd].index : rangeEnd;
  const rangeFollowsScore = !playbackBars || (rangeStart != null && rangeEnd != null
    && playbackBars.slice(rangeStart, rangeEnd + 1).every((bar, offset) => bar.index === playbackBars[rangeStart].index + offset));
  const rangeBars: [number, number] | null = firstRangeBar != null && lastRangeBar != null && rangeFollowsScore
    ? [firstRangeBar + 1, lastRangeBar + 1] : null;
  const rangeSecs: [number, number] | null = range && map ? [tickToSec(map, range.startTick), tickToSec(map, range.endTick)] : null;
  const sourceLabel = (s: string) => (s === 'input' ? '原曲' : `${familyLabel(s)}分軌`);

  // Position display.
  const barIdx = sheetOnly ? playingBar?.index ?? 0 : map ? barAtSec(map, time) : 0;
  const barTotal = isRef ? refInfo?.meters.length ?? 0 : bars.length;
  const meter = isRef ? refInfo?.meters[barIdx] : bars[barIdx] ? [bars[barIdx].numerator, bars[barIdx].denominator] : undefined;
  const tempo = isRef ? refInfo?.tempo : bars[barIdx]?.bpm ?? project.analysis?.global_bpm;
  countInfo.current = { tempo, meter };
  // One loop button: with a range it toggles looping; without one it loops the current bar.
  const loopClick = () => {
    if (range || loop) { toggleLoop(); return; }
    if (setBarRange(barIdx, barIdx)) setLoop(true);
  };
  const endSec = sheetOnly ? referencePlaybackBlocked ? undefined : sheetPlayback?.endSeconds : duration;

  useEffect(() => {
    if (!scoreReady || (source === 'synth' && !playerReady) || !restoreReview.current) return;
    const restore = restoreReview.current;
    if (sheetOnly) {
      const at = atRef.current;
      const end = playbackBars?.at(-1)?.end;
      if (!at || !playbackBars || end == null || restore.sheetTick == null) return;
      const selection = restore.sheetRange;
      if (selection && selection.endTick <= end) {
        const first = playbackBars[lastAtOrBefore(playbackStarts, selection.startTick)].index;
        const last = playbackBars[lastAtOrBefore(playbackStarts, selection.endTick - 1)].index;
        applyPlaybackRange(selection, first, last);
      }
      at.tickPosition = Math.min(restore.sheetTick, end);
    } else {
      if (!map) return;
      if (restore.bars) setBarRange(restore.bars[0] - 1, restore.bars[1] - 1);
      seekSec(restore.seconds);
    }
    restoreReview.current = null;
  }, [map, playbackBars, playerReady, scoreReady, seekSec, sheetOnly, source]);

  useEffect(() => onUnsavedChange(corrDirty > 0 || dirty), [corrDirty, dirty, onUnsavedChange]);

  const selectReviewVersion = (version: 'tx' | 'fixed') => {
    if (viewRef.current !== 'ref') {
      const seconds = sourceRef.current === 'synth' ? time : audio.current?.currentTime ?? time;
      restoreReview.current = {
        seconds, bars: nextRange.current ?? rangeBars, sheetTick: sheetOnly ? atRef.current?.tickPosition ?? sheetTick : null,
        sheetRange: sheetOnly ? rangeRef.current : null,
      };
      nextRange.current = null;
      pauseAll();
      setView(version);
    }
  };

  const showEditedScore = (path: string) => {
    selectReviewVersion('fixed');
    setFixedPath(path);
    setFixedStale(false);
    setFixedRev((version) => version + 1);
  };

  const refreshEditedScore = async (change?: Review, invalidate = false) => {
    setFixedStale(true);
    setReviewError(null);
    if (change) setReview(change);
    if (change || invalidate) setCacheEpoch((epoch) => epoch + 1);
    try {
      const latest = change ?? await loadReview();
      if (!latest?.revision) {
        if (viewRef.current === 'fixed') selectReviewVersion('tx');
        setFixedPath(null);
        setFixedStale(false);
        return true;
      }
      const { path } = await api.exportCorrections(pid);
      showEditedScore(path);
      return true;
    } catch (error) {
      setReviewError(error instanceof Error ? error.message : '無法更新修訂譜。');
      return false;
    }
  };

  const addTrack = async (track: NewReviewTrack) => {
    if (!review || reviewBusy || corrDirty) return;
    setReviewBusy(true);
    setReviewError(null);
    try {
      const result = await reviewApi.addTrack(pid, review, track);
      setVisible(null);
      setNewTrackId(result.track_id);
      await refreshEditedScore(result);
    } catch (error) {
      setReviewError(error instanceof Error ? error.message : '無法新增軌道。');
      void loadReview().catch(() => undefined);
      throw error;
    } finally {
      setReviewBusy(false);
    }
  };

  // The bars a copy or paste works on: the selected range, else the clicked bar, else the playhead's bar.
  const pickedBars = (): [number, number] => rangeBars ? [rangeBars[0] - 1, rangeBars[1] - 1]
    : selTick != null ? [corrBar, corrBar] : [barIdx, barIdx];
  const barsText = (first: number, last: number) => (first === last ? `第 ${first + 1} 小節` : `第 ${first + 1}–${last + 1} 小節`);
  const editBlocked = () => {
    if (isRef) { notify('參考譜不能修改', 'warn'); return true; }
    if (rerunning) { notify('重新轉譜中：完成後換成新的譜，現在只能看', 'warn'); return true; }
    if (!review || reviewBusy) return true;
    if (corrDirty > 0) { notify('先儲存或還原改音草稿', 'warn'); return true; }
    return false;
  };
  const copyBars = () => {
    if (isRef || !review) return;
    if (!editTrack) { notify('先在左側選一條軌道', 'warn'); return; }
    const [first, last] = pickedBars();
    setClip({ trackId: editTrack.id, kind: editTrack.kind, name: editTrack.name, first, last });
    notify(`已複製 ${editTrack.name} ${barsText(first, last)}`);
  };
  const pasteBars = async () => {
    if (!clip) { notify('還沒有複製小節', 'warn'); return; }
    if (editBlocked() || !review) return;
    if (!editTrack) { notify('先在左側選一條軌道', 'warn'); return; }
    if (editTrack.kind !== clip.kind) { notify(`${clip.name} 的小節只能貼到同類型的軌道`, 'warn'); return; }
    const first = pickedBars()[0], last = first + clip.last - clip.first;
    if (last >= review.bars.length) { notify('貼上的範圍超出樂譜結尾', 'warn'); return; }
    setReviewBusy(true);
    try {
      await reviewApi.pasteBars(pid, review, { track_id: editTrack.id, source_track_id: clip.trackId,
        source_first: clip.first, source_last: clip.last, first });
      nextRange.current = [first + 1, last + 1];
      await refreshEditedScore(undefined, true);
      notify(`已貼上到 ${editTrack.name} ${barsText(first, last)}`);
    } catch (error) {
      notify(error instanceof Error ? error.message : '貼上失敗', 'warn');
    } finally {
      setReviewBusy(false);
    }
  };
  const stepHistory = async (kind: 'undo' | 'redo') => {
    // An unsaved note edit is undone in the note editor first, as one more step of the same history.
    if (correctionHistory.current?.[kind]()) return;
    if (editBlocked() || !review) return;
    if (kind === 'undo' ? !review.can_undo : !review.can_redo) { notify(kind === 'undo' ? '沒有可以復原的修改' : '沒有可以重做的修改', 'warn'); return; }
    setReviewBusy(true);
    try {
      await reviewApi[kind](pid, review);
      await refreshEditedScore(undefined, true);
      notify(kind === 'undo' ? '已復原' : '已重做');
    } catch (error) {
      notify(error instanceof Error ? error.message : '無法復原', 'warn');
    } finally {
      setReviewBusy(false);
    }
  };
  editKeys.current = isRef ? null : {
    undo: () => void stepHistory('undo'), redo: () => void stepHistory('redo'),
    copy: copyBars, paste: () => void pasteBars(),
  };

  // Split a combined guitar into rhythm and lead by register, or merge the two back; both undo with Ctrl+Z.
  const splitTrack = async (trackId: string, partner?: string) => {
    if (editBlocked() || !review) return;
    setReviewBusy(true);
    try {
      await reviewApi.edit(pid, review, partner ? 'merge-tracks' : 'split-guitar',
        partner ? { track_id: trackId, other_track_id: partner } : { track_id: trackId });
      setVisible(null);
      await refreshEditedScore(undefined, true);
      notify(partner ? '已合併吉他' : '已分成節奏與主奏兩軌');
    } catch (error) {
      notify(error instanceof Error ? error.message : '無法分開這一軌', 'warn');
    } finally {
      setReviewBusy(false);
    }
  };

  const regionBoundaries = (first: number, last: number) => {
    if (!map || last >= map.barTicks.length || !scoreReady) return null;
    const ticks = [...map.barTicks.slice(first, last + 1), map.barTicks[last + 1] ?? endTickOf(map)];
    const times = ticks.map((tick) => Math.max(0, Math.min(duration, tickToSec(map, tick))));
    return times.every((seconds, index) => index === 0 || seconds > times[index - 1]) ? times : null;
  };

  if (!transcriptionFile) {
    return <div className="ws-empty"><I.score size={28} /><p>這次執行沒有可預覽的樂譜檔。</p></div>;
  }

  const trackMeta = (t: { name: string; family: string; strings: number }) => {
    if (isRef) return [familyLabel(t.family), t.strings && t.family !== 'drums' ? `${t.strings} 弦` : null].filter(Boolean).join(' · ');
    const info = (view === 'fixed' ? reviewTracks : summary?.tracks)?.find((s) => s.name === t.name);
    if (!info) return familyLabel(t.family);
    const parts = [info.info?.tuning_name ? String(info.info.tuning_name) : familyLabel(info.family), `${info.notes} 音`];
    return parts.join(' · ');
  };
  const trackLow = (name: string) => {
    const info = isRef ? undefined : (view === 'fixed' ? reviewTracks : summary?.tracks)?.find((s) => s.name === name);
    return info && info.notes > 0 && info.low_conf ? Math.round((info.low_conf / info.notes) * 100) : null;
  };

  const attach = async (file: File | undefined) => {
    if (!file) return;
    setAttaching(true);
    setAttachError(null);
    try { await onAttachReference(file); } catch (e: any) { setAttachError(String(e.message ?? e)); }
    finally { setAttaching(false); if (refInput.current) refInput.current.value = ''; }
  };

  const removeReference = async () => {
    setAttaching(true);
    setAttachError(null);
    try { await onClearReference(); } catch (e: any) { setAttachError(String(e.message ?? e)); }
    finally { setAttaching(false); }
  };

  const togglePanel = (p: Panel) => setPanel(panel === p ? null : p);

  const part = partTrack == null ? null : tracks[partTrack];
  const availableVoices = new Set<number>();
  if (panel === 'export' && part) {
    for (const staff of atRef.current?.score?.tracks[part.index]?.staves ?? []) {
      for (const bar of staff.bars) for (const voice of bar.voices) {
        if (voice.beats.some((beat) => beat.notes.length > 0)) availableVoices.add(voice.index + 1);
      }
    }
  }
  const exportVoice = availableVoices.has(partVoice) ? partVoice : undefined;
  const xmlVersion = !isRef && review && (view === 'tx' || (!fixedStale && review.revision > 0))
    ? { score_hash: review.score_hash, revision: view === 'fixed' ? review.revision : 0 }
    : null;
  const xmlTrack = part && (view === 'fixed' ? reviewTracks : summary?.tracks)?.[part.index];
  const canExportPartXml = !!xmlVersion && !!xmlTrack && xmlTrack.name === part?.name;
  const fullScoreFile = isRef ? reference?.filename : view === 'fixed' ? 'corrected.gp' : transcriptionFile;
  const reviewNotice = reviewError && <div className="msg bad" role="alert"><I.error />{reviewError}
    <button className="btn link" disabled={reviewBusy} onClick={() => {
      setReviewError(null);
      if (review?.revision && fixedStale) void refreshEditedScore();
      else if (review) void loadReview().catch((error: Error) => setReviewError(error.message));
      else setReviewAttempt((attempt) => attempt + 1);
    }}>重試</button>
  </div>;
  const exportPart = async (format: PartFormat, full = false) => {
    const at = atRef.current;
    const score = at?.score;
    if (!scoreReady || !at || !score || partRequest.current || (!full && !part)) return;
    const controller = new AbortController();
    partRequest.current = controller;
    setExporting(true);
    setExportError(null);
    try {
      let data: string | Uint8Array;
      if (format === 'musicxml' && xmlVersion && (full || (canExportPartXml && xmlTrack))) {
        data = await reviewApi.musicXml(pid, xmlVersion, controller.signal,
          full || !xmlTrack ? undefined : { track: xmlTrack.id, voice: exportVoice });
      } else if (format !== 'musicxml' && part) {
        if (displayedStaff !== 'numbered') {
          data = exportScorePart(score, part.index, format, exportVoice);
        } else {
          setStaffNotation(score, []);
          try {
            data = exportScorePart(score, part.index, format, exportVoice);
          } finally {
            setStaffNotation(score, at.tracks);
          }
        }
      } else return;
      if (!controller.signal.aborted) {
        const outputPart = !full && part ? {
          index: part.index, name: exportVoice == null ? part.name : `${part.name} 第 ${exportVoice} 聲部`,
        } : undefined;
        downloadScorePart(data, score.title || fullScoreFile?.replace(/\.[^.]+$/, '') || project.meta.name, format, outputPart);
      }
    } catch (error) {
      if (!controller.signal.aborted) setExportError(error instanceof Error ? error.message : '分譜匯出失敗。');
    } finally {
      partRequest.current = null;
      setExporting(false);
    }
  };

  return (
    <div className="ws">
      <div className="transport" role="toolbar" aria-label="播放控制">
        <div className="tgroup">
          <button className="tbtn" onClick={() => setRailOpen((v) => !v)} aria-pressed={railOpen}
            aria-label={railOpen ? '收起軌道清單' : '展開軌道清單'} title={railOpen ? '收起軌道清單' : '展開軌道清單'}><I.sidebar /></button>
          <button className="tbtn" onClick={() => stepBar(-1)} disabled={referencePlaybackBlocked} aria-label="上一小節" title="上一小節（←）"><I.skipBack /></button>
          <button className="tbtn play" onClick={toggle} disabled={!scoreReady || referencePlaybackBlocked || (source === 'synth' && !playerReady)}
            aria-label={counting ? '取消預備拍' : playing ? '暫停' : '播放'}
            title={counting ? '預備拍中，再按一次取消' : playing ? '暫停（空白鍵）' : countIn.on ? '播放，先數預備拍（空白鍵）' : '播放（空白鍵）'}>
            {counting ? <I.metronome /> : playing ? <I.pause /> : <I.play />}
          </button>
          <button className="tbtn" onClick={() => stepBar(1)} disabled={referencePlaybackBlocked} aria-label="下一小節" title="下一小節（→）"><I.skipFwd /></button>
          <button className={`tbtn ${loop ? 'on' : ''}`} onClick={loopClick} aria-pressed={loop}
            disabled={!scoreReady || referencePlaybackBlocked || (source === 'synth' && !playerReady)}
            aria-label="循環" title={range ? '循環這段範圍（L）' : '循環目前小節（L）'}><I.loop /></button>
          <button className={`tbtn ${metronome ? 'on' : ''}`} onClick={() => setMetronome((on) => !on)} aria-pressed={metronome}
            aria-label="節拍器" title="節拍器（M）"><I.metronome /></button>
        </div>

        <div className="pos" aria-live="off">
          <span className="pos-bar" title="小節">{barTotal ? barIdx + 1 : '–'}<small>/{barTotal || '–'}</small></span>
          <span className="pos-time" title="時間">{fmtPrecise(time)}</span>
          <span title="速度"><NoteGlyph value={1} size={12} />{tempo ? Math.round(tempo) : '–'}</span>
          <span title="拍號">{meter ? `${meter[0]}/${meter[1]}` : '–'}</span>
          {rerunning && <span className="pos-note rerun" title="重新轉譜中：完成後會換成新的譜，現在只能看"><I.refresh size={13} /></span>}
          {isRef
            ? <span className="pos-note" title={referencePlaybackBlocked ? '參考譜僅供預覽' : '參考譜唯讀，可用合成音試聽'}><I.lock size={12} /></span>
            : <span title="調">{summary?.key?.name ?? '–'}</span>}
          {range && firstRangeBar != null && lastRangeBar != null && (
            <span className="pos-range" title="播放範圍">
              <I.loop size={12} />{!rangeFollowsScore ? `${firstRangeBar + 1} → ${lastRangeBar + 1}`
                : firstRangeBar === lastRangeBar ? firstRangeBar + 1 : `${firstRangeBar + 1}–${lastRangeBar + 1}`}
              <button className="pos-x" onClick={clearRange} aria-label="清除範圍" title="清除範圍"><I.close size={11} /></button>
            </span>
          )}
        </div>

        <div className="tgroup">
          <select className="tselect bare" aria-label="播放速度" title="播放速度：[ 慢一級、] 快一級" value={speed} onChange={(e) => changeSpeed(Number(e.target.value))}>
            {(SPEEDS.includes(speed) ? SPEEDS : [...SPEEDS, speed].sort((a, b) => a - b))
              .map((s) => <option key={s} value={s}>
                {baseBpm ? `${Math.round(baseBpm * s)} BPM · ${Math.round(s * 100)}%` : `${Math.round(s * 100)}%`}</option>)}
          </select>
        </div>

        {!isRef && <div className="tgroup">
          <button className="tbtn" onClick={() => void stepHistory('undo')} disabled={reviewBusy || !review}
            aria-label="復原" title="復原（Ctrl+Z）"><I.undo /></button>
          <button className="tbtn" onClick={() => void stepHistory('redo')} disabled={reviewBusy || !review}
            aria-label="重做" title="重做（Ctrl+Y）"><I.redo /></button>
          <button className="tbtn" onClick={copyBars} disabled={!review} aria-label="複製小節"
            title="複製選取的小節（Ctrl+C）"><I.copy /></button>
          <button className="tbtn" onClick={() => void pasteBars()} disabled={reviewBusy || !review || !clip} aria-label="貼上小節"
            title={clip ? `貼上 ${clip.name} ${barsText(clip.first, clip.last)}（Ctrl+V）` : '貼上（Ctrl+V）'}><I.paste /></button>
        </div>}

        <span className="spacer" />

        {!isRef && !scoreOnly && (
          <div className="tgroup lows">
            <button className="tbtn" disabled={!shownLows.length} onClick={() => jumpLow(-1)} aria-label="上一個低信心音" title="上一個低信心音"><I.left /></button>
            <span className={`lowcount ${shownLows.length ? '' : 'none'}`} title="低信心音（橘色），用左右箭頭逐一檢查"><I.warn />{shownLows.length}</span>
            <button className="tbtn" disabled={!shownLows.length} onClick={() => jumpLow(1)} aria-label="下一個低信心音" title="下一個低信心音"><I.right /></button>
          </div>
        )}
        <div className="tgroup popwrap" onMouseLeave={() => setViewMenu(false)}>
          <button className={`tbtn ${viewMenu ? 'on' : ''}`} onClick={() => setViewMenu((v) => !v)} aria-expanded={viewMenu}
            aria-label="顯示" title="顯示：譜表與縮放"><I.eye /></button>
          {viewMenu && (
            <div className="pop" role="dialog" aria-label="顯示">
              {loadedUrl === scoreUrl && staffOptions.length > 0 && <div className="pop-list" role="group" aria-label="譜表">
                {staffOptions.map((mode) => (
                  <button key={mode} className={displayedStaff === mode ? 'on' : ''} aria-pressed={displayedStaff === mode}
                    title={mode === 'numbered' ? '以數字顯示單旋律譜' : undefined}
                    onClick={() => applyDisplay(mode, zoom)}>{displayedStaff === mode ? <I.check /> : <span className="pop-ic" />}{STAFF[mode].label}</button>
                ))}
              </div>}
              <div className="zoom">
                <button className="tbtn" onClick={() => zoomStep(-1)} disabled={zoom <= ZOOMS[0]} aria-label="縮小" title="縮小"><I.zoomOut /></button>
                <span className="mono">{Math.round(zoom * 100)}%</span>
                <button className="tbtn" onClick={() => zoomStep(1)} disabled={zoom >= ZOOMS[ZOOMS.length - 1]} aria-label="放大" title="放大"><I.zoomIn /></button>
              </div>
            </div>
          )}
        </div>
        <span className="tsep" />
        <div className="tgroup tools">
          <button className={`tbtn ${panel === 'edit' ? 'on' : ''}`} aria-pressed={panel === 'edit'} disabled={isRef}
            onClick={() => togglePanel('edit')} title="改音：逐音編輯" aria-label="改音">
            <I.edit />{corrDirty > 0 && <span className="count">{corrDirty}</span>}
          </button>
          <button className={`tbtn ${panel === 'region' ? 'on' : ''}`} aria-pressed={panel === 'region'} disabled={isRef}
            onClick={() => togglePanel('region')} title="選區：校正一段小節" aria-label="選區"><I.layers /></button>
          {!scoreOnly && <button className={`tbtn ${panel === 'align' ? 'on' : ''}`} aria-pressed={panel === 'align'} disabled={isRef}
            onClick={() => togglePanel('align')} title={isRef ? '參考譜不與錄音同步' : '對齊：樂譜與錄音'} aria-label="對齊">
            <I.align />{(dirty || saved?.stale || alignError) && <span className={`dot ${alignError || saved?.stale ? 'bad' : ''}`} />}
          </button>}
          <button className={`tbtn ${panel === 'song' ? 'on' : ''}`} aria-pressed={panel === 'song'} disabled={isRef}
            onClick={() => togglePanel('song')} title="樂曲：移調、調弦、和弦與歌詞" aria-label="樂曲"><I.song /></button>
          <button className={`tbtn ${panel === 'marks' ? 'on' : ''}`} aria-pressed={panel === 'marks'} disabled={isRef}
            onClick={() => togglePanel('marks')} title="奏法與記號：推弦、滑音、力度、鼓的奏法" aria-label="奏法與記號"><I.note /></button>
          <button className={`tbtn ${panel === 'practice' ? 'on' : ''}`} aria-pressed={panel === 'practice'}
            onClick={() => togglePanel('practice')} title="練習：預備拍、速度訓練、調音器" aria-label="練習"><I.practice /></button>
          <button className={`tbtn ${panel === 'export' ? 'on' : ''}`} aria-pressed={panel === 'export'}
            onClick={() => togglePanel('export')} title="匯出與分譜" aria-label="匯出"><I.download /></button>
        </div>
      </div>

      {!isRef && project.waveform && (
        <Timeline wave={project.waveform} duration={duration} barSecs={barSecs} lows={lowSecs} anchors={anchorSecs}
          range={rangeSecs} span={editSpan} time={time} onSeek={seekSec} onSelect={setRangeFromSeconds} />
      )}

      {!scoreOnly && <audio ref={audio} src={audioSrc} preload="auto"
        onLoadedMetadata={(e) => {
          const el = e.currentTarget;
          el.playbackRate = speed; el.defaultPlaybackRate = speed;
          (el as any).preservesPitch = true;
          el.currentTime = Math.min(pendingSeek.current, el.duration || pendingSeek.current);
        }}
        onPlay={() => setPlaying(true)} onPause={() => { setPlaying(false); if (followRef.current) atRef.current?.pause(); }}
        onEnded={(e) => {
          const el = e.currentTarget;
          const m = mapRef.current, r = rangeRef.current;
          const start = m && r ? Math.max(0, tickToSec(m, r.startTick)) : 0;
          if (loopRef.current && start < el.duration) {
            el.currentTime = start;
            playRecording(el);
          } else setPlaying(false);
        }} />}

      <div className={`ws-body ${panel ? "has-insp" : ""} ${railOpen ? "" : "no-rail"}`}>
        <aside className="rail" aria-label="樂譜與軌道" hidden={!railOpen}>
          <div className="popwrap rail-src" onMouseLeave={() => setSourceMenu(false)}>
            <button className="rail-pick" onClick={() => setSourceMenu((v) => !v)} aria-expanded={sourceMenu} title="切換樂譜版本">
              {isRef ? <I.book /> : view === 'fixed' ? <I.corrected /> : <I.score />}
              <span className="rr-name">{isRef ? '參考譜' : view === 'fixed' ? '修正版' : scoreOnly ? '匯入樂譜' : '轉譜結果'}</span>
              {view === 'fixed' && fixedStale && <I.warn size={12} className="warn" />}
              <I.chevronDown size={12} />
            </button>
            {sourceMenu && (
              <div className="pop" role="menu" aria-label="樂譜版本">
                <div className="pop-list">
                  <button role="menuitem" className={view === 'tx' ? 'on' : ''} onClick={() => { switchView('tx'); setSourceMenu(false); }}>
                    <I.score />{scoreOnly ? '匯入樂譜' : '轉譜結果'}</button>
                  {fixedPath && <button role="menuitem" className={view === 'fixed' ? 'on' : ''} onClick={() => { switchView('fixed'); setSourceMenu(false); }}
                    title={fixedStale ? '譜面待更新' : '已儲存的修改'}><I.corrected />修正版</button>}
                  {reference && <button role="menuitem" className={isRef ? 'on' : ''} onClick={() => { switchView('ref'); setSourceMenu(false); }}
                    title={reference.filename}><I.book />參考譜</button>}
                </div>
                <div className="pop-list sub">
                  <button role="menuitem" disabled={attaching} onClick={() => { refInput.current?.click(); setSourceMenu(false); }}
                    title="Guitar Pro、MusicXML">{reference ? <I.refresh /> : <I.plus />}{attaching ? '上傳中…' : reference ? '更換參考譜' : '附加參考譜'}</button>
                  <button role="menuitem" onClick={() => { onImportScore(); setSourceMenu(false); }}><I.file />從 PDF 加入參考譜</button>
                  {reference && <button role="menuitem" disabled={attaching} onClick={() => { void removeReference(); setSourceMenu(false); }}><I.trash />移除參考譜</button>}
                  {project.meta.original && <a role="menuitem" href={api.fileUrl(pid, encPath(project.meta.original))}
                    download={project.meta.filename}><I.download />下載原始檔</a>}
                </div>
              </div>
            )}
          </div>
          <input ref={refInput} type="file" accept={REFERENCE_FORMATS.join(',')} aria-label="附加參考譜" hidden
            onChange={(e) => void attach(e.target.files?.[0])} />
          {attachError && <div className="msg bad rail-msg" role="alert"><I.error />{attachError}</div>}

          {!isRef && !scoreOnly && <div className={`mix-row rec ${recGain === 0 || source === 'synth' ? 'quiet' : ''}`}>
            <span className="mix-ic" title="錄音"><I.wave /></span>
            <select className="mix-src" aria-label="錄音來源" title="錄音來源" value={source} onChange={(e) => changeSource(e.target.value)}>
              <option value="input">原曲</option>
              {stemNames.map((n) => <option key={n} value={n}>{sourceLabel(n)}</option>)}
              <option value="synth">不播錄音</option>
            </select>
            {source !== 'synth' && <MixButtons mix={reviewMix.rec} solo={reviewMix.solo === 'rec'} name="錄音"
              onMute={() => setReviewMix((m) => ({ ...m, rec: { ...m.rec, muted: !m.rec.muted } }))}
              onSolo={() => setReviewMix((m) => ({ ...m, solo: m.solo === 'rec' ? null : 'rec' }))}
              onVolume={(volume) => setReviewMix((m) => ({ ...m, rec: { ...m.rec, volume, muted: false } }))} />}
          </div>}
          {!sheetOnly && source !== 'synth' && <div className={`mix-row synth ${synthFollows ? '' : 'quiet'}`}>
            <span className="mix-ic" title="樂譜合成音"><I.note /></span>
            <span className="rr-name" title={playerReady ? '樂譜合成音，跟著錄音播放' : '合成音載入中'}>合成音</span>
            <MixButtons mix={reviewMix.synth} name="合成音"
              onMute={() => setReviewMix((m) => ({ ...m, synth: { ...m.synth, muted: !m.synth.muted } }))}
              onVolume={(volume) => setReviewMix((m) => ({ ...m, synth: { ...m.synth, volume, muted: false } }))} />
          </div>}
          <div className="mix-head">
            <button className={`rail-row ${visible === null ? 'sel' : ''}`} aria-pressed={visible === null} onClick={() => show(null)}
              title={`全部軌道（${tracks.length} 軌）`}>
              <I.layers /><span className="rr-name">全部軌道</span>
            </button>
            <button className={`tbtn sm ${mix.followVisible ? 'on' : ''}`} aria-pressed={mix.followVisible}
              onClick={() => setMix({ ...mix, followVisible: !mix.followVisible })}
              title={mix.followVisible ? '只播放顯示的軌道（按一下改成全部）' : '播放全部軌道（按一下改成只播顯示的）'} aria-label="只播放顯示的軌道"><I.eye size={14} /></button>
          </div>
          {tracks.map((t) => {
            const sel = visible?.length === 1 && visible[0] === t.index;
            const low = trackLow(t.name);
            const settings = mix.tracks[t.index] ?? {};
            const name = tracks.filter((o) => o.family === t.family).length > 1 ? t.name : familyLabel(t.family) || t.name;
            const change = (value: TrackMix) => setMix((current) => ({
              ...current, tracks: { ...current.tracks, [t.index]: { ...current.tracks[t.index], ...value } },
            }));
            const silent = settings.muted || (typeof mix.solo === 'number' && mix.solo !== t.index) || mix.solo === 'rec';
            const edited = isRef ? undefined : reviewTracks.find((item) => item.name === t.name);
            const splitFrom = edited?.info?.split_from_name;
            const partner = splitFrom ? reviewTracks.find((item) => item.id !== edited!.id && item.info?.split_from_name === splitFrom) : undefined;
            const firstOfPair = !!partner && reviewTracks.indexOf(edited!) < reviewTracks.indexOf(partner);
            const canSplit = !!review && edited?.kind === 'tab' && edited.family === 'guitar' && !splitFrom;
            return (
              <div key={t.index} className={`trk-row ${sel ? 'sel' : ''} ${silent ? 'quiet' : ''}`} style={{ ['--tc' as string]: trackColor(t.index) }}>
                <button className={`rail-row ${sel ? 'sel' : ''} ${visible && visible.length > 1 && visible.includes(t.index) ? 'part' : ''}`}
                  aria-pressed={sel} onClick={() => show([t.index])} title={`${t.name}・${trackMeta(t)}`}>
                  {familyIcon(t.family)}
                  <span className="rr-name">{name}</span>
                  {low != null && <span className="rr-low" title="低信心音比例">{low}%</span>}
                </button>
                {(canSplit || firstOfPair) && <button type="button" className="tbtn sm trk-split" disabled={reviewBusy}
                  onClick={() => void splitTrack(edited!.id, firstOfPair ? partner!.id : undefined)}
                  title={firstOfPair ? '合併回一軌吉他' : '分開吉他：依音域分成節奏（低音和弦）與主奏（高音）兩軌'}
                  aria-label={firstOfPair ? '合併吉他' : '分開吉他'}>{firstOfPair ? <I.layers size={14} /> : <I.split size={14} />}</button>}
                <MixButtons mix={settings} solo={mix.solo === t.index} name={name}
                  onMute={() => change({ muted: !settings.muted })}
                  onSolo={() => setMix({ ...mix, solo: mix.solo === t.index ? null : t.index })}
                  onVolume={(volume) => change({ volume, muted: false })} />
              </div>
            );
          })}
        </aside>
        <div className="stage">
          {!panel && reviewNotice}
          {loadError && <div className="msg bad stage-msg" role="alert"><I.error />{loadError}</div>}
          {playError && <div className="msg bad stage-msg" role="alert"><I.error />{playError}</div>}
          {referencePlaybackBlocked && <div className="msg stage-msg" role="status"><I.info />這份參考譜的反覆記號無法可靠地播放，仍可看譜及下載原檔。</div>}
          {!scoreReady && !loadError && (loadedUrl ? <div className="stage-busy" role="status"><ShapeLoader size={20} />繪製中</div>
            : <div className="stage-skeleton"><PageLoading text="正在繪製樂譜" /></div>)}
          <div className="scorewrap" ref={wrap}><div className="page" ref={host} /></div>
          {flash && <div key={flash.seq} className={`flash ${flash.tone ?? ''}`} role="status">
            {flash.tone === 'warn' ? <I.warn /> : <I.check />}{flash.text}</div>}
        </div>

        <aside className="insp" hidden={!panel} aria-label="審譜工具">
          <div className="insp-tabs">
            <h2 className="insp-title">{panel ? PANEL_TITLES[panel] : ''}</h2>
            <span className="spacer" />
            <button className="tbtn" onClick={() => setPanel(null)} aria-label="關閉面板" title="關閉"><I.close /></button>
          </div>
          <div className="insp-body" hidden={panel !== 'edit'}>
            <CorrectionPanel key={`${pid}|${scoreVersion}`}
              projectId={pid} active={active && panel === 'edit' && !reviewBusy} guitars={reviewTracks} cacheEpoch={cacheEpoch}
              trackId={editorTrack} setTrackId={setCorrTrack} bar={corrBar} setBar={setCorrBar}
              bars={bars} playheadBar={scoreReady ? barIdx : null} focus={focus}
              onListen={listenBar} onDirty={setCorrDirty} onSaved={() => void refreshEditedScore()}
              onExported={showEditedScore} history={correctionHistory} />
          </div>
          <div className="insp-body" hidden={panel !== 'region'}>
            <div className="al">
              {corrDirty > 0 && <p className="al-state">先儲存或還原「改音」的草稿，再修改選區或軌道。</p>}
              {!review && !reviewError && <p className="al-state" role="status">載入修訂譜…</p>}
              {review && <>
                <TempoMapEditor projectId={pid} version={review} bars={review.bars}
                  trackId={editorTrack ?? undefined}
                  selection={rangeBars ? { first: rangeBars[0], last: rangeBars[1] } : undefined}
                  disabled={corrDirty > 0} onBusy={setReviewBusy}
                  onChanged={async () => { await refreshEditedScore(undefined, true); }} />
                <RegionReview projectId={pid} review={review}
                  blocked={corrDirty > 0 || reviewBusy} trackId={editorTrack} setTrackId={setCorrTrack} newTrackId={newTrackId}
                  range={rangeBars} playhead={barIdx} barCount={barTotal} stems={stemNames} scoreOnly={scoreOnly}
                  boundaries={regionBoundaries} onSelect={setBarRange} onBusy={setReviewBusy}
                  onChange={() => refreshEditedScore(undefined, true)} />
                <details>
                  <summary>新增樂器軌</summary>
                  <ReviewTrackForm review={review} disabled={reviewBusy || corrDirty > 0} submit={addTrack} />
                </details>
              </>}
            </div>
          </div>
          <div className="insp-body" hidden={panel !== 'align'}>
            <div className="al">
              <div className="al-state">
                {anchors.length === 0
                  ? <>依節拍偵測推估{offset ? `，整體位移 ${fmtDelta(offset)}` : ''}</>
                  : <>{anchors.length} 個錨點，其餘位置依節奏推估</>}
              </div>
              <Hint text="先點選譜上的拍，再把錄音移到同一拍，最後設為錨點（A 鍵）。" />
              {saved?.stale && <div className="msg warn"><I.warn />樂譜重新產生過，舊對齊已失效。</div>}
              {alignError && (
                <div className="msg bad" role="alert"><I.error />{alignError}
                  <button className="btn link" onClick={loadAlignment}>重新載入</button></div>
              )}
              {alignNote && <div className="msg warn" role="status"><I.warn />{alignNote}</div>}

              <div className="kv">
                <span className="kv-k">選取的拍</span>
                {selTick != null && map ? (
                  <span className="kv-v">{describeTick(map, selTick)}
                    <small>{selAnchor ? `錨點 ${fmtPrecise(selAnchor.seconds)}` : `推估 ${fmtPrecise(selPredicted!)}`}</small></span>
                ) : <span className="kv-v dim">在樂譜上點選</span>}
              </div>
              <div className="kv">
                <span className="kv-k">錄音位置</span>
                {source === 'synth' ? <span className="kv-v dim">請把播放來源改為原曲或分軌</span> : (
                  <span className="kv-v mono">{fmtPrecise(time)}
                    {selPredicted != null && !selAnchor && <small>{fmtDelta(time - selPredicted)}</small>}</span>
                )}
              </div>
              {source !== 'synth' && (
                <div className="seg nudges" role="group" aria-label="微調錄音位置">
                  {NUDGES.map((d) => (
                    <button key={d} onClick={() => seekSec(time + d, false)} title="只移動錄音，不移動樂譜游標">
                      {d > 0 ? '+' : '−'}{Math.abs(d)}
                    </button>
                  ))}
                </div>
              )}
              {selPredicted != null && source !== 'synth' && (
                <button className="btn" onClick={() => seekSec(selPredicted, false)}>
                  <I.target />跳到推估位置
                </button>
              )}
              <button className="btn primary block" disabled={!canAnchor} onClick={addAnchor} title="A 鍵">
                <I.anchor />{selAnchor ? '更新錨點' : '設為錨點'}<kbd>A</kbd>
              </button>
              <div className="kv">
                <span className="kv-k">整體位移</span>
                <span className="kv-v">
                  <input type="number" step={0.01} value={offset} disabled={anchors.length > 0 || !saved} aria-label="整體位移（秒）"
                    title={anchors.length > 0 ? '有錨點時以錨點為準' : undefined}
                    onChange={(e) => changeOffset(Number(e.target.value))} /> 秒
                </span>
              </div>

              {anchors.length > 0 && map && plainMap && (
                <table className="al-list">
                  <thead><tr><th>位置</th><th>錄音</th><th title="錨點和節奏推估的差">修正</th><th /></tr></thead>
                  <tbody>
                    {anchors.map((a) => (
                      <tr key={a.beat}>
                        <td>{describeTick(map, a.beat * TICKS_PER_BEAT)}</td>
                        <td className="mono">{fmtPrecise(a.seconds)}</td>
                        <td className="mono dim">{fmtDelta(a.seconds - tickToSec(plainMap, a.beat * TICKS_PER_BEAT))}</td>
                        <td className="acts">
                          <button className="tbtn sm" onClick={() => jumpAnchor(a)} aria-label="跳到錨點" title="跳到"><I.target size={14} /></button>
                          <button className="tbtn sm" onClick={() => removeAnchor(a.beat)} aria-label="刪除錨點" title="刪除"><I.trash size={14} /></button>
                        </td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              )}

              <div className="ne-foot">
                <span className={`ne-status ${dirty ? 'dirty' : ''}`} role="status">
                  {saving ? '儲存中…' : dirty ? '未儲存' : saved ? '已同步' : ''}
                </span>
                <button className="btn" disabled={!dirty || saving} onClick={revertAlignment}><I.undo />還原</button>
                <button className="btn primary" disabled={(!dirty && !saved?.stale) || saving || !saved} onClick={saveAlignment}><I.save />儲存</button>
              </div>
            </div>
          </div>
          <div className="insp-body" hidden={panel !== 'song'}>
            {review ? <div className="al">
              <SongScoreEditor projectId={pid} version={review} tracks={review.tracks} trackId={editorTrack}
                tunings={review.tunings}
                firstBar={rangeBars ? rangeBars[0] : barIdx} lastBar={rangeBars ? rangeBars[1] : barIdx}
                barCount={review.bars.length} disabled={corrDirty > 0 || reviewBusy} onBusy={setReviewBusy}
                onChanged={async () => { await refreshEditedScore(undefined, true); }} />
              {editTrack?.kind === 'staff' && <KeyboardEditor projectId={pid} version={review} track={editTrack}
                firstBar={rangeBars ? rangeBars[0] : barIdx} lastBar={rangeBars ? rangeBars[1] : barIdx}
                disabled={corrDirty > 0 || reviewBusy} onBusy={setReviewBusy}
                onChanged={async () => { await refreshEditedScore(undefined, true); }} />}
            </div> : <p className="al-state" role="status">{reviewError ?? '載入修訂譜…'}</p>}
          </div>
          <div className="insp-body" hidden={panel !== 'marks'}>
            {review && editTrack ? <div className="al">
              {editTrack.kind === 'drums'
                ? <DrumNoteEditor projectId={pid} version={review} trackId={editTrack.id}
                    selection={rangeBars ? { first: rangeBars[0], last: rangeBars[1] } : { first: barIdx, last: barIdx }}
                    disabled={corrDirty > 0 || reviewBusy} onBusy={setReviewBusy}
                    onSaved={() => { void refreshEditedScore(undefined, true); }} />
                : <TechniqueEditor projectId={pid} version={review} track={editTrack}
                    bar={rangeBars ? rangeBars[0] : barIdx} barCount={review.bars.length}
                    selection={rangeBars ? { first: rangeBars[0], last: rangeBars[1] } : undefined}
                    disabled={corrDirty > 0 || reviewBusy} onBusy={setReviewBusy}
                    onChanged={async () => { await refreshEditedScore(undefined, true); }} />}
              <NotationMarksEditor projectId={pid} version={review} trackId={editTrack.id}
                trackKind={editTrack.kind as 'tab' | 'staff' | 'drums'} keyboard={editTrack.family === 'piano'}
                bar={rangeBars ? rangeBars[0] : barIdx} barMarks={(review.bars[rangeBars ? rangeBars[0] : barIdx] as any)?.marks}
                selection={rangeBars ? { first: rangeBars[0], last: rangeBars[1] } : undefined}
                disabled={corrDirty > 0 || reviewBusy} onBusy={setReviewBusy}
                onSaved={() => { void refreshEditedScore(undefined, true); }} />
            </div> : <p className="al-state" role="status">{reviewError ?? (review ? '先在左側選一條軌道。' : '載入修訂譜…')}</p>}
          </div>
          <div className="insp-body" hidden={panel !== 'practice'}>
            <SoundFontSetup onReady={() => atRef.current?.loadSoundFont('/api/soundfont/file', false)} />
            <PracticePanel countIn={countIn} onCountIn={setCountIn} playing={playing} hasRange={!!range} loop={loop}
              time={time} speed={speed} onSpeed={changeSpeed} onLoop={setLoop} />
          </div>
          <div className="insp-body" hidden={panel !== 'export'}>
            <div className="al">
              <label className="al">
                分譜軌道
                <select value={partTrack ?? ''} disabled={!scoreReady || exporting}
                  onChange={(event) => {
                    setPartTrack(event.target.value === '' ? null : Number(event.target.value));
                    setPartVoice(0);
                  }}>
                  <option value="">選擇軌道</option>
                  {tracks.map((track) => <option key={track.index} value={track.index}>{track.name || `軌道 ${track.index + 1}`}</option>)}
                </select>
              </label>
              {availableVoices.size > 1 && <label className="al">
                匯出聲部
                <select value={exportVoice ?? 0} disabled={!scoreReady || exporting}
                  onChange={(event) => setPartVoice(Number(event.target.value))}>
                  <option value={0}>整條軌道</option>
                  {[...availableVoices].sort((left, right) => left - right).map((voice) =>
                    <option key={voice} value={voice}>第 {voice} 聲部</option>)}
                </select>
              </label>}
              <button className="btn primary block" disabled={!scoreReady || !part || exporting} onClick={() => void exportPart('gp')}>
                <I.download />下載分譜 Guitar Pro
              </button>
              <button className="btn block" disabled={!scoreReady || !part || exporting} onClick={() => void exportPart('mid')}>
                <I.download />下載分譜 MIDI
              </button>
              {!isRef && (
                <button className="btn block" disabled={!scoreReady || !canExportPartXml || exporting} onClick={() => void exportPart('musicxml')}>
                  <I.download />下載分譜 MusicXML
                </button>
              )}
              {exporting && <span className="al-state" role="status">正在產生分譜…</span>}
              {exportError && <div className="msg bad" role="alert"><I.error />{exportError}</div>}
              {!isRef && (corrDirty > 0 || fixedStale) && (
                <div className="al-state" role="status">有改音尚未寫入修正版。請在「改音」儲存並匯出，再選擇修正版下載分譜。</div>
              )}
              {scoreUrl && fullScoreFile && <a className="btn block" href={scoreUrl} download={isRef ? fullScoreFile : exportFilename(project.meta.name, fullScoreFile)}><I.download />下載整份樂譜</a>}
              {xmlVersion && <button className="btn block" disabled={!scoreReady || exporting} onClick={() => void exportPart('musicxml', true)}>
                <I.download />下載整份 MusicXML
              </button>}
              <PdfExport score={scoreReady ? atRef.current?.score ?? null : null}
                tracks={tracks.map((track) => ({ index: track.index, name: track.name }))}
                defaultTrack={partTrack} title={project.meta.name} disabled={exporting} />
              {!isRef && !scoreOnly && <BackingTrackExport projectId={pid} disabled={exporting} />}
              {!isRef && review && <RevisionExports projectId={pid} version={review}
                disabled={reviewBusy || corrDirty > 0 || exporting} />}
              {!isRef && !scoreOnly && <ContributionExport key={`${pid}:${review?.score_hash}:${review?.revision}`}
                projectId={pid} version={review} disabled={corrDirty > 0 || !review?.revision} />}
            </div>
          </div>
          {panel && reviewNotice}
        </aside>
      </div>

      <div className="statusbar">
        {isRef ? (
          <span>{reference?.filename}</span>
        ) : (
          <>
            {project.analysis?.global_bpm != null && <span>平均 {Math.round(project.analysis.global_bpm * 10) / 10} BPM</span>}
            <span>{bars.length} 小節</span>
            {summary?.key && <span>{summary.key.name}</span>}
            {shownLows.length > 0 && <span className="low"><i />低信心</span>}
          </>
        )}
        <span className="spacer" />
        <Hint icon={<I.keyboard size={15} />} text={`快捷鍵　Space 播放／暫停　← → 上下小節　Home 回到開頭　[ ] 速度　M 節拍器　L 循環${isRef ? '' : '　Ctrl+C／Ctrl+V 複製貼上小節　Ctrl+Z／Ctrl+Y 復原重做'}${panel === 'align' ? '　A 設錨點' : ''}`} />
      </div>
    </div>
  );
}

function clearScoreHighlight(at: alphaTab.AlphaTabApi) {
  const beat = at.tracks[0]?.staves[0]?.bars[0]?.voices[0]?.beats[0];
  if (beat) at.highlightPlaybackRange(beat, beat);
  else at.clearPlaybackRangeHighlight();
}

function Timeline({ wave, duration, barSecs, lows, anchors, range, span, time, onSeek, onSelect }: {
  wave: Waveform; duration: number; barSecs: number[]; lows: number[]; anchors: number[];
  range: [number, number] | null; span: [number, number] | null; time: number;
  onSeek: (t: number) => void; onSelect: (a: number, b: number) => void;
}) {
  const box = useRef<HTMLDivElement>(null);
  const canvas = useRef<HTMLCanvasElement>(null);
  const drag = useRef<{ x0: number; t0: number; moved: boolean } | null>(null);
  const [draft, setDraft] = useState<[number, number] | null>(null);
  const [width, setWidth] = useState(0);

  useEffect(() => {
    const el = box.current;
    if (!el) return;
    const ro = new ResizeObserver(() => setWidth(el.clientWidth));
    ro.observe(el);
    return () => ro.disconnect();
  }, []);

  useEffect(() => {
    const c = canvas.current;
    if (!c || !width) return;
    const dpr = window.devicePixelRatio || 1;
    c.width = width * dpr;
    c.height = c.clientHeight * dpr;
    const g = c.getContext('2d')!;
    const css = getComputedStyle(c);
    const col = (name: string, fallback: string) => css.getPropertyValue(name).trim() || fallback;
    const W = c.width, H = c.height, RULER = 15 * dpr, LOWH = 3 * dpr;
    g.clearRect(0, 0, W, H);
    const x = (t: number) => (t / Math.max(duration, 1e-6)) * W;
    if (barSecs.length) {
      const px = W / barSecs.length;
      const step = [1, 2, 4, 8, 16, 32].find((s) => s * px >= 6 * dpr) ?? 64;
      const label = [1, 2, 4, 8, 16, 32, 64].find((s) => s * px >= 30 * dpr) ?? 128;
      g.fillStyle = col('--line', '#d6dae1');
      barSecs.forEach((t, i) => { if (i % step === 0) g.fillRect(Math.round(x(t)), RULER, 1, H - RULER); });
      g.fillStyle = col('--faint', '#8b93a1');
      g.font = `${10 * dpr}px "Segoe UI", system-ui, sans-serif`;
      g.textBaseline = 'middle';
      barSecs.forEach((t, i) => {
        if (i % label) return;
        g.fillRect(Math.round(x(t)), RULER - 5 * dpr, 1, 5 * dpr);
        g.fillText(String(i + 1), Math.round(x(t)) + 3 * dpr, RULER / 2);
      });
    }
    g.fillStyle = col('--line', '#d6dae1');
    g.fillRect(0, RULER - 1, W, 1);
    drawWave(g, wave, 0, RULER + 2 * dpr, W, H - RULER - LOWH - 4 * dpr, col('--wave', '#8a95a8'));
    g.fillStyle = col('--low', '#c96a00');
    for (const t of lows) g.fillRect(Math.round(x(t)), H - LOWH, Math.max(1, dpr * 2), LOWH);
    g.fillStyle = col('--accent', '#1f5fd1');
    for (const t of anchors) {
      const ax = x(t);
      g.beginPath(); g.moveTo(ax - 4 * dpr, RULER); g.lineTo(ax + 4 * dpr, RULER); g.lineTo(ax, RULER + 6 * dpr); g.fill();
      g.fillRect(Math.round(ax), RULER, Math.max(1, dpr), H - RULER);
    }
  }, [wave, duration, barSecs, lows, anchors, width]);

  const timeAt = (clientX: number) => {
    const r = box.current!.getBoundingClientRect();
    return Math.max(0, Math.min(1, (clientX - r.left) / r.width)) * duration;
  };
  const shown = draft ?? range;
  const pct = (t: number) => `${(t / Math.max(duration, 1e-6)) * 100}%`;

  return (
    <div className="timeline" ref={box} role="slider" aria-label="播放位置" tabIndex={0}
      aria-valuemin={0} aria-valuemax={Math.round(duration)} aria-valuenow={Math.round(time)} aria-valuetext={fmtTime(time)}
      onKeyDown={(e) => {
        if (e.key === 'ArrowRight') { e.preventDefault(); onSeek(time + 5); }
        else if (e.key === 'ArrowLeft') { e.preventDefault(); onSeek(time - 5); }
      }}
      onPointerDown={(e) => {
        e.currentTarget.setPointerCapture(e.pointerId);
        drag.current = { x0: e.clientX, t0: timeAt(e.clientX), moved: false };
      }}
      onPointerMove={(e) => {
        const d = drag.current;
        if (!d) return;
        if (!d.moved && Math.abs(e.clientX - d.x0) < 5) return;
        d.moved = true;
        const t = timeAt(e.clientX);
        setDraft([Math.min(d.t0, t), Math.max(d.t0, t)]);
      }}
      onPointerUp={(e) => {
        const d = drag.current;
        drag.current = null;
        setDraft(null);
        if (!d) return;
        if (d.moved) onSelect(d.t0, timeAt(e.clientX));
        else onSeek(d.t0);
      }}
      onPointerCancel={() => { drag.current = null; setDraft(null); }}>
      <canvas ref={canvas} />
      {span && <div className="tl-span" style={{ left: pct(span[0]), width: pct(span[1] - span[0]) }} />}
      {shown && <div className="tl-range" style={{ left: pct(shown[0]), width: pct(shown[1] - shown[0]) }} />}
      <div className="tl-head" style={{ left: pct(time) }} />
    </div>
  );
}

const TRACK_COLORS = ['#ff8a3d', '#f5c542', '#4fd1c5', '#a78bfa', '#5b8cff', '#ff6b9a', '#7bd88f', '#e0a86b'];
const trackColor = (index: number) => TRACK_COLORS[index % TRACK_COLORS.length];

function MixButtons({ mix, solo, name, onMute, onSolo, onVolume }: {
  mix: TrackMix; solo?: boolean; name: string; onMute: () => void; onSolo?: () => void; onVolume: (volume: number) => void;
}) {
  const volume = mix.muted ? 0 : mix.volume ?? 100;
  return <div className="mix-ctl" role="group" aria-label={`${name}混音`}>
    <button type="button" className={`tbtn sm mute ${mix.muted ? 'on' : ''}`} aria-pressed={!!mix.muted} onClick={onMute}
      title={mix.muted ? `取消靜音：${name}` : `靜音：${name}`} aria-label={`靜音 ${name}`}>{mix.muted ? <I.mute size={14} /> : <I.speaker size={14} />}</button>
    {onSolo && <button type="button" className={`tbtn sm solo ${solo ? 'on' : ''}`} aria-pressed={!!solo} onClick={onSolo}
      title={`獨奏：${name}`} aria-label={`獨奏 ${name}`}><I.headphones size={14} /></button>}
    <input type="range" className="mix-vol" min={0} max={100} value={volume} aria-label={`${name}音量`}
      title={`${name}音量 ${volume}%`} style={{ ['--v' as string]: `${volume}%` }}
      onChange={(event) => onVolume(Number(event.target.value))} />
  </div>;
}
