package people_test

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/arthurforster/pulsarium/internal/config"
	"github.com/arthurforster/pulsarium/internal/localtime"
	"github.com/arthurforster/pulsarium/internal/people"
	"github.com/arthurforster/pulsarium/internal/query"
)

var token = strings.Repeat("x", config.MinTokenLength)

func open(t *testing.T, dir, token string) *people.Registry {
	t.Helper()
	schedule, err := localtime.ParseSchedule("07:30", time.UTC)
	if err != nil {
		t.Fatal(err)
	}
	reg, err := people.Open(t.Context(), config.Config{MCPToken: token, DataDir: dir, Region: "de", Location: time.UTC, Schedule: schedule})
	if err != nil {
		t.Fatal(err)
	}
	return reg
}

func add(t *testing.T, reg *people.Registry, name string) *people.Person {
	t.Helper()
	p, err := reg.Add(t.Context(), name)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func upload(t *testing.T, reg *people.Registry, key, body string) int {
	t.Helper()
	mux := http.NewServeMux()
	reg.Register(mux)
	r := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/upload", strings.NewReader(body))
	r.Header.Set("X-Api-Key", key)
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, r)
	return w.Code
}

func uploadKey(t *testing.T, p *people.Person) string {
	t.Helper()
	setup, err := p.Phone.Setup("", "")
	if err != nil {
		t.Fatal(err)
	}
	return setup.Key
}

func heartRates(t *testing.T, p *people.Person) int {
	t.Helper()
	out, err := p.Query.Timeseries(t.Context(), query.TimeseriesInput{Metric: "heart_rate", Resolution: "raw"})
	if err != nil {
		t.Fatal(err)
	}
	return len(out.Rows)
}

func TestDataStaysApart(t *testing.T) {
	dir := t.TempDir()
	reg := open(t, dir, token)
	anna, bert := add(t, reg, " Anna "), add(t, reg, "Bert")
	body := `{"heart_rate":[{"time":"` + time.Now().Add(-time.Minute).Format(time.RFC3339) + `","bpm":70}]}`
	if code := upload(t, reg, uploadKey(t, anna), body); code != http.StatusNoContent {
		t.Fatalf("upload: status %d", code)
	}
	for _, wrong := range []string{"", token, anna.Keys.Token()} {
		if code := upload(t, reg, wrong, body); code != http.StatusUnauthorized {
			t.Errorf("upload with a wrong key: status %d", code)
		}
	}
	if err := reg.Close(); err != nil {
		t.Fatal(err)
	}

	reg = open(t, dir, token)
	defer reg.Close()
	if a, b, o := heartRates(t, reg.ByID(anna.ID)), heartRates(t, reg.ByID(bert.ID)), heartRates(t, reg.Owner()); a != 1 || b != 0 || o != 0 {
		t.Errorf("values of Anna, Bert and the owner = %d, %d, %d, want 1, 0, 0", a, b, o)
	}
	if p := reg.ByToken(token); p == nil || !p.Owner() {
		t.Error("the configured token does not belong to the owner")
	}
	if p := reg.ByToken(anna.Keys.Token()); p == nil || p.Name != "Anna" {
		t.Errorf("person of Anna's token = %+v", p)
	}
	if ticket := anna.Keys.Ticket("session", time.Now().Add(time.Hour)); bert.Keys.ValidTicket(ticket, "session", time.Now()) {
		t.Error("a ticket of Anna is valid for Bert")
	}
}

func TestNewTokenInvalidatesAllKeys(t *testing.T) {
	dir := t.TempDir()
	reg := open(t, dir, token)
	old := add(t, reg, "Anna").Keys.Token()
	if err := reg.Close(); err != nil {
		t.Fatal(err)
	}
	reg = open(t, dir, strings.Repeat("y", config.MinTokenLength))
	defer reg.Close()
	if reg.ByToken(old) != nil || len(reg.All()) != 2 {
		t.Errorf("Anna's old token still works, or she is gone: %d people", len(reg.All()))
	}
}

func TestNames(t *testing.T) {
	reg := open(t, t.TempDir(), token)
	defer reg.Close()
	anna := add(t, reg, "Anna")
	for _, name := range []string{"", "  ", "anna", "a\nb", strings.Repeat("a", 41), "\xff"} {
		if _, err := reg.Add(t.Context(), name); !errors.Is(err, people.ErrName) {
			t.Errorf("Add(%q) = %v, want %v", name, err, people.ErrName)
		}
	}
	if err := errors.Join(reg.Rename(anna.ID, "ANNA"), reg.Rename(people.OwnerID, "Bert")); err != nil {
		t.Error(err)
	}
	if err := reg.Rename("unknown", "Carl"); !errors.Is(err, people.ErrUnknown) {
		t.Errorf("Rename() = %v, want %v", err, people.ErrUnknown)
	}
	if p, err := reg.ByName("anna"); err != nil || p.Name != "ANNA" {
		t.Errorf("ByName() = %+v, %v", p, err)
	}
	if _, err := reg.ByName(""); err == nil || !strings.Contains(err.Error(), "Bert, ANNA") {
		t.Errorf("ByName() = %v, want the known names", err)
	}
	for i := range 8 {
		add(t, reg, strings.Repeat("b", i+1))
	}
	if _, err := reg.Add(t.Context(), "last"); !errors.Is(err, people.ErrTooMany) {
		t.Errorf("Add() = %v, want %v", err, people.ErrTooMany)
	}
}

func TestRemove(t *testing.T) {
	dir := t.TempDir()
	reg := open(t, dir, token)
	defer reg.Close()
	reg.RunSchedules()
	anna := add(t, reg, "Anna")
	if err := reg.Remove(people.OwnerID); !errors.Is(err, people.ErrUnknown) {
		t.Errorf("Remove(owner) = %v, want %v", err, people.ErrUnknown)
	}
	if err := reg.Remove(anna.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "people", anna.ID)); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the data still exists: %v", err)
	}
	if code := upload(t, reg, uploadKey(t, anna), `{"test":true}`); code != http.StatusUnauthorized {
		t.Errorf("upload after the removal: status %d", code)
	}
	if anna.Lifetime.Err() == nil {
		t.Error("the lifetime goes on")
	}
}

func TestDamagedFile(t *testing.T) {
	for _, content := range []string{"", "[]", `[{"id":"x"}]`, `[{"id":"owner"},{"id":"../../etc","secret":"x"}]`,
		`[{"id":"owner"},{"id":"` + strings.Repeat("ab", 16) + `","name":"Anna"}]`} {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "people.json"), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := people.Open(t.Context(), config.Config{DataDir: dir, Location: time.UTC}); err == nil {
			t.Errorf("Open() with %q = nil, want an error", content)
		}
	}
}
