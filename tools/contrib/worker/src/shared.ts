// Shared corrections: plain-JSON corrected bars that users who transcribed
// the same recording can see and apply. Songs are found by Chromaprint
// min-hash keys (D1), each song keeps the first uploader's fingerprint as its
// reference timeline (R2), and each owner's segments for a song are one R2
// object: s/<song>/<owner>.json. Mirrors internal/shared and the local stand-in
// in tools/contrib (serve).
import { Hono } from 'hono';

export type SharedEnv = {
  Bindings: { BUCKET: R2Bucket; DB: D1Database };
  Variables: { owner: string };
};

const MAX_UPLOAD = 512 * 1024; // shared.MaxUploadBytes
const MAX_FINGERPRINT = 96 * 1024; // base64 of gzip'd raw values
const MAX_SEGMENTS = 2000;
const HIDE_AFTER_REPORTS = 3;
const SONG = /^[0-9a-f]{32}$/;
const KEY = /^[0-9]{1,2}-[0-9a-f]{12}$/;
const VARIANT = /^[0-9a-f]{16}$/;

type Segment = {
  schema: number; id?: string; owner_hash?: string; song_id: string; variant: string;
  offset_ref: [number, number]; track: { family: string; kind: string };
  [field: string]: unknown;
};

export const shared = new Hono<SharedEnv>();

// Candidate songs sharing at least one key, most shared first; the client
// compares fingerprints and decides.
shared.post('/lookup', async (c) => {
  const body = await c.req.json<{ keys?: unknown }>().catch(() => ({ keys: undefined }));
  const keys = validKeys(body.keys);
  if (!keys) return c.json({ detail: 'bad keys' }, 400);
  const rows = await c.env.DB.prepare(
    `SELECT song_id, COUNT(*) AS shared FROM song_keys WHERE key IN (${keys.map(() => '?').join(',')})
     GROUP BY song_id ORDER BY shared DESC LIMIT 5`).bind(...keys).all<{ song_id: string; shared: number }>();
  const candidates = [];
  for (const row of rows.results) {
    const fingerprint = await c.env.BUCKET.get(`s/${row.song_id}/fingerprint`);
    if (fingerprint) candidates.push({ song_id: row.song_id, shared: row.shared, fingerprint: await fingerprint.text() });
  }
  return c.json({ candidates });
});

// A new song, its fingerprint the reference timeline for everyone's segments.
shared.post('/songs', async (c) => {
  const body = await c.req.json<{ keys?: unknown; fingerprint?: unknown }>().catch(() => ({ keys: undefined, fingerprint: undefined }));
  const keys = validKeys(body.keys);
  const fingerprint = body.fingerprint;
  if (!keys || typeof fingerprint !== 'string' || !fingerprint.length || fingerprint.length > MAX_FINGERPRINT ||
    !/^[A-Za-z0-9+/=]+$/.test(fingerprint)) return c.json({ detail: 'bad keys or fingerprint' }, 400);
  const id = hex(crypto.getRandomValues(new Uint8Array(16)).buffer);
  await c.env.BUCKET.put(`s/${id}/fingerprint`, fingerprint);
  await c.env.DB.batch([
    c.env.DB.prepare('INSERT INTO songs (id, created) VALUES (?, ?)').bind(id, today()),
    ...keys.map((key) => c.env.DB.prepare('INSERT OR IGNORE INTO song_keys (key, song_id) VALUES (?, ?)').bind(key, id)),
  ]);
  return c.json({ song_id: id }, 201);
});

