package store_test

import (
	"errors"
	"testing"
	"time"

	"github.com/arthurforster/pulsarium/internal/store"
)

func TestNotes(t *testing.T) {
	s := open(t, t.TempDir())
	text := func() (text string) {
		t.Helper()
		if err := s.Reader().QueryRowContext(t.Context(), "SELECT coalesce(max(text),'') FROM note").Scan(&text); err != nil {
			t.Fatal(err)
		}
		return text
	}
	note := store.Note{Day: "2026-12-25", Until: "2026-12-25", Kind: store.NoteEvent, Text: "old"}
	id, err := s.SaveNote(t.Context(), note, time.Now())
	if err != nil || text() != "old" {
		t.Fatalf("SaveNote() = %d, %v", id, err)
	}
	s.CloseIdle() // Everything must work again with new connections.
	note.ID, note.Text = id, "new"
	if got, err := s.SaveNote(t.Context(), note, time.Now()); err != nil || got != id || text() != "new" {
		t.Errorf("SaveNote() = %d, %v, text %q", got, err, text())
	}
	if err := s.DeleteNote(t.Context(), id); err != nil || text() != "" {
		t.Errorf("DeleteNote() = %v, text %q", err, text())
	}
	_, err = s.SaveNote(t.Context(), note, time.Now())
	if err2 := s.DeleteNote(t.Context(), id); !errors.Is(err, store.ErrNoNote) || !errors.Is(err2, store.ErrNoNote) {
		t.Errorf("errors = %v, %v, want %v", err, err2, store.ErrNoNote)
	}
}
