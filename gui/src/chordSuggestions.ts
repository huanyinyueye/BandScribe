export type ChordNote = {
  key: string;
  string: number;
  fret: number;
  pos: number;
  dur: number;
  pitch: number | null;
  untouched: boolean;
};

export type ChordSuggestion = {
  key: string;
  pos: number;
  fromPitch: number;
  toPitch: number;
  tab?: { string: number; fromFret: number; toFret: number };
};

type VoicedNote = ChordNote & { pitch: number };
type Voicing = { notes: VoicedNote[]; shape: string; bass: number };

export function supportsChordReview(track?: { kind: string; family: string }): boolean {
  return track?.kind === 'staff' || (track?.kind === 'tab' && track.family === 'guitar');
}

const TRIADS = new Set(['0,3,7', '0,4,7']);
const OTHER_CHORDS = new Set([
  '0,3,6', '0,4,8', '0,2,7', '0,5,7',
  '0,3,9', '0,4,9', '0,3,10', '0,4,10', '0,3,11', '0,4,11',
]);

function intervals(notes: VoicedNote[], root: number): Set<number> {
  return new Set(notes.map(({ pitch }) => ((pitch - root) % 12 + 12) % 12));
}

function intervalKey(pitches: Set<number>): string {
  return [...pitches].sort((a, b) => a - b).join(',');
}

function isRecognizableChord(voicing: Voicing): boolean {
  return voicing.notes.some(({ pitch }) => {
    const pattern = intervalKey(intervals(voicing.notes, pitch));
    return TRIADS.has(pattern) || OTHER_CHORDS.has(pattern);
  });
}

function collectVoicings(notes: readonly ChordNote[], tab: boolean): (Voicing | null)[] {
  const byOnset = new Map<number, ChordNote[]>();
  for (const note of notes) {
    const group = byOnset.get(note.pos);
    if (group) group.push(note);
    else byOnset.set(note.pos, [note]);
  }

  const slot = (note: VoicedNote) => tab ? note.string : note.pitch;
  let soundingUntil = -Infinity;
  return [...byOnset.entries()].sort(([left], [right]) => left - right).map(([pos, group]) => {
    const overlaps = pos < soundingUntil;
    soundingUntil = Math.max(soundingUntil, ...group.map((note) => note.pos + note.dur));
    const voiced = group.filter((note): note is VoicedNote => note.pitch !== null);
    if (overlaps || voiced.length < 3 || voiced.length !== group.length ||
      new Set(voiced.map(slot)).size !== voiced.length) return null;
    voiced.sort((left, right) => slot(left) - slot(right));
    return {
      notes: voiced,
      shape: voiced.map((note) => tab ? `${note.string}/${note.fret}` : note.pitch).join(','),
      bass: Math.min(...voiced.map((note) => note.pitch)),
    };
  });
}

export function findChordSuggestions(notes: readonly ChordNote[], maxGap: number, tab: boolean): ChordSuggestion[] {
  const voicings = collectVoicings(notes, tab);
  const value = (note: VoicedNote) => tab ? note.fret : note.pitch;
  const counts = new Map<string, number>();
  for (const voicing of voicings) {
    if (voicing) counts.set(voicing.shape, (counts.get(voicing.shape) ?? 0) + 1);
  }

  const suggestions: ChordSuggestion[] = [];
  for (let index = 1; index < voicings.length - 1; index++) {
    const before = voicings[index - 1], current = voicings[index], after = voicings[index + 1];
    if (!before || !current || !after || before.shape !== after.shape ||
      before.notes.length !== current.notes.length || before.bass !== current.bass ||
      counts.get(current.shape) !== 1 || current.notes.some((note) => !note.untouched)) continue;

    const pos = current.notes[0].pos;
    if (pos - before.notes[0].pos > maxGap || after.notes[0].pos - pos > maxGap ||
      (tab && current.notes.some((note, slot) => note.string !== before.notes[slot].string))) continue;

    const changes = current.notes.flatMap((from, slot) => {
      const to = before.notes[slot];
      return value(from) === value(to) ? [] : [{ from, to }];
    });
    if (changes.length !== 1) continue;
    const [{ from, to }] = changes;
    if (Math.abs(value(from) - value(to)) !== 1 || Math.min(from.pitch, to.pitch) <= current.bass ||
      !TRIADS.has(intervalKey(intervals(before.notes, before.bass))) ||
      intervals(current.notes, current.bass).size !== 3 || isRecognizableChord(current)) continue;

    suggestions.push({
      key: from.key, pos, fromPitch: from.pitch, toPitch: to.pitch,
      tab: tab ? { string: from.string, fromFret: from.fret, toFret: to.fret } : undefined,
    });
  }
  return suggestions;
}