// This owner's segments for a song, replacing what they shared before.
shared.put('/songs/:song/segments', async (c) => {
  const song = c.req.param('song');
  if (!SONG.test(song)) return c.json({ detail: 'bad song id' }, 400);
  if (Number(c.req.header('Content-Length') ?? 0) > MAX_UPLOAD) return c.json({ detail: 'too large' }, 413);
  const text = await c.req.text();
  if (text.length > MAX_UPLOAD) return c.json({ detail: 'too large' }, 413);
  let body: { keys?: unknown; segments?: unknown };
  try { body = JSON.parse(text); } catch { return c.json({ detail: 'not JSON' }, 400); }
  if (!(await c.env.DB.prepare('SELECT 1 FROM songs WHERE id = ?').bind(song).first())) return c.json({ detail: 'unknown song' }, 404);
  const owner = c.get('owner');
  const segments = body.segments;
  if (!Array.isArray(segments) || segments.length > MAX_SEGMENTS || !segments.every(validSegment)) {
    return c.json({ detail: 'bad segments' }, 400);
  }
  if (!segments.length) {
    await removeUpload(c.env, song, owner);
    return c.body(null, 204);
  }
  for (const segment of segments as Segment[]) {
    segment.owner_hash = owner;
    segment.song_id = song;
    delete segment.id;
  }
  await c.env.BUCKET.put(`s/${song}/${owner}.json`, JSON.stringify({ segments }), {
    httpMetadata: { contentType: 'application/json' },
  });
  const keys = validKeys(body.keys) ?? [];
  await c.env.DB.batch([
    c.env.DB.prepare(`INSERT INTO uploads (song_id, owner, segments, updated) VALUES (?, ?, ?, ?)
      ON CONFLICT (song_id, owner) DO UPDATE SET segments = excluded.segments, updated = excluded.updated`)
      .bind(song, owner, segments.length, today()),
    ...keys.map((key) => c.env.DB.prepare('INSERT OR IGNORE INTO song_keys (key, song_id) VALUES (?, ?)').bind(key, song)),
  ]);
  return c.json({ stored: segments.length });
});

// Everyone else's segments for a song, the same correction counted once per person.
shared.get('/songs/:song/segments', async (c) => {
  const song = c.req.param('song');
  if (!SONG.test(song)) return c.json({ detail: 'bad song id' }, 400);
  const owner = c.get('owner');
  const uploads = await c.env.DB.prepare(
    `SELECT owner FROM uploads WHERE song_id = ? AND owner != ? AND owner NOT IN (SELECT owner FROM blocked)`)
    .bind(song, owner).all<{ owner: string }>();
  const hidden = new Set((await c.env.DB.prepare(
    `SELECT segment_id FROM reports WHERE song_id = ? GROUP BY segment_id HAVING COUNT(*) >= ?`)
    .bind(song, HIDE_AFTER_REPORTS).all<{ segment_id: string }>()).results.map((row) => row.segment_id));
  const groups = new Map<string, { ids: string[]; count: number; segment: Segment }>();
  for (const { segment, id } of await segmentsOf(c.env, song, uploads.results.map((row) => row.owner))) {
    if (hidden.has(id)) continue;
    const key = `${segment.track.family}/${segment.track.kind}|${segment.variant}|${Math.floor(segment.offset_ref[0] * 4 + 0.5)}`;
    const group = groups.get(key);
    if (group) {
      group.ids.push(id);
      group.count++;
      continue;
    }
    const { owner_hash: _, ...plain } = segment;
    groups.set(key, { ids: [id], count: 1, segment: plain as Segment });
  }
  return c.json({ song_id: song, groups: [...groups.values()] });
});

shared.delete('/songs/:song/segments', async (c) => {
  const song = c.req.param('song');
  if (!SONG.test(song)) return c.json({ detail: 'bad song id' }, 400);
  await removeUpload(c.env, song, c.get('owner'));
  return c.body(null, 204);
});

shared.delete('/', async (c) => {
  const owner = c.get('owner');
  const rows = await c.env.DB.prepare('SELECT song_id FROM uploads WHERE owner = ?').bind(owner).all<{ song_id: string }>();
  for (const row of rows.results) await removeUpload(c.env, row.song_id, owner);
  return c.body(null, 204);
});

