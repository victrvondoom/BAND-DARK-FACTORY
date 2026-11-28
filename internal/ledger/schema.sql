-- BAND ledger, schema version 1. Every decision is derived from these tables;
-- every change is appended to `events`, which is hash-chained and append-only.
CREATE TABLE IF NOT EXISTS meta (
  key   TEXT PRIMARY KEY,
  value TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS zones (
  id          TEXT PRIMARY KEY,
  name        TEXT NOT NULL,
  description TEXT NOT NULL DEFAULT '',
  paths       TEXT NOT NULL DEFAULT '[]',
  ceiling     INTEGER NOT NULL CHECK (ceiling BETWEEN 0 AND 4),
  risk        INTEGER NOT NULL DEFAULT 0 CHECK (risk BETWEEN 0 AND 4)
);

CREATE TABLE IF NOT EXISTS agents (
  id             TEXT PRIMARY KEY,
  name           TEXT NOT NULL,
  vendor         TEXT NOT NULL,
  model          TEXT NOT NULL DEFAULT '',
  roles          TEXT NOT NULL DEFAULT '[]',
  wip_limit      INTEGER NOT NULL DEFAULT 1 CHECK (wip_limit >= 1),
  benched_until  TEXT NOT NULL DEFAULT '',
  benched_reason TEXT NOT NULL DEFAULT '',
  last_seen_at   TEXT NOT NULL DEFAULT ''
);

CREATE TABLE IF NOT EXISTS trust (
  agent       TEXT NOT NULL,
  zone        TEXT NOT NULL,
  level       INTEGER NOT NULL DEFAULT 0 CHECK (level BETWEEN 0 AND 4),
  streak      INTEGER NOT NULL DEFAULT 0,
  deliveries  INTEGER NOT NULL DEFAULT 0,
  clean       INTEGER NOT NULL DEFAULT 0,
  regressions INTEGER NOT NULL DEFAULT 0,
  PRIMARY KEY (agent, zone)
);

CREATE TABLE IF NOT EXISTS orders (
  id               INTEGER PRIMARY KEY,
  title            TEXT NOT NULL,
  spec             TEXT NOT NULL DEFAULT '',
  kind             TEXT NOT NULL,
  priority         INTEGER NOT NULL DEFAULT 2 CHECK (priority BETWEEN 0 AND 3),
  source           TEXT NOT NULL DEFAULT '',
  source_url       TEXT NOT NULL DEFAULT '',
  state            TEXT NOT NULL,
  halted_from      TEXT NOT NULL DEFAULT '',
  zones            TEXT NOT NULL DEFAULT '[]',
  paths            TEXT NOT NULL DEFAULT '[]',
  est_hours        REAL NOT NULL DEFAULT 0,
  due_at           TEXT NOT NULL DEFAULT '',
  planner          TEXT NOT NULL DEFAULT '',
  builder          TEXT NOT NULL DEFAULT '',
  inspector        TEXT NOT NULL DEFAULT '',
  past_builders    TEXT NOT NULL DEFAULT '[]',
  lease_id         TEXT NOT NULL DEFAULT '',
  lease_holder     TEXT NOT NULL DEFAULT '',
  lease_expires_at TEXT NOT NULL DEFAULT '',
  started_at       TEXT NOT NULL DEFAULT '',
  submissions      INTEGER NOT NULL DEFAULT 0,
  rework           INTEGER NOT NULL DEFAULT 0,
  handoffs         INTEGER NOT NULL DEFAULT 0,
  human_changes    INTEGER NOT NULL DEFAULT 0,
  darkness         INTEGER NOT NULL DEFAULT -1,
  audit            INTEGER NOT NULL DEFAULT 0,
  escalated        INTEGER NOT NULL DEFAULT 0,
  cleared_by       TEXT NOT NULL DEFAULT '',
  andon_reason     TEXT NOT NULL DEFAULT '',
  dispatch         TEXT NOT NULL DEFAULT '',
  inspector_dispatch TEXT NOT NULL DEFAULT '',
  gates            TEXT NOT NULL DEFAULT '[]',
  submission       TEXT NOT NULL DEFAULT '',
  inspection       TEXT NOT NULL DEFAULT '',
  oversight        TEXT NOT NULL DEFAULT '',
  attestation      TEXT NOT NULL DEFAULT '',
  created_at       TEXT NOT NULL,
  updated_at       TEXT NOT NULL,
  entered_state_at TEXT NOT NULL,
  shipped_at       TEXT NOT NULL DEFAULT '',
  sample           INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS orders_state ON orders(state);
CREATE INDEX IF NOT EXISTS orders_updated ON orders(updated_at);

CREATE TABLE IF NOT EXISTS outcomes (
  id    INTEGER PRIMARY KEY AUTOINCREMENT,
  agent TEXT NOT NULL,
  at    TEXT NOT NULL,
  wo    INTEGER NOT NULL,
  kind  TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS outcomes_agent ON outcomes(agent, id);

CREATE TABLE IF NOT EXISTS zone_light (
  id    INTEGER PRIMARY KEY AUTOINCREMENT,
  zone  TEXT NOT NULL,
  at    TEXT NOT NULL,
  level INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS zone_light_zone ON zone_light(zone, id);

CREATE TABLE IF NOT EXISTS events (
  id        INTEGER PRIMARY KEY AUTOINCREMENT,
  at        TEXT NOT NULL,
  wo        INTEGER NOT NULL DEFAULT 0,
  actor     TEXT NOT NULL,
  kind      TEXT NOT NULL,
  summary   TEXT NOT NULL DEFAULT '',
  data      TEXT NOT NULL DEFAULT '{}',
  prev_hash TEXT NOT NULL,
  hash      TEXT NOT NULL UNIQUE
);
CREATE INDEX IF NOT EXISTS events_wo ON events(wo, id);
CREATE INDEX IF NOT EXISTS events_kind ON events(kind, id);

-- The black box is append-only. The database itself refuses edits, so the
-- invariant does not depend on every caller remembering it.
CREATE TRIGGER IF NOT EXISTS events_no_update BEFORE UPDATE ON events
BEGIN SELECT RAISE(ABORT, 'events are append-only'); END;
CREATE TRIGGER IF NOT EXISTS events_no_delete BEFORE DELETE ON events
BEGIN SELECT RAISE(ABORT, 'events are append-only'); END;
