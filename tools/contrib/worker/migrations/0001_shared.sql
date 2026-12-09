-- Shared corrections index (tools/contrib/worker/src/shared.ts). Segments
-- themselves are R2 objects s/<song>/<owner>.json; the reference fingerprint
-- of each song is s/<song>/fingerprint.
CREATE TABLE songs (
  id TEXT PRIMARY KEY,
  created TEXT NOT NULL,
  unaligned INTEGER NOT NULL DEFAULT 0 -- segments clients could not place on their bars
);

-- Chromaprint min-hash keys -> songs; uploads add the keys of their own recording.
CREATE TABLE song_keys (
  key TEXT NOT NULL,
  song_id TEXT NOT NULL REFERENCES songs (id),
  PRIMARY KEY (key, song_id)
);

CREATE TABLE uploads (
  song_id TEXT NOT NULL REFERENCES songs (id),
  owner TEXT NOT NULL, -- sha256(install secret)
  segments INTEGER NOT NULL,
  updated TEXT NOT NULL,
  PRIMARY KEY (song_id, owner)
);
CREATE INDEX uploads_owner ON uploads (owner);

-- Three different reporters hide a segment.
CREATE TABLE reports (
  segment_id TEXT NOT NULL,
  song_id TEXT NOT NULL,
  owner TEXT NOT NULL, -- whose segment, for blocking
  reporter TEXT NOT NULL,
  created TEXT NOT NULL,
  PRIMARY KEY (segment_id, reporter)
);

-- Owners Kidney blocked by hand: INSERT INTO blocked (owner, reason, created) VALUES (...).
CREATE TABLE blocked (
  owner TEXT PRIMARY KEY,
  reason TEXT,
  created TEXT NOT NULL
);