// Three different people reporting a segment hide it; reports keep the
// segment's owner so Kidney can block them (INSERT INTO blocked).
shared.post('/report', async (c) => {
  const body = await c.req.json<{ song_id?: unknown; ids?: unknown }>().catch(() => ({ song_id: undefined, ids: undefined }));
  const song = body.song_id, ids = body.ids;
  if (typeof song !== 'string' || !SONG.test(song) || !Array.isArray(ids) || !ids.length || ids.length > 50 ||
    !ids.every((id) => typeof id === 'string' && /^[0-9a-f]{16}$/.test(id))) return c.json({ detail: 'bad report' }, 400);
  const uploads = await c.env.DB.prepare('SELECT owner FROM uploads WHERE song_id = ?').bind(song).all<{ owner: string }>();
  const owners = new Map((await segmentsOf(c.env, song, uploads.results.map((row) => row.owner)))
    .map(({ segment, id }) => [id, segment.owner_hash ?? '']));
  const known = (ids as string[]).filter((id) => owners.has(id));
  if (known.length) {
    await c.env.DB.batch(known.map((id) => c.env.DB.prepare(
      'INSERT OR IGNORE INTO reports (segment_id, song_id, owner, reporter, created) VALUES (?, ?, ?, ?, ?)')
      .bind(id, song, owners.get(id), c.get('owner'), today())));
  }
  return c.json({ reported: known.length });
});

// Segments a client could not place on its own bars (Q13): counted per song.
shared.post('/songs/:song/unaligned', async (c) => {
  const song = c.req.param('song');
  const body = await c.req.json<{ count?: unknown }>().catch(() => ({ count: undefined }));
  const count = Number(body.count);
  if (!SONG.test(song) || !Number.isInteger(count) || count < 1) return c.json({ detail: 'bad count' }, 400);
  await c.env.DB.prepare('UPDATE songs SET unaligned = unaligned + ? WHERE id = ?').bind(Math.min(count, 1000), song).run();
  return c.body(null, 204);
});

async function removeUpload(env: SharedEnv['Bindings'], song: string, owner: string) {
  await env.BUCKET.delete(`s/${song}/${owner}.json`);
  await env.DB.prepare('DELETE FROM uploads WHERE song_id = ? AND owner = ?').bind(song, owner).run();
}

async function segmentsOf(env: SharedEnv['Bindings'], song: string, owners: string[]) {
  const out: { segment: Segment; id: string }[] = [];
  for (const owner of owners) {
    const object = await env.BUCKET.get(`s/${song}/${owner}.json`);
    if (!object) continue;
    const { segments } = await object.json<{ segments: Segment[] }>();
    for (const segment of segments) {
      segment.owner_hash = owner;
      const id = await segmentId(owner, segment);
      segment.id = id;
      out.push({ segment, id });
    }
  }
  return out;
}

// sha256(owner|variant|start ms)[:16], as segmentID in tools/contrib.
async function segmentId(owner: string, segment: Segment): Promise<string> {
  const text = `${owner}|${segment.variant}|${Math.floor(segment.offset_ref[0] * 1000 + 0.5)}`;
  return hex(await crypto.subtle.digest('SHA-256', new TextEncoder().encode(text))).slice(0, 16);
}

function validKeys(keys: unknown): string[] | null {
  return Array.isArray(keys) && keys.length > 0 && keys.length <= 16 && keys.every((key) => typeof key === 'string' && KEY.test(key))
    ? keys as string[] : null;
}

// Only the shape the server relies on; the app checks the notes themselves.
function validSegment(value: unknown): boolean {
  const segment = value as Segment;
  return typeof segment === 'object' && segment !== null && segment.schema === 1 &&
    typeof segment.variant === 'string' && VARIANT.test(segment.variant) &&
    Array.isArray(segment.offset_ref) && segment.offset_ref.length === 2 && segment.offset_ref.every(Number.isFinite) &&
    typeof segment.track === 'object' && segment.track !== null &&
    typeof segment.track.family === 'string' && segment.track.family.length <= 32 &&
    typeof segment.track.kind === 'string' && ['tab', 'staff', 'drums'].includes(segment.track.kind);
}

const today = () => new Date().toISOString().slice(0, 10);

function hex(buffer: ArrayBuffer): string {
  return [...new Uint8Array(buffer)].map((byte) => byte.toString(16).padStart(2, '0')).join('');
}
