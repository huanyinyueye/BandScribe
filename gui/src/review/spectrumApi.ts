import { response } from '../shared/api';

/** A recording as levels on a third-of-a-semitone pitch axis (internal/spectrum), frame-major. */
export type Spectrum = { fps: number; rows: number; low: number; per: number; frames: number; data: Uint8Array };
export type SpectrumChannel = 'mix' | 'left' | 'right' | 'side';

export async function loadSpectrum(projectId: string, source: string, channel: SpectrumChannel, signal?: AbortSignal): Promise<Spectrum> {
  const query = new URLSearchParams({ source, channel });
  const res = await response(`/api/projects/${encodeURIComponent(projectId)}/spectrum?${query}`, { signal });
  const header = (name: string) => Number(res.headers.get(`X-Spectrum-${name}`));
  const data = new Uint8Array(await res.arrayBuffer());
  const rows = header('Rows');
  return { fps: header('Fps'), rows, low: header('Low'), per: header('Per-Semitone'), frames: rows ? Math.floor(data.length / rows) : 0, data };
}

/** How far a cell stands above its frame's mean over ±3 semitones (the ridge the roll draws). */
function ridge(s: Spectrum, f: number, r: number): number {
  const col = f * s.rows, a = Math.max(0, r - 9), b = Math.min(s.rows - 1, r + 9);
  let sum = 0;
  for (let k = a; k <= b; k++) sum += s.data[col + k];
  return s.data[col + r] - sum / (b - a + 1);
}

/**
 * Where to put a note drawn by clicking at (sec, pitch): the strongest ridge within a semitone of
 * the click, and how long it rings there — until it sinks back into its surroundings or a new
 * attack rises on it — capped at four seconds. Without a clear ridge the click's own pitch is kept.
 */
export function peakNote(s: Spectrum, sec: number, pitch: number): { pitch: number; end: number } {
  const f0 = Math.round(sec * s.fps);
  const rowOf = (p: number) => Math.round((p - s.low) * s.per);
  let best = -Infinity, bestRow = -1;
  for (let r = rowOf(pitch - 1); r <= rowOf(pitch + 1); r++) {
    if (r < 0 || r >= s.rows) continue;
    for (let f = Math.max(0, f0 - 1); f <= Math.min(s.frames - 1, f0 + 3); f++) {
      const v = ridge(s, f, r);
      if (v > best) { best = v; bestRow = r; }
    }
  }
  if (best < 8 || bestRow < 0) return { pitch, end: sec + 0.25 };
  const found = Math.round(s.low + bestRow / s.per), row = rowOf(found);
  const at = (f: number) => Math.max(...[row - 1, row, row + 1].filter((r) => r >= 0 && r < s.rows).map((r) => ridge(s, f, r)));
  const raw = (f: number) => s.data[f * s.rows + row];
  let f = Math.max(0, f0), quiet = 0, prev = raw(f);
  for (; f < Math.min(s.frames, f0 + 4 * s.fps); f++) {
    const v = raw(f);
    if (v > prev + 25 && f > f0 + 6) break;  // a new attack on the same pitch
    quiet = at(f) < 4 ? quiet + 1 : 0;
    if (quiet >= 3) { f -= 2; break; }
    prev = v;
  }
  return { pitch: found, end: Math.max(sec + 0.05, f / s.fps) };
}
