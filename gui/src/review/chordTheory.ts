// Chord names as players read them: transpose, simplify, capo, and playable fretboard shapes.
// The qualities mirror score.ChordQualities in internal/score/song_annotations.go.

const QUALITIES: Record<string, number[]> = {
  '': [0, 4, 7], m: [0, 3, 7], dim: [0, 3, 6], aug: [0, 4, 8], sus2: [0, 2, 7], sus4: [0, 5, 7], 5: [0, 7],
  6: [0, 4, 7, 9], m6: [0, 3, 7, 9], 7: [0, 4, 7, 10], maj7: [0, 4, 7, 11], m7: [0, 3, 7, 10],
  'm(maj7)': [0, 3, 7, 11], m7b5: [0, 3, 6, 10], dim7: [0, 3, 6, 9], 9: [0, 2, 4, 7, 10],
  maj9: [0, 2, 4, 7, 11], m9: [0, 2, 3, 7, 10], '7sus4': [0, 5, 7, 10], add9: [0, 2, 4, 7],
  madd9: [0, 2, 3, 7], 11: [0, 2, 4, 5, 7, 10], m11: [0, 2, 3, 5, 7, 10], 13: [0, 2, 4, 7, 9, 10],
  maj13: [0, 2, 4, 7, 9, 11],
};

// The triad (or seventh) a beginner plays instead.
const SIMPLER: Record<string, string> = {
  6: '', maj7: '', add9: '', maj9: '', maj13: '', m6: 'm', m7: 'm', m9: 'm', m11: 'm', madd9: 'm',
  'm(maj7)': 'm', 9: '7', 11: '7', 13: '7', '7sus4': 'sus4', m7b5: 'dim', dim7: 'dim',
};

const SHARPS = ['C', 'C#', 'D', 'D#', 'E', 'F', 'F#', 'G', 'G#', 'A', 'A#', 'B'];
const FLATS = ['C', 'Db', 'D', 'Eb', 'E', 'F', 'Gb', 'G', 'Ab', 'A', 'Bb', 'B'];
const STEPS: Record<string, number> = { C: 0, D: 2, E: 4, F: 5, G: 7, A: 9, B: 11 };

export type ParsedChord = { root: number; suffix: string; bass: number | null; tones: number[] };
export type SongKey = { tonic: number; mode: 'major' | 'minor'; name: string };

const pc = (value: number) => ((value % 12) + 12) % 12;

