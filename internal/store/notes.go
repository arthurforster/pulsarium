package store

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

// Kinds of notes.
const (
	NoteEvent    = "event"    // something that happened, told by the user
	NoteAnalysis = "analysis" // a result that need not be worked out again
)

// Note is a remark about a day or a period.
type Note struct {
	ID    int64
	Day   string // first day
	Until string // last day
	Time  string // local time of an event like 14:30, or ""
	Kind  string
	Text  string
}

// ErrNoNote means that there is no note with this ID.
var ErrNoNote = errors.New("there is no note with this id")

// The table came later than version 1 of the schema. Older versions of the
// service ignore it, so it needs no new version.
const schemaNotes = `
CREATE TABLE IF NOT EXISTS note(
  id INTEGER PRIMARY KEY AUTOINCREMENT, day TEXT NOT NULL, until TEXT NOT NULL, time TEXT NOT NULL,
  kind TEXT NOT NULL, text TEXT NOT NULL, saved INTEGER NOT NULL)`

// SaveNote stores a note. One with an ID replaces the old one.
func (s *Store) SaveNote(ctx context.Context, n Note, now time.Time) (id int64, err error) {
	if n.ID == 0 {
		err = s.writer.QueryRowContext(ctx, "INSERT INTO note(day,until,time,kind,text,saved) VALUES(?,?,?,?,?,?) RETURNING id",
			n.Day, n.Until, n.Time, n.Kind, n.Text, now.Unix()).Scan(&id)
		return id, err
	}
	err = s.writer.QueryRowContext(ctx, "UPDATE note SET day=?, until=?, time=?, kind=?, text=?, saved=? WHERE id=? RETURNING id",
		n.Day, n.Until, n.Time, n.Kind, n.Text, now.Unix(), n.ID).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, ErrNoNote
	}
	return id, err
}

// DeleteNote removes a note.
func (s *Store) DeleteNote(ctx context.Context, id int64) error {
	res, err := s.writer.ExecContext(ctx, "DELETE FROM note WHERE id=?", id)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		return errors.Join(err, ErrNoNote)
	}
	return nil
}
