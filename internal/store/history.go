package store

import (
	"context"
	"strings"
	"time"
)

// schemaHistory was added later, so it is created if it is absent.
const schemaHistory = `
CREATE TABLE IF NOT EXISTS history(
  stream TEXT PRIMARY KEY, since INTEGER NOT NULL, first INTEGER NOT NULL, done INTEGER NOT NULL) WITHOUT ROWID`

const upsertHistory = `
INSERT INTO history(stream, since, first, done) VALUES(?,?,?,?)
ON CONFLICT DO UPDATE SET since=excluded.since, first=excluded.first, done=excluded.done`

// History says how far back one kind of data was fetched.
type History struct {
	Since time.Time // start of the fetched timespan
	First time.Time // start of the oldest part of it that had data
	Done  bool      // nothing older exists
}

// Histories returns the state of all streams of an account by name.
func (s *Store) Histories(ctx context.Context, account string) (map[string]History, error) {
	rows, err := s.reader.QueryContext(ctx, "SELECT stream, since, first, done FROM history")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]History{}
	for rows.Next() {
		var (
			name         string
			since, first int64
			h            History
		)
		if err := rows.Scan(&name, &since, &first, &h.Done); err != nil {
			return nil, err
		}
		if AccountOf(name) == account {
			h.Since, h.First = time.Unix(since, 0), time.Unix(first, 0)
			out[strings.TrimPrefix(name, AccountPrefix(account))] = h
		}
	}
	return out, rows.Err()
}

// PutHistory records how far back a stream was fetched. A large or old batch is
// committed.
func (b *Batch) PutHistory(ctx context.Context, stream string, h History) error {
	if _, err := b.exec(ctx, upsertHistory, b.prefix+stream, h.Since.Unix(), h.First.Unix(), h.Done); err != nil {
		return err
	}
	return b.commitIfDue()
}