function pitchClass(text: string): number | null {
  const match = /^([A-G])([#b]?)$/.exec(text);
  if (!match) return null;
  return pc(STEPS[match[1]] + (match[2] === '#' ? 1 : match[2] === 'b' ? -1 : 0));
}

export function parseChord(name: string): ParsedChord | null {
  const text = name.trim().replace(/♭/g, 'b').replace(/♯/g, '#');
  const match = /^([A-G][#b]?)(.*?)(?:\/([A-G][#b]?))?$/.exec(text);
  if (!match) return null;
  const root = pitchClass(match[1]);
  const intervals = QUALITIES[match[2]];
  if (root === null || !intervals) return null;
  return { root, suffix: match[2], bass: match[3] ? pitchClass(match[3]) : null, tones: intervals.map((step) => pc(root + step)) };
}

// Keys written with flats (F, Bb, ... and their relative minors) spell chords with flats.
export function prefersFlats(key?: SongKey): boolean {
  if (!key) return false;
  const major = key.mode === 'minor' ? pc(key.tonic + 3) : key.tonic;
  return [5, 10, 3, 8, 1, 6].includes(major);
}

export function chordName(root: number, suffix: string, bass: number | null, flats: boolean): string {
  const names = flats ? FLATS : SHARPS;
  return names[pc(root)] + suffix + (bass !== null && pc(bass) !== pc(root) ? `/${names[pc(bass)]}` : '');
}

export function transposeChord(name: string, semitones: number, flats: boolean, simplify = false): string {
  const chord = parseChord(name);
  if (!chord) return name;
  const suffix = simplify ? SIMPLER[chord.suffix] ?? chord.suffix : chord.suffix;
  const bass = simplify || chord.bass === null ? null : chord.bass + semitones;
  return chordName(chord.root + semitones, suffix, bass, flats);
}

const OPEN_MAJOR = [0, 7, 2, 9, 4]; // C G D A E
const OPEN_MINOR = [9, 4, 2]; // Am Em Dm

// The lowest capo that puts the song in a key with open-position chords (0 when it already is).
export function capoFor(key: SongKey): { capo: number; shapeKey: string } {
  const friendly = key.mode === 'minor' ? OPEN_MINOR : OPEN_MAJOR;
  for (let capo = 0; capo <= 7; capo++) {
    const tonic = pc(key.tonic - capo);
    if (friendly.includes(tonic)) return { capo, shapeKey: SHARPS[tonic] + (key.mode === 'minor' ? 'm' : '') };
  }
  return { capo: 0, shapeKey: '' };
}

export type Shape = { frets: number[]; base: number };

/** Playable shapes for a chord, best first. strings: open pitches from string 1 (highest) down. */
export function chordShapes(name: string, strings: readonly number[], capo = 0, limit = 3): Shape[] {
  const chord = parseChord(name);
  if (!chord || strings.length < 4) return [];
  const tuning = strings.map((pitch) => pitch + capo);
  const bass = chord.bass ?? chord.root;
  // Four-note and bigger chords may drop the fifth, as guitarists do.
  const steps = QUALITIES[chord.suffix];
  const required = new Set(chord.tones.filter((_, index) => steps.length < 4 || steps[index] !== 7));
  const allowed = new Set([...chord.tones, bass]);
  const minSounding = Math.min(strings.length, Math.max(3, Math.min(chord.tones.length + 1, strings.length - 2)));
  const found = new Map<string, { frets: number[]; cost: number }>();
  const top = Math.min(12, 24 - capo - 3);

  for (let base = 1; base <= top; base++) {
    // Per string: mute, open, or a fret in base..base+3 that plays a chord tone.
    const options = tuning.map((open) => {
      const list: number[] = [-1];
      if (allowed.has(pc(open))) list.push(0);
      for (let fret = base; fret <= base + 3; fret++) if (allowed.has(pc(open + fret))) list.push(fret);
      return list;
    });
    const frets = new Array<number>(tuning.length).fill(-1);
    const visit = (index: number) => {
      if (index === tuning.length) {
        consider(frets.slice());
        return;
      }
      for (const fret of options[index]) {
        frets[index] = fret;
        visit(index + 1);
      }
    };
    const consider = (shape: number[]) => {
      const sounding = shape.map((fret, index) => (fret < 0 ? null : tuning[index] + fret));
      const played = sounding.filter((pitch): pitch is number => pitch !== null);
      if (played.length < minSounding) return;
      // Strings are listed high to low: the lowest sounding string carries the bass.
      const lowestIndex = sounding.length - 1 - [...sounding].reverse().findIndex((pitch) => pitch !== null);
      if (pc(sounding[lowestIndex]!) !== bass) return;
      if (![...required].every((tone) => played.some((pitch) => pc(pitch) === tone))) return;
      // Mutes only below the bass, plus at most one inside the shape.
      const inner = shape.slice(0, lowestIndex).filter((fret) => fret < 0).length;
      if (inner > 1) return;
      const fretted = shape.filter((fret) => fret > 0);
      if (!fretted.length && base > 1) return;
      const low = fretted.length ? Math.min(...fretted) : 0;
      const high = fretted.length ? Math.max(...fretted) : 0;
      if (high - low > 3) return;
      // A barre holds the lowest fret across strings, so no open string may sit inside it; the
      // other fretted notes need one finger each.
      const barred = shape.flatMap((fret, index) => (fret === low && low > 0 ? [index] : []));
      const barre = barred.length > 1 && !shape.slice(barred[0], barred[barred.length - 1]).includes(0);
      const fingers = fretted.length - (barre ? barred.length - 1 : 0);
      if (fingers > 4) return;
      // Open strings help in open position and get in the way higher up the neck.
      const open = shape.filter((fret) => fret === 0).length;
      const cost = low * 1.2 + (high - low) * 0.8 + fingers * 0.5 + inner * 1.5 +
        (tuning.length - played.length) * 0.6 + open * (high <= 4 ? -0.4 : 0.6);
      const key = shape.join(' ');
      if (!found.has(key) || found.get(key)!.cost > cost) found.set(key, { frets: shape, cost });
    };
    visit(0);
  }
  const ranked = [...found.values()].sort((left, right) => left.cost - right.cost);
  const picked: Shape[] = [];
  for (const { frets } of ranked) {
    const fretted = frets.filter((fret) => fret > 0);
    const low = fretted.length ? Math.min(...fretted) : 0;
    // One shape per position on the neck.
    if (picked.some((shape) => Math.abs(shape.base - low) < 2)) continue;
    picked.push({ frets, base: low });
    if (picked.length === limit) break;
  }
  return picked;
}

export const STANDARD_GUITAR = [64, 59, 55, 50, 45, 40];
