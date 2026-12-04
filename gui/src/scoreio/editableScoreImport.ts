import type { model } from '@coderline/alphatab';
import type { BarInfo } from '../shared/api';
import { t } from '../shared/i18n';

const quarter = 960;
const quarterFraction = (ticks: number) => `${ticks}/${quarter}`;
const meters = [1, 2, 4, 8, 16, 32];
const midi = (value: number) => Number.isInteger(value) && value >= 0 && value <= 127;
const regularOttava: model.Ottavia = 2;
const normalAccent: model.AccentuationType = 1;
const heavyAccent: model.AccentuationType = 2;
const onBeatGrace: model.GraceType = 1;
const beforeBeatGrace: model.GraceType = 2;
// Layout writes off-grid imported rhythms exactly in 1/48-quarter units; even units always fit.
const exactRhythmTicks = quarter / 24;
export const maxEditableTracks = 24;

type ImportKey = { fifths: number; mode: 'major' | 'minor' };
type ImportBar = Omit<BarInfo, 'beat_times'> & {
  start_q: string; start_beat: number; end_time: number; key?: ImportKey;
};
type ImportNote = {
  bar: number; pos_q: string; dur_q: string; voice: number; pitch: number; velocity: number;
  string?: number; fret?: number; onset: number; offset: number; sources: string[]; flags: string[];
  marks?: { grace: { interval: number; on_beat?: true } };
};
type ImportTrack = {
  id: string; name: string; kind: 'tab' | 'staff' | 'drums'; family: string; midi_program: number;
  tuning: number[]; grid: [number, number, number][]; notes: ImportNote[];
  info?: { staff_clef?: 'F4' | 'C3' | 'C4'; transposition?: number };
};
type Candidate =
  | { name: string; track: ImportTrack; remappedBars?: number[]; companionOf?: string }
  | { name: string; reason: string; canSplitVoices?: true };
type MeterChange = { bar: number; original: string; effective: string };

function assignTwoVoices(overlaps: Map<number, Set<number>>): Map<number, number> | undefined {
  const indices = [...overlaps.keys()].sort((first, second) => first - second);
  const assigned = new Map<number, number>();
  for (const index of indices) {
    if (assigned.has(index)) continue;
    assigned.set(index, index === indices[1] ? 2 : 1);
    const pending = [index];
    for (const source of pending) {
      const otherVoice = 3 - assigned.get(source)!;
      for (const neighbour of overlaps.get(source)!) {
        const previous = assigned.get(neighbour);
        if (previous === otherVoice) continue;
        if (previous !== undefined) return undefined;
        assigned.set(neighbour, otherVoice);
        pending.push(neighbour);
      }
    }
  }
  return assigned;
}

function assignSplitVoices(voicesByBar: model.Voice[][]): Map<number, number> | undefined {
  const overlaps = new Map<number, Set<number>>();
  for (const voices of voicesByBar) {
    for (const { index } of voices) {
      if (!overlaps.has(index)) overlaps.set(index, new Set());
    }
    if (voices.length === 2) {
      const [first, second] = voices;
      overlaps.get(first.index)!.add(second.index);
      overlaps.get(second.index)!.add(first.index);
    }
  }
  return assignTwoVoices(overlaps);
}

function recoverVoiceAssignment(voicesByBar: model.Voice[][]):
  { assignment: Map<number, number>; remappedBars: number[] } | { reason: string; canSplitVoices?: true } {
  const overlaps = new Map<number, Set<number>>();
  for (const [index, voices] of voicesByBar.entries()) {
    for (const voice of voices) {
      if (!overlaps.has(voice.index)) overlaps.set(voice.index, new Set());
    }
    const spans = voices.flatMap((voice) => voice.beats.filter((beat) => beat.notes.length).map((beat) => ({
      voice: voice.index, start: beat.displayStart, end: beat.displayStart + beat.displayDuration,
    }))).sort((left, right) => left.start - right.start);
    let active: typeof spans = [];
    for (const span of spans) {
      active = active.filter((earlier) => earlier.end > span.start);
      if (active.some((earlier) => earlier.voice === span.voice)) {
        return { reason: t('scoreio.reasonSelfOverlap', { bar: index + 1 }) };
      }
      if (active.length === 2) return { reason: t('scoreio.reasonThreeVoices', { bar: index + 1 }), canSplitVoices: true };
      for (const earlier of active) {
        overlaps.get(span.voice)!.add(earlier.voice);
        overlaps.get(earlier.voice)!.add(span.voice);
      }
      active.push(span);
    }
  }
  const assignment = assignTwoVoices(overlaps);
  if (!assignment) return { reason: t('scoreio.reasonVoiceMapping'), canSplitVoices: true };
  return {
    assignment,
    remappedBars: voicesByBar.flatMap((voices, index) =>
      voices.some((voice) => assignment.get(voice.index) !== voice.index + 1) ? [index + 1] : []),
  };
}

