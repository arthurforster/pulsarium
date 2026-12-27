package store_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/arthurforster/pulsarium/internal/health"
	"github.com/arthurforster/pulsarium/internal/store"
)

// former returns a directory as version 0.4.0 leaves it after a crash: the
// newest value is only in the write-ahead log.
func former(t *testing.T) string {
	t.Helper()
	dir, old := t.TempDir(), t.TempDir()
	s := open(t, dir)
	_, err := s.Backup(t.Context(), 1, now)
	must(t, err)
	must(t, s.Checkpoint(t.Context()))
	b := s.NewBatch("")
	must(t, b.PutSample(t.Context(), health.Sample{SourceID: "band", Metric: "m", Time: 1, Value: 1}))
	must(t, b.Commit())
	must(t, os.Mkdir(filepath.Join(old, "backup"), 0o700))
	for from, to := range map[string]string{
		"pulsarium.db":     "mi-fitness.db",
		"pulsarium.db-wal": "mi-fitness.db-wal",
		"pulsarium.db-shm": "mi-fitness.db-shm",
		"backup/pulsarium-" + now.Format("20060102-150405") + ".db": "backup/mi-fitness-" + now.Format("20060102-150405") + ".db",
	} {
		data, err := os.ReadFile(filepath.Join(dir, from))
		must(t, err)
		must(t, os.WriteFile(filepath.Join(old, to), data, 0o600))
	}
	return old
}

func TestFormerNames(t *testing.T) {
	dir := former(t)
	if !store.Exists(dir) {
		t.Error("Exists() = false for a database of an older version")
	}
	s := open(t, dir)
	if got := count(t, s, "SELECT count(*) FROM sample"); got != 1 {
		t.Errorf("samples = %d, want the one from the write-ahead log", got)
	}
	if last, err := s.LastBackup(now.Location()); err != nil || last.Unix() != now.Unix() {
		t.Errorf("LastBackup() = %v, %v, want %v", last, err, now)
	}
	for _, pattern := range []string{"mi-fitness*", "backup/mi-fitness*"} {
		if left, _ := filepath.Glob(filepath.Join(dir, pattern)); len(left) > 0 {
			t.Errorf("left = %v", left)
		}
	}
}

func TestFormerNamesAfterInterruption(t *testing.T) {
	dir := former(t)
	must(t, os.Rename(filepath.Join(dir, "mi-fitness.db-wal"), filepath.Join(dir, "pulsarium.db-wal")))
	if got := count(t, open(t, dir), "SELECT count(*) FROM sample"); got != 1 {
		t.Errorf("samples = %d, want 1", got)
	}
}

// Who went back to an older version for a while has both files.
func TestFormerNamesReplaceNothing(t *testing.T) {
	dir := former(t)
	must(t, os.WriteFile(filepath.Join(dir, "pulsarium.db"), nil, 0o600))
	if got := count(t, open(t, dir), "SELECT count(*) FROM sample"); got != 0 {
		t.Errorf("samples = %d, want 0", got)
	}
	if _, err := os.Stat(filepath.Join(dir, "mi-fitness.db")); err != nil {
		t.Error(err)
	}
}
