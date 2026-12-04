# Contribution of corrections — plan (L, security path)

Goal: users opt in to send their score corrections so the transcription models can be retrained. Off by default,
revocable, small, encrypted on the user's machine for a key only Kidney holds, no raw audio, no names or paths.

## What exists today

- `gui/src/export/ContributionExport.tsx` + `internal/gui/contribution_windows.go`: a manual ZIP with the **full
  original recording** and a corrected `.gp`, unencrypted, downloaded to disk. Replaced by this work.
- Corrections: `run/score.json` is the model's output (its sha256 is `base_score_sha256`); edits live in
  `corrections/<hash>/score.json` with a revision counter (`internal/scoreops`).
- Stems: `run/stems/<track id>.wav` (track id = stem name). Bars carry `start_time`/`end_time`.
- Settings: native shell `設定` page (`desktop/models_windows.go` `aboutView`); per-user files in
  `%APPDATA%\BandScribe\`.
- Go 1.27 has `crypto/hpke` (RFC 9180): no new dependency for the crypto.

## Design

### Bundle content (schema 1, JSON, gzip, then sealed)

Per song, only **bars whose notes the user changed** on any track:

```
{ schema: 1, contribution_id, created (day only, UTC), app_version, consent_version,
  models: { <id>: version string } (from run/manifest.json),
  song: { bars: N, bars_changed: M, tracks: [{id, family, kind, tuning[], capo}] },
  bars: [ { index, numerator, denominator, bpm, seconds, beat_times (relative),
            tracks: [ { id, model: [note...], corrected: [note...] } ],
            feature: { stem, fps: 20, bins: 85 (MIDI 24..108), db_floor: -80, data: base64 uint8 } } ] }
note = [pos_q, dur_q, pitch, string|null, fret|null, conf]   (pos/dur as "n/d" strings; conf model side only)
```

Never included: title, file names, paths, `meta`, lyrics, sources' raw notes, original audio, stems, user/machine
names. `contribution_id = HMAC-SHA256(install_secret, base_score_sha256)[:16]` (hex): stable for one song on one
install so the server keeps only the latest revision, not linkable across installs.

Feature: semitone log-magnitude spectrogram of the corrected track's stem over the bar (pure Go, 4096-pt FFT at
22.05 kHz mono, hop 50 ms, bins summed per semitone, dB clipped to [-80,0] and quantized to uint8). One CPU pass per
changed bar, no model. It carries pitch/onset evidence but no phase and 50 ms time resolution: it cannot be turned
back into the recording (a rough sine resynthesis would sound like a MIDI sketch — stated in the consent text).

### Size budget

Target ≤ 64 KB sealed per song; hard cap 256 KB. Bars are taken in score order up to 48 changed bars with features;
beyond that bars keep notes but no feature. Notes ~100 B/bar, feature ≈ 20 fps × 85 × bar seconds.

### Encryption and integrity

HPKE base mode, DHKEM(X25519, HKDF-SHA256), HKDF-SHA256, AES-256-GCM. `info = "bandscribe-contribution/1 " + key_id`.
Envelope: `"BSC1" | u8 len(key_id) | key_id | hpke enc(32) | ciphertext`. AEAD gives integrity; the server rejects
anything that fails to open. Public key embedded in the app (`internal/contrib/key.go`), key id = first 8 bytes of
sha256(public key) hex, so keys can rotate. Private key only on Kidney's server (generated with
`tools/contrib` keygen, never in the repo).

### Consent

States `unset | granted | declined` + `consent_version` in `%APPDATA%\BandScribe\contribution\consent.json`
(`BANDSCRIBE_CONTRIBUTION_DIR` overrides for tests). Asked once on first launch (native dialog; WebView dialog in the
browser shell) with 不同意 as default; changeable in 設定. A new consent text version asks again. Nothing is built or
sent unless `granted` and the current version.

### When and how it uploads

- A background worker (every 5 min, and on demand) looks for projects whose correction revision is newer than the last
  one contributed and that have not been edited for 10 min, builds a bundle, writes it to `contribution/queue/`.
- Sender POSTs queued envelopes to `UploadURL` (`application/octet-stream`, HTTPS only; `http://127.0.0.1` allowed only
  through the `BANDSCRIBE_CONTRIBUTION_URL` override for testing). Backoff 1 min → 6 h; offline keeps the queue.