function importStaff(
  staff: model.Staff, id: string, name: string, bars: ImportBar[], clef: typeof model.Clef,
  uniqueName: (base: string) => string, { split = false, recover = false, splitVoices = false } = {},
): Candidate[] {
  const voicesByBar = bars.map((_, index) =>
    (staff.bars[index]?.voices ?? []).filter((voice) => voice.beats.some((beat) => beat.notes.length)));
  const unsupportedBar = voicesByBar.findIndex((voices) =>
    voices.length > 2 || (!split && voices.some((voice) => voice.index > 1)));
  let voiceNumbers = split && unsupportedBar === -1 ? assignSplitVoices(voicesByBar) : undefined;
  let remappedBars: number[] | undefined;
  if (unsupportedBar !== -1 || (split && !voiceNumbers)) {
    if (!recover) return [{ name, reason: unsupportedBar !== -1
      ? t('scoreio.reasonThirdVoice', { bar: unsupportedBar + 1 })
      : t('scoreio.reasonVoiceMapping') }];
    const recovered = recoverVoiceAssignment(voicesByBar);
    if ('reason' in recovered) {
      return splitVoices && recovered.canSplitVoices
        ? importCompanionTracks(staff, id, name, bars, clef, uniqueName, voicesByBar)
        : [{ name, ...recovered }];
    }
    voiceNumbers = recovered.assignment;
    remappedBars = recovered.remappedBars;
  }
  return [importVoiceTrack(staff, id, name, bars, voicesByBar, {
    bass: staff.bars[0]?.clef === clef.F4, voiceNumbers, remappedBars,
    cClef: staff.bars[0]?.clef === clef.C3 ? 'C3' : staff.bars[0]?.clef === clef.C4 ? 'C4' : undefined,
  })];
}

function importCompanionTracks(
  staff: model.Staff, id: string, name: string, bars: ImportBar[], clef: typeof model.Clef,
  uniqueName: (base: string) => string, voicesByBar: model.Voice[][],
): Candidate[] {
  const labelForClef = new Map([[clef.G2, t('scoreio.clefTreble')], [clef.F4, t('scoreio.clefBass')], [clef.Neutral, t('scoreio.clefPercussion')]]);
  const groups = new Map<string, { voice: number; clef: model.Clef; bars: Map<number, model.Voice[]> }>();
  for (const [index, voices] of voicesByBar.entries()) {
    for (const voice of voices) {
      const bar = voice.bar;
      const supported = staff.isPercussion ? bar.clef === clef.Neutral
        : bar.clef === clef.G2 || (staff.tuning.length === 0 && bar.clef === clef.F4);
      if (!supported || bar.clefOttava !== regularOttava) {
        return [{ name, reason: t('scoreio.reasonClefSplit', { bar: index + 1 }) }];
      }
      const crossesTracks = voice.beats.some((beat) => beat.notes.some((note) => {
        const next = note.tieDestination?.beat.voice;
        return next && (next.index !== voice.index || next.bar.staff !== staff || next.bar.clef !== bar.clef);
      }));
      if (crossesTracks) return [{ name, reason: t('scoreio.reasonTieAcross', { bar: index + 1 }) }];
      const key = `${voice.index}-${bar.clef}`;
      let group = groups.get(key);
      if (!group) {
        group = { voice: voice.index, clef: bar.clef, bars: new Map() };
        groups.set(key, group);
      }
      group.bars.set(index, [voice]);
    }
  }
  if (groups.size > maxEditableTracks) {
    return [{ name, reason: t('scoreio.reasonTooManySplit', { n: groups.size, max: maxEditableTracks }) }];
  }
  const companions: Candidate[] = [];
  for (const [key, group] of [...groups].sort(([, left], [, right]) => left.voice - right.voice)) {
    const label = uniqueName(t('scoreio.voiceTrackName', { name, voice: group.voice + 1, clef: labelForClef.get(group.clef) ?? '' }));
    const track = importVoiceTrack(staff, `${id}-voice-${key}`, label, bars,
      bars.map((_, index) => group.bars.get(index) ?? []),
      { bass: group.clef === clef.F4, voiceNumbers: new Map([[group.voice, 1]]) });
    if ('reason' in track) return [{ name, reason: t('scoreio.trackReason', { name: label, reason: track.reason }) }];
    companions.push({ ...track, companionOf: name });
  }
  return companions;
}

