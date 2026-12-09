// Receives BandScribe contributions into R2. The Worker never holds the
// private key: it checks the envelope header and stores the sealed bytes;
// Kidney decrypts them offline with `go run ./tools/contrib open-dir`.
//
// Object key: c/<owner>/<contribution_id>.bsc, owner = sha256(install secret).
// The same song from the same install overwrites its previous revision.
//
// /v1/shared/* (src/shared.ts) is the other path: plain-JSON shared
// corrections under s/ in the same bucket, indexed in D1.
import { Hono, type Context } from 'hono';
import { shared } from './shared';

type Env = {
  Bindings: {
    BUCKET: R2Bucket;
    DB: D1Database; // shared corrections index (migrations/)
    LIMITER: RateLimit;
    KEY_IDS: string; // comma-separated key ids this server accepts
  };
  Variables: { owner: string };
};

const MAX_BYTES = 256 * 1024; // contrib.MaxSealedBytes
const MAGIC = [0x42, 0x53, 0x43, 0x31]; // "BSC1"
const ID = /^[0-9a-f]{32}$/;

const app = new Hono<Env>();

app.use('/v1/*', async (c, next) => {
  const ip = c.req.header('CF-Connecting-IP') ?? 'unknown';
  if (!(await c.env.LIMITER.limit({ key: ip })).success) return c.json({ detail: 'rate limited' }, 429);
  const owner = await ownerOf(c.req.header('Authorization'));
  if (!owner) return c.json({ detail: 'missing or malformed bearer' }, 401);
  c.set('owner', owner);
  await next();
});

app.post('/v1/contributions', async (c) => {
  const id = c.req.header('X-Contribution-Id') ?? '';
  if (!ID.test(id)) return c.json({ detail: 'bad contribution id' }, 400);
  const declared = Number(c.req.header('Content-Length') ?? 0);
  if (declared > MAX_BYTES) return c.json({ detail: 'too large' }, 413);
  const body = new Uint8Array(await c.req.arrayBuffer());
  if (body.length > MAX_BYTES) return c.json({ detail: 'too large' }, 413);
  const problem = envelopeProblem(body, c.env.KEY_IDS.split(','));
  if (problem) return c.json({ detail: problem }, 400);
  await c.env.BUCKET.put(key(c, id), body, {
    httpMetadata: { contentType: 'application/octet-stream' },
    customMetadata: { received: new Date().toISOString().slice(0, 10) },
  });
  return c.json({ receipt: hex(await crypto.subtle.digest('SHA-256', body)) }, 201);
});

app.delete('/v1/contributions/:id', async (c) => {
  const id = c.req.param('id');
  if (!ID.test(id)) return c.json({ detail: 'bad contribution id' }, 400);
  await c.env.BUCKET.delete(key(c, id));
  return c.body(null, 204);
});

app.delete('/v1/contributions', async (c) => {
  const prefix = `c/${c.get('owner')}/`;
  let cursor: string | undefined;
  do {
    const page = await c.env.BUCKET.list({ prefix, cursor });
    if (page.objects.length) await c.env.BUCKET.delete(page.objects.map((object) => object.key));
    cursor = page.truncated ? page.cursor : undefined;
  } while (cursor);
  return c.body(null, 204);
});

app.route('/v1/shared', shared);

app.notFound((c) => c.json({ detail: 'not found' }, 404));

const key = (c: Context<Env>, id: string) => `c/${c.get('owner')}/${id}.bsc`;

async function ownerOf(header: string | undefined): Promise<string | null> {
  const token = header?.match(/^Bearer ([A-Za-z0-9_-]{43})$/)?.[1]; // 32 bytes, base64url without padding
  if (!token) return null;
  const raw = Uint8Array.from(atob(token.replace(/-/g, '+').replace(/_/g, '/') + '='), (ch) => ch.charCodeAt(0));
  return hex(await crypto.subtle.digest('SHA-256', raw));
}

// Mirrors internal/contrib/envelope.go: "BSC1" | u8 len | key id | enc(32) | ciphertext (≥ 16-byte tag).
function envelopeProblem(body: Uint8Array, keyIds: string[]): string | null {
  if (body.length < 5 || MAGIC.some((byte, index) => body[index] !== byte)) return 'not a contribution envelope';
  const length = body[4];
  if (body.length < 5 + length + 32 + 16) return 'truncated envelope';
  const keyId = new TextDecoder().decode(body.subarray(5, 5 + length));
  return keyIds.includes(keyId) ? null : `unknown key ${keyId}`;
}

function hex(buffer: ArrayBuffer): string {
  return [...new Uint8Array(buffer)].map((byte) => byte.toString(16).padStart(2, '0')).join('');
}

export default app;
