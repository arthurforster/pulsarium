package store

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

// App is an application that may read the data of the person.
type App struct {
	ID        string
	Name      string // host that the login returned to
	Connected int64  // Unix time
}

// ErrNoApp means that the access does not exist or has ended.
var ErrNoApp = errors.New("the app has no access")

const (
	appValidity  = 90 * 24 * time.Hour // without any use
	renewalRetry = time.Minute         // for an app that did not get the answer
)

// The table contains no secrets: the tokens are derived from ID and generation.
// Like the notes it came after version 1 of the schema.
const schemaApps = `
CREATE TABLE IF NOT EXISTS app(
  id TEXT PRIMARY KEY, client TEXT NOT NULL, name TEXT NOT NULL,
  connected INTEGER NOT NULL, renewed INTEGER NOT NULL, generation INTEGER NOT NULL) WITHOUT ROWID`

// AddApp gives access to an app and forgets those that were not used for long.
func (s *Store) AddApp(ctx context.Context, id, client, name string, now time.Time) error {
	return s.write(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, "DELETE FROM app WHERE renewed<?", now.Add(-appValidity).Unix()); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, "INSERT INTO app(id,client,name,connected,renewed,generation) VALUES(?,?,?,?,?,0)",
			id, client, name, now.Unix(), now.Unix())
		return err
	})
}

// RenewApp exchanges a generation for the next one. The previous generation still
// works for a moment and gives the same result, because the answer can get lost.
// An older one was copied or stolen, so it ends the access.
func (s *Store) RenewApp(ctx context.Context, id, client string, generation int64, now time.Time) (next int64, err error) {
	valid := false
	err = s.write(ctx, func(tx *sql.Tx) error {
		var current, renewed int64
		row := tx.QueryRowContext(ctx, "SELECT generation, renewed FROM app WHERE id=? AND client=? AND renewed>=?",
			id, client, now.Add(-appValidity).Unix())
		if err := row.Scan(&current, &renewed); errors.Is(err, sql.ErrNoRows) {
			return nil
		} else if err != nil {
			return err
		}
		next = generation + 1
		switch {
		case generation == current:
			valid = true
			_, err := tx.ExecContext(ctx, "UPDATE app SET generation=?, renewed=? WHERE id=?", next, now.Unix(), id)
			return err
		case next == current && now.Before(time.Unix(renewed, 0).Add(renewalRetry)):
			valid = true
			return nil
		}
		_, err := tx.ExecContext(ctx, "DELETE FROM app WHERE id=?", id)
		return err
	})
	if err == nil && !valid {
		err = ErrNoApp
	}
	return next, err
}

// HasApp reports whether the app still has access.
func (s *Store) HasApp(ctx context.Context, id string) (found bool, err error) {
	err = s.reader.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM app WHERE id=?)", id).Scan(&found)
	return found, err
}

// Apps returns all apps with access, the oldest first.
func (s *Store) Apps(ctx context.Context, now time.Time) (apps []App, err error) {
	rows, err := s.reader.QueryContext(ctx, "SELECT id, name, connected FROM app WHERE renewed>=? ORDER BY connected, id",
		now.Add(-appValidity).Unix())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var a App
		if err := rows.Scan(&a.ID, &a.Name, &a.Connected); err != nil {
			return nil, err
		}
		apps = append(apps, a)
	}
	return apps, rows.Err()
}

// RemoveApp ends the access of an app at once.
func (s *Store) RemoveApp(ctx context.Context, id string) error {
	_, err := s.writer.ExecContext(ctx, "DELETE FROM app WHERE id=?", id)
	return err
}
