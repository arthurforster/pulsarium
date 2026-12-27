package query

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/arthurforster/pulsarium/internal/store"
)

const (
	maxNoteLength = 2000 // characters
	shortNotes    = 20   // notes that other answers include
	shortNote     = 300  // characters of each of them
)

// NoteInput describes a note to save.
type NoteInput struct {
	ID    int64  `json:"id,omitempty" jsonschema:"replaces this note; default: a new one"`
	Day   string `json:"day" jsonschema:"the day, or the first day of a period, 2026-01-31"`
	Until string `json:"until,omitempty" jsonschema:"last day of a period; default: only day"`
	Time  string `json:"time,omitempty" jsonschema:"local time of an event, 14:30"`
	Kind  string `json:"kind" jsonschema:"event: something the user told, like illness, travel or alcohol. analysis: your finding about this period"`
	Text  string `json:"text" jsonschema:"short and complete, with the main numbers of an analysis; at most 2000 characters"`
}

// Note checks the input.
func (in NoteInput) Note() (store.Note, error) {
	n := store.Note{ID: in.ID, Day: in.Day, Until: in.Until, Time: in.Time, Kind: in.Kind, Text: strings.TrimSpace(in.Text)}
	if n.Until == "" {
		n.Until = n.Day
	}
	for _, day := range []string{n.Day, n.Until} {
		if _, err := time.Parse(time.DateOnly, day); err != nil {
			return n, fmt.Errorf("%q is not a day like 2026-01-31", day)
		}
	}
	if n.Until < n.Day {
		return n, errors.New("until is before day")
	}
	if _, err := time.Parse("15:04", n.Time); n.Time != "" && err != nil {
		return n, fmt.Errorf("%q is not a time like 14:30", n.Time)
	}
	if n.Kind != store.NoteEvent && n.Kind != store.NoteAnalysis {
		return n, fmt.Errorf("kind must be %s or %s", store.NoteEvent, store.NoteAnalysis)
	}
	if length := utf8.RuneCountInString(n.Text); length == 0 || length > maxNoteLength {
		return n, fmt.Errorf("text needs 1 to %d characters", maxNoteLength)
	}
	return n, nil
}

// NotesInput selects notes.
type NotesInput struct {
	From   string `json:"from,omitempty" jsonschema:"first day; default: all"`
	To     string `json:"to,omitempty" jsonschema:"last day, included; default: all"`
	Search string `json:"search,omitempty" jsonschema:"text that the note contains"`
	Limit  int    `json:"limit,omitempty" jsonschema:"most notes to return, newest first; default: 31"`
}

// NoteList holds notes, newest first.
type NoteList struct {
	Items     []Object `json:"items"`
	Truncated bool     `json:"truncated,omitempty"`
}

// Notes returns the notes about any day of the timespan.
func (q *Querier) Notes(ctx context.Context, in NotesInput) (*NoteList, error) {
	from, to := "0", "9"
	for _, day := range []struct {
		in  string
		out *string
	}{{in.From, &from}, {in.To, &to}} {
		if day.in == "" {
			continue
		}
		if _, err := time.Parse(time.DateOnly, day.in); err != nil {
			return nil, fmt.Errorf("%q is not a day like 2026-01-31", day.in)
		}
		*day.out = day.in
	}
	limit := limitRows(in.Limit, defaultEntries, maxEntries)
	list := &NoteList{Items: []Object{}}
	err := q.each(ctx, `SELECT id, day, until, time, kind, text, saved FROM note
		WHERE day<=? AND until>=? AND instr(lower(text), lower(?)) ORDER BY day DESC, id DESC LIMIT ?`,
		[]any{to, from, in.Search, limit + 1}, func(rows *sql.Rows) error {
			var n store.Note
			var saved int64
			if err := rows.Scan(&n.ID, &n.Day, &n.Until, &n.Time, &n.Kind, &n.Text, &saved); err != nil {
				return err
			}
			o := Object{"id": n.ID, "day": n.Day, "kind": n.Kind, "text": n.Text}
			if n.Until != n.Day {
				o["until"] = n.Until
			}
			if n.Time != "" {
				o["time"] = n.Time
			}
			if n.Kind == store.NoteAnalysis && q.formatDay(time.Unix(saved, 0)) <= n.Until {
				o["incomplete"] = true // The period was not over yet.
			}
			list.Items = append(list.Items, o)
			return nil
		})
	if len(list.Items) > limit {
		list.Items, list.Truncated = list.Items[:limit], true
	}
	return list, err
}

// notesFor returns shortened notes for other answers.
func (q *Querier) notesFor(ctx context.Context, from, to string) ([]Object, error) {
	list, err := q.Notes(ctx, NotesInput{From: from, To: to, Limit: shortNotes})
	if err != nil {
		return nil, err
	}
	for _, n := range list.Items {
		if text := []rune(n["text"].(string)); len(text) > shortNote {
			n["text"], n["shortened"] = string(text[:shortNote])+"…", true
		}
	}
	return list.Items, nil
}
