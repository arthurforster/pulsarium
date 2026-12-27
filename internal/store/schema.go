package store

// schemaVersion is stored in PRAGMA user_version.
const schemaVersion = 1

// All instants are Unix seconds. Days are local dates like 2026-01-31.
const schema = `
CREATE TABLE source(id INTEGER PRIMARY KEY, sid TEXT NOT NULL UNIQUE, name TEXT, model TEXT);
CREATE TABLE metric(id INTEGER PRIMARY KEY, name TEXT NOT NULL UNIQUE);
CREATE TABLE sample(
  metric INTEGER NOT NULL, ts INTEGER NOT NULL, src INTEGER NOT NULL, value REAL NOT NULL,
  PRIMARY KEY(metric, ts, src)) WITHOUT ROWID;
CREATE TABLE sleep(
  start INTEGER NOT NULL, src INTEGER NOT NULL, end INTEGER NOT NULL, day TEXT NOT NULL, nap INTEGER,
  asleep_min REAL, deep_min REAL, light_min REAL, rem_min REAL, awake_min REAL,
  score REAL, efficiency REAL, hr_avg REAL, hr_min REAL, hr_max REAL, spo2_avg REAL, spo2_min REAL,
  breath_avg REAL, hrv_avg REAL, hrv_min REAL, hrv_max REAL, raw TEXT NOT NULL,
  PRIMARY KEY(start, src));
CREATE INDEX sleep_day ON sleep(day);
CREATE TABLE workout(
  start INTEGER NOT NULL, src INTEGER NOT NULL, type TEXT NOT NULL, end INTEGER, day TEXT NOT NULL, raw TEXT NOT NULL,
  PRIMARY KEY(start, src, type));
CREATE TABLE daily(
  key TEXT NOT NULL, day TEXT NOT NULL, src INTEGER NOT NULL, raw TEXT NOT NULL,
  PRIMARY KEY(key, day, src));
CREATE TABLE unmapped(key TEXT NOT NULL, field TEXT NOT NULL, PRIMARY KEY(key, field)) WITHOUT ROWID;
CREATE TABLE stream(
  name TEXT PRIMARY KEY, synced_until INTEGER NOT NULL DEFAULT 0, last_ok INTEGER, error TEXT,
  unreadable INTEGER NOT NULL DEFAULT 0) WITHOUT ROWID;
CREATE TABLE sync_run(
  id INTEGER PRIMARY KEY, started INTEGER NOT NULL, finished INTEGER, reason TEXT NOT NULL,
  state TEXT NOT NULL, requests INTEGER, changed INTEGER, error TEXT);
CREATE TABLE meta(key TEXT PRIMARY KEY, value TEXT NOT NULL) WITHOUT ROWID;
PRAGMA user_version = 1;
`

const upsertSample = `
INSERT INTO sample(metric, ts, src, value) VALUES(?,?,?,?)
ON CONFLICT DO UPDATE SET value=excluded.value WHERE value<>excluded.value`

const upsertSleep = `
INSERT INTO sleep(start, src, end, day, nap, asleep_min, deep_min, light_min, rem_min, awake_min, score, efficiency,
  hr_avg, hr_min, hr_max, spo2_avg, spo2_min, breath_avg, hrv_avg, hrv_min, hrv_max, raw)
VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)
ON CONFLICT DO UPDATE SET end=excluded.end, day=excluded.day, nap=excluded.nap,
  asleep_min=excluded.asleep_min, deep_min=excluded.deep_min, light_min=excluded.light_min,
  rem_min=excluded.rem_min, awake_min=excluded.awake_min, score=excluded.score, efficiency=excluded.efficiency,
  hr_avg=excluded.hr_avg, hr_min=excluded.hr_min, hr_max=excluded.hr_max,
  spo2_avg=excluded.spo2_avg, spo2_min=excluded.spo2_min, breath_avg=excluded.breath_avg,
  hrv_avg=excluded.hrv_avg, hrv_min=excluded.hrv_min, hrv_max=excluded.hrv_max, raw=excluded.raw
WHERE raw<>excluded.raw OR day<>excluded.day`

// The lower bound of start lets the primary key narrow the search. No stored
// session is longer than two days.
const (
	deleteOverlappingSleep = `
DELETE FROM sleep WHERE start>? AND start<? AND end>? AND src=? AND start<>?`

	selectLaterSleep = `
SELECT EXISTS(SELECT 1 FROM sleep WHERE start>? AND start<? AND end>? AND src=?)`

	deleteOverlappingWorkouts = `
DELETE FROM workout WHERE start>? AND start<? AND end>? AND src=? AND start<>? AND type=?`
)

const upsertWorkout = `
INSERT INTO workout(start, src, type, end, day, raw) VALUES(?,?,?,nullif(?,0),?,?)
ON CONFLICT DO UPDATE SET end=excluded.end, day=excluded.day, raw=excluded.raw
WHERE raw<>excluded.raw OR day<>excluded.day`

const upsertReport = `
INSERT INTO daily(key, day, src, raw) VALUES(?,?,?,?)
ON CONFLICT DO UPDATE SET raw=excluded.raw WHERE raw<>excluded.raw`

const upsertSource = `
INSERT INTO source(sid, name, model) VALUES(?,?,?)
ON CONFLICT(sid) DO UPDATE SET name=excluded.name, model=excluded.model
WHERE name IS NOT excluded.name OR model IS NOT excluded.model`

const upsertStreamDone = `
INSERT INTO stream(name, synced_until, last_ok, unreadable) VALUES(?,?,?,?)
ON CONFLICT DO UPDATE SET synced_until=max(synced_until, excluded.synced_until),
  last_ok=excluded.last_ok, error=NULL, unreadable=excluded.unreadable`

const upsertStreamError = `
INSERT INTO stream(name, error) VALUES(?,?) ON CONFLICT DO UPDATE SET error=excluded.error`

const upsertMeta = `
INSERT INTO meta(key, value) VALUES(?,?) ON CONFLICT DO UPDATE SET value=excluded.value`