function importVoiceTrack(
  staff: model.Staff, id: string, name: string, bars: ImportBar[], voicesByBar: model.Voice[][],
  { bass, voiceNumbers, remappedBars, cClef }: {
    bass: boolean; voiceNumbers?: Map<number, number>; remappedBars?: number[]; cClef?: 'C3' | 'C4';
  },
): Candidate {
  const track = staff.track;
  const drums = staff.isPercussion;
  const tuning = drums ? [] : staff.tuning.map((pitch) => pitch + staff.capo - staff.transpositionPitch);
  const tab = tuning.length > 0;
  if (tuning.length > 12 || !tuning.every(midi)) return { name, reason: t('scoreio.reasonTuning') };
  const result: ImportTrack = {
    id, name, kind: drums ? 'drums' : tab ? 'tab' : 'staff',
    family: drums ? 'drums' : tab ? (track.playbackInfo.program >= 32 && track.playbackInfo.program <= 39 ? 'bass' : 'guitar')
      : track.playbackInfo.program < 8 ? 'piano' : track.playbackInfo.program >= 52 && track.playbackInfo.program <= 54 ? 'vocals' : 'other',
    midi_program: drums ? 0 : track.playbackInfo.program, tuning, grid: [], notes: [],
  };
  if (!drums && !tab && (bass || cClef)) result.info = { staff_clef: bass ? 'F4' : cClef };
  // A transposing instrument (B♭ clarinet −2, horn −7, contrabass −12) keeps its written pitch on export.
  // Guitar and bass already read an octave lower by their clef, so their display octave is not kept.
  const shift = staff.displayTranspositionPitch;
  if (!drums && !tab && shift && Number.isInteger(shift) && Math.abs(shift) <= 36 && result.family !== 'guitar' && result.family !== 'bass') {
    result.info = { ...result.info, transposition: shift };
  }
  const ties = new Map<model.Note, { note: ImportNote; duration: number; end: number }>();
  let barStart = 0;
  for (const [index, bar] of bars.entries()) {
    const beatLength = quarter * 4 / bar.denominator;
    const barLength = bar.numerator * beatLength;
    const beats = new Map<number, Set<number>>();
    const remember = (tick: number) => {
      const cell = Math.floor(tick / beatLength);
      if (cell >= bar.numerator || tick % beatLength === 0) return;
      if (!beats.has(cell)) beats.set(cell, new Set());
      beats.get(cell)!.add(tick % beatLength);
    };
    for (const voice of voicesByBar[index]) {
      const voiceNumber = voiceNumbers?.get(voice.index) ?? voice.index + 1;
      let endOfPrevious = 0;
      let grace: model.Beat | undefined;
      const graceError = { name, reason: t('scoreio.reasonGrace', { bar: index + 1 }) };
      for (const beat of voice.beats) {
        if (!beat.notes.length) {
          if (grace) return graceError;
          continue;
        }
        if (beat.graceType !== 0) {
          if (grace || (beat.graceType !== beforeBeatGrace && beat.graceType !== onBeatGrace)) return graceError;
          grace = beat;
          continue;
        }
        const fresh: ImportNote[] = [];
        const start = beat.displayStart, duration = beat.displayDuration, end = start + duration;
        if (!Number.isInteger(start) || !Number.isInteger(duration) || duration <= 0 || start < endOfPrevious || end > barLength) {
          return { name, reason: t('scoreio.reasonDuration', { bar: index + 1 }) };
        }
        endOfPrevious = end;
        remember(start);
        remember(end);
        const positions = new Set<number>();
        for (const note of beat.notes) {
          const string = tab ? tuning.length + 1 - note.string : undefined;
          const fret = tab ? note.fret : undefined;
          const pitch = note.realValueWithoutHarmonic;
          if (drums && (!note.isPercussion || !midi(pitch))) {
            return { name, reason: t('scoreio.reasonDrum', { bar: index + 1 }) };
          }
          if (!midi(pitch) || (string != null && (!Number.isInteger(string) || !Number.isInteger(fret) || fret! < 0 || fret! > 36))) {
            return { name, reason: t('scoreio.reasonPitch', { bar: index + 1 }) };
          }
          if (string != null && tuning[string - 1] + fret! !== pitch) {
            return { name, reason: t('scoreio.reasonStringPitch', { bar: index + 1 }) };
          }
          const position = string ?? pitch;
          if (positions.has(position)) return { name, reason: t('scoreio.reasonOverlapPitch', { bar: index + 1 }) };
          positions.add(position);
          const secondsPerTick = 60 / (bar.bpm * quarter);
          const offset = bar.start_time + end * secondsPerTick;
          const flags: string[] = [];
          if (note.isStaccato) flags.push('staccato');
          if (note.accentuated === normalAccent) flags.push('accent');
          if (note.accentuated === heavyAccent) flags.push('marcato');
          if (note.isTieDestination) {
            if (flags.length) {
              return { name, reason: t('scoreio.reasonTieArticulation', { bar: index + 1 }) };
            }
            const tie = note.tieOrigin && ties.get(note.tieOrigin);
            if (!tie || tie.end !== barStart + start || tie.note.pitch !== pitch ||
                tie.note.voice !== voiceNumber || tie.note.string !== string) {
              return { name, reason: t('scoreio.reasonTieBroken', { bar: index + 1 }) };
            }
            tie.duration += duration;
            tie.end = barStart + end;
            tie.note.dur_q = quarterFraction(tie.duration);
            tie.note.offset = offset;
            if (note.tieDestination) ties.set(note, tie);
            continue;
          }
          const imported: ImportNote = {
            bar: index, pos_q: quarterFraction(start), dur_q: quarterFraction(duration), voice: voiceNumber,
            pitch, velocity: Math.min(127, 15 + note.dynamics * 16), string, fret,
            onset: bar.start_time + start * secondsPerTick, offset, sources: ['import'], flags,
          };
          result.notes.push(imported);
          fresh.push(imported);
          if (note.tieDestination) ties.set(note, { note: imported, duration, end: barStart + end });
        }
        if (grace) {
          // The score keeps one grace note per main note; on tab it stays on the main note's string.
          for (const note of grace.notes) {
            const pitch = note.realValueWithoutHarmonic;
            const string = tab ? tuning.length + 1 - note.string : undefined;
            const target = tab
              ? fresh.find((main) => main.string === string)
              : [...fresh].sort((left, right) => Math.abs(left.pitch - pitch) - Math.abs(right.pitch - pitch))[0];
            if (!target || target.marks || !midi(pitch) || Math.abs(pitch - target.pitch) > 24 ||
                (drums && !note.isPercussion) ||
                (string != null && (note.fret < 0 || note.fret > 24 || tuning[string - 1] + note.fret !== pitch))) {
              return graceError;
            }
            target.marks = { grace: { interval: pitch - target.pitch,
              ...(grace.graceType === onBeatGrace ? { on_beat: true as const } : {}) } };
          }
          grace = undefined;
        }
      }
      if (grace) return graceError;
    }
    for (const [cell, ticks] of beats) {
      if ([...ticks].every((tick) => tick % (quarter / 8) === 0)) continue;
      if ([...ticks].every((tick) => (tick * 6) % beatLength === 0)) {
        result.grid.push([index, cell, 6]);
        continue;
      }
      // Mixed straight and triplet values in one beat are written exactly instead of on a grid.
      if (![...ticks].every((tick) => tick % exactRhythmTicks === 0)) {
        return { name, reason: t('scoreio.reasonRhythm', { bar: index + 1 }) };
      }
    }
    barStart += barLength;
  }
  return result.notes.length ? { name, track: result, remappedBars } : { name, reason: t('scoreio.reasonNoNotes') };
}