- Per song "不分享這首" switch; 20 uploads/day cap on the client.
- `UploadURL` is empty until Kidney's server exists: bundles wait in the queue and "匯出加密包" writes them to a file.

### View and delete

Settings lists what was shared (song title locally only, date, size, bars, status). "刪除已分享資料" sends
`DELETE /v1/contributions/{id}` with `Authorization: Bearer <install_secret>` (the sealed bundle carries
`sha256(install_secret)` so the server can check ownership) and removes the local record; revoking consent clears the
queue and offers that delete.

### Minimal server API (not built)

- `POST /v1/contributions` body = envelope → open with private key, check schema/size, upsert by
  `(owner_hash, contribution_id)`, `201 {receipt}`. Rate limit by IP (e.g. 60/h).
- `DELETE /v1/contributions/{id}` and `DELETE /v1/contributions` (all) with bearer → delete rows whose owner_hash =
  sha256(bearer). `204`.

## Phases (each ends with a real run)

1. `internal/contrib`: envelope seal/open, keys, bundle builder (diff + features), consent and queue store. TDD on the
   envelope/key/parse seams. Run: build a bundle from a copied real project, print size, open it with a test key.
2. HTTP routes in `internal/gui` + sender + `tools/contrib` (keygen, open, stub server). Run: curl the routes against
   guidev + stub.
3. UI: WebView consent dialog + settings card + review panel card replacing ContributionExport; native `設定`
   disclosure + first-launch dialog. Run: browser E2E fresh profile → decline → accept → correct → bundle → decrypt →
   upload → revoke/delete, screenshots.
4. `/code-review` the diff, result.md.

## Grilling record (self-grilled; recommended answer taken each time)

Round 1
- Q1 Raw audio or derived features? → Derived only: semitone spectrogram of the corrected stem per changed bar. Raw
  audio fails "small" and is the most sensitive thing we could hold.
- Q2 Which bars? → Only changed bars (that is where the model was wrong); unchanged bars are not confirmed correct.
- Q3 Crypto primitive? → Standard HPKE from Go's stdlib (X25519/HKDF-SHA256/AES-256-GCM). No hand-rolled box, no
  dependency; any RFC 9180 library can decrypt on the server.
- Q4 Post-quantum hybrid (MLKEM768X25519)? → No for v1: server-library support is thinner; key id + envelope magic
  let v2 switch.
- Q5 Consent default and placement? → Off; first launch asks once with 不同意 focused; 設定 holds the switch.

Round 2 (after Q1–Q5)
- Q6 Automatic or per-song button? → Automatic after consent (idle 10 min), plus a per-song opt-out and a "立即送出".
  A button-only flow gets almost no data.
- Q7 Re-sends when the user keeps editing? → Same contribution_id per song, server keeps the latest; client sends
  again only when the revision grew.
- Q8 How to delete without accounts? → Random install secret; bundles carry its sha256; delete with the secret as
  bearer. No email, no account.
- Q9 Upload URL before a server exists? → Empty constant: queue + export only; nothing leaves the machine. Override by
  env for the stub.
- Q10 Production key? → Generate one keypair now with the dev tool; public key embedded, private key written outside
  the repo for Kidney to move to the server. Tests use their own throwaway keys.

Round 3
- Q11 Consent text versioning → `consent_version` integer; bump re-asks.
- Q12 Client rate limits → 20 uploads/day, 256 KB hard cap per bundle, backoff 1 min→6 h.
- Q13 What happens to the old ZIP export with full audio? → Removed (route and UI). It shipped raw audio unencrypted,
  which contradicts this design.
- Q14 Timestamps → day only (UTC) in the bundle, no time zone or clock fingerprint.

Frontier empty.