export function prepareEditableScore(
  score: model.Score, title: string, clef: typeof model.Clef, { recover = false, splitVoices = false } = {},
) {
  if (score.masterBars.length > 2000) return { error: t('scoreio.errTooManyBars', { max: 2000 }) } as const;
  let startBeat = 0, startTime = 0, startTick = 0;
  let bpm = score.tempo > 0 && Number.isFinite(score.tempo) ? score.tempo : 120;
  let pickup = false;
  const staves = score.tracks.flatMap((track) => track.staves);
  const keyStaff = staves.find((staff) => !staff.isPercussion) ?? staves[0];
  let key: ImportKey | undefined;
  let lastKey: ImportKey | undefined;
  const bars: ImportBar[] = [];
  const meterChanges: MeterChange[] = [];
  for (const master of score.masterBars) {
    if (master.directions?.size) {
      return { error: t('scoreio.errJump', { bar: master.index + 1 }) } as const;
    }
    let denominator = master.timeSignatureDenominator;
    let length = master.calculateDuration();
    if (master.isAnacrusis) {
      pickup = true;
      denominator = meters.find((meter) => meter >= denominator && (length * meter) % (quarter * 4) === 0) ?? 0;
    }
    let numerator = length * denominator / (quarter * 4);
    if (!meters.includes(denominator) || !Number.isInteger(numerator) || numerator < 1 || numerator > 32) {
      return { error: t('scoreio.errMeter', { bar: master.index + 1 }) } as const;
    }
    if (recover && !master.isAnacrusis) {
      let requiredLength = length;
      for (const staff of staves) {
        for (const voice of staff.bars[master.index]?.voices ?? []) {
          for (const beat of voice.beats) {
            if (beat.notes.length && beat.graceType === 0) {
              requiredLength = Math.max(requiredLength, beat.displayStart + beat.displayDuration);
            }
          }
        }
      }
      if (requiredLength > length) {
        const original = `${numerator}/${denominator}`;
        const fittingDenominator = meters.find((meter) => {
          const beats = requiredLength * meter / (quarter * 4);
          return meter >= denominator && Number.isInteger(beats) && beats <= 32;
        });
        if (!fittingDenominator) {
          return { error: t('scoreio.errOverflow', { bar: master.index + 1 }) } as const;
        }
        length = requiredLength;
        denominator = fittingDenominator;
        numerator = length * denominator / (quarter * 4);
        meterChanges.push({ bar: master.index + 1, original, effective: `${numerator}/${denominator}` });
      }
    }
    for (const tempo of master.tempoAutomations) {
      if (tempo.ratioPosition === 0 && Number.isFinite(tempo.value) && tempo.value > 0) bpm = tempo.value;
    }
    const endTime = startTime + 60 * length / (bpm * quarter);
    const sourceBar = keyStaff?.bars[master.index];
    const barKey: ImportKey = sourceBar
      ? { fifths: sourceBar.keySignature, mode: sourceBar.keySignatureType === 1 ? 'minor' : 'major' }
      : lastKey ?? { fifths: 0, mode: 'major' };
    if (!Number.isInteger(barKey.fifths) || Math.abs(barKey.fifths) > 7) {
      return { error: t('scoreio.errKey', { bar: master.index + 1 }) } as const;
    }
    const { isRepeatStart, repeatCount, alternateEndings } = master;
    if (!Number.isSafeInteger(repeatCount) || repeatCount < 0 ||
        !Number.isInteger(alternateEndings) || alternateEndings < 0 || alternateEndings > 0xff) {
      return { error: t('scoreio.errRepeat', { bar: master.index + 1 }) } as const;
    }
    key ??= barKey;
    const keyChanged = lastKey && (lastKey.fifths !== barKey.fifths || lastKey.mode !== barKey.mode);
    lastKey = barKey;
    bars.push({
      index: master.index, numerator, denominator, start_q: quarterFraction(startTick), start_beat: startBeat,
      bpm, start_time: startTime, end_time: endTime, confident: true, section: master.section?.text || null,
      key: keyChanged ? barKey : undefined,
      repeat_start: isRepeatStart || undefined, repeat_count: repeatCount || undefined,
      alternate_endings: alternateEndings || undefined,
    });
    startBeat += numerator;
    startTick += length;
    startTime = endTime;
  }
  const names = new Set<string>();
  const uniqueName = (base: string) => {
    let name = base;
    for (let suffix = 2; names.has(name); suffix++) name = `${base} (${suffix})`;
    names.add(name);
    return name;
  };
  let splitStaves = false;
  const tracks = score.tracks.flatMap((track, index): Candidate[] => {
    const base = track.name.trim() || t('scoreio.defaultTrackName', { n: index + 1 });
    const id = `import-${track.index + 1}`;
    if (track.staves.length === 1) {
      return importStaff(track.staves[0], id, uniqueName(base), bars, clef, uniqueName, { recover, splitVoices });
    }
    if (track.staves.length === 2 && track.staves.every((staff) => !staff.isPercussion && staff.tuning.length === 0)) {
      splitStaves = true;
      return track.staves.flatMap((staff, staffIndex) => importStaff(
        staff, `${id}-staff-${staffIndex + 1}`, uniqueName(t(staffIndex === 0 ? 'scoreio.upperStaff' : 'scoreio.lowerStaff', { name: base })),
        bars, clef, uniqueName, { split: true, recover, splitVoices },
      ));
    }
    return [{ name: uniqueName(base), reason: t('scoreio.reasonMultiStaff') }];
  });
  return {
    tracks, bars, pickup, splitStaves, meterChanges,
    select: (indices: ReadonlySet<number>) => ({
      schema_version: 1, title, bars, key, meta: { artist: score.artist },
      tracks: tracks.flatMap((candidate, index) => indices.has(index) && 'track' in candidate ? [candidate.track] : []),
    }),
  };
}

export type EditableScore = ReturnType<NonNullable<ReturnType<typeof prepareEditableScore>['select']>>;
