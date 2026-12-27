package store_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/arthurforster/pulsarium/internal/health"
	"github.com/arthurforster/pulsarium/internal/store"
)

var now = time.Unix(1766660400, 0)

func open(t *testing.T, dir string) *store.Store {
	t.Helper()
	s, err := store.Open(t.Context(), dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := s.Close(); err != nil {
			t.Errorf("Close() = %v", err)
		}
	})
	return s
}

func count(t *testing.T, s *store.Store, query string) (n int) {
	t.Helper()
	if err := s.Reader().QueryRowContext(t.Context(), query).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func TestBatchWritesOnlyChanges(t *testing.T) {
	s := open(t, t.TempDir())
	for _, tt := range []struct {
		name  string
		value float64
		want  int64
	}{{"new", 70, 1}, {"same", 70, 0}, {"corrected", 75, 1}} {
		b := s.NewBatch("")
		must(t, b.PutSample(t.Context(), health.Sample{SourceID: "band", Metric: "m", Time: 1, Value: tt.value}))
		must(t, b.Commit())
		if b.Changed() != tt.want {
			t.Errorf("%s value: Changed() = %d, want %d", tt.name, b.Changed(), tt.want)
		}
	}
	if got := count(t, s, "SELECT count(*) FROM sample WHERE value=75"); got != 1 {
		t.Errorf("corrected samples = %d, want 1", got)
	}
}

func TestOverlappingSessionsAreReplaced(t *testing.T) {
	s := open(t, t.TempDir())
	b := s.NewBatch("")
	day := now.Unix()
	for _, n := range []health.Sleep{
		{SourceID: "band", Start: day, End: day + 1000, Day: "a", Raw: "{}"},
		{SourceID: "phone", Start: day, End: day + 1000, Day: "a", Raw: "{}"},
		{SourceID: "band", Start: day + 1000, End: day + 2000, Day: "a", Raw: "{}"}, // touches, does not overlap
		{SourceID: "band", Start: day - 500, End: day + 900, Day: "a", Raw: "{}"},   // correction of the first
	} {
		must(t, b.PutSleep(t.Context(), n))
	}
	for _, w := range []health.Workout{
		{SourceID: "band", Type: "run", Start: day, End: day + 1000, Day: "a", Raw: "{}"},
		{SourceID: "band", Type: "walk", Start: day + 10, End: day + 1000, Day: "a", Raw: "{}"},
		{SourceID: "band", Type: "run", Start: day + 5, End: day + 1000, Day: "a", Raw: "{}"},
	} {
		must(t, b.PutWorkout(t.Context(), w))
	}
	must(t, b.Commit())
	if got := count(t, s, "SELECT count(*) FROM sleep"); got != 3 {
		t.Errorf("nights = %d, want 3", got)
	}
	if got := count(t, s, "SELECT count(*) FROM workout"); got != 2 {
		t.Errorf("workouts = %d, want 2", got)
	}
}

func TestRollbackForgetsNewNames(t *testing.T) {
	s := open(t, t.TempDir())
	b := s.NewBatch("")
	sample := health.Sample{SourceID: "band", Metric: "m", Time: 1, Value: 1}
	must(t, b.PutSample(t.Context(), sample))
	must(t, b.Rollback())
	must(t, b.PutSample(t.Context(), sample))
	must(t, b.Commit())
	if got := count(t, s, "SELECT count(*) FROM sample JOIN metric ON metric.id=metric JOIN source ON source.id=src"); got != 1 {
		t.Errorf("samples with metric and source = %d, want 1", got)
	}
}

func TestStreamMarkNeverMovesBack(t *testing.T) {
	s := open(t, t.TempDir())
	b := s.NewBatch("")
	must(t, b.StreamFailed(t.Context(), "broken", "refused"))
	must(t, b.StreamDone(t.Context(), "good", now, now, 0))
	must(t, b.StreamDone(t.Context(), "good", now.Add(-time.Hour), now, 0))
	must(t, b.StreamFailed(t.Context(), "good", "refused"))
	must(t, b.Commit())
	states, err := s.StreamStates(t.Context())
	must(t, err)
	if got := states["good"]; !got.SyncedUntil.Equal(now) || got.NeverWorked {
		t.Errorf("good = %+v, want %v", got, now)
	}
	if got := states["broken"]; !got.SyncedUntil.IsZero() || !got.NeverWorked {
		t.Errorf("broken = %+v, want never worked", got)
	}
}

func TestRuns(t *testing.T) {
	s := open(t, t.TempDir())
	ctx := t.Context()
	if last, err := s.LastCompleteStart(ctx); err != nil || !last.IsZero() {
		t.Errorf("LastCompleteStart() = %v, %v, want the zero time", last, err)
	}
	id, err := s.BeginRun(ctx, "test", now, time.Hour)
	must(t, err)
	must(t, s.FinishRun(ctx, id, store.Run{State: store.RunPartial}, now, true))

	_, err = s.BeginRun(ctx, "test", now.Add(time.Minute), time.Hour)
	var soon *store.TooSoonError
	if !errors.As(err, &soon) || !soon.Next.Equal(now.Add(time.Hour)) {
		t.Errorf("BeginRun() = %v, want a TooSoonError for %v", err, now.Add(time.Hour))
	}
	if _, err = s.BeginRun(ctx, "clock set back", now.Add(-24*time.Hour), time.Hour); err != nil {
		t.Errorf("BeginRun() = %v after the clock was set back, want nil", err)
	}
	if last, err := s.LastCompleteStart(ctx); err != nil || !last.Equal(now) {
		t.Errorf("LastCompleteStart() = %v, %v, want %v", last, err, now)
	}
	if deep, err := s.LastDeep(ctx); err != nil || !deep.Equal(now) {
		t.Errorf("LastDeep() = %v, %v, want %v", deep, err, now)
	}
}

func TestBackupAndRestore(t *testing.T) {
	dir := t.TempDir()
	s := open(t, dir)
	b := s.NewBatch("")
	must(t, b.PutSample(t.Context(), health.Sample{SourceID: "band", Metric: "m", Time: 1, Value: 1}))
	must(t, b.Commit())
	var path string
	for i := range 4 {
		var err error
		path, err = s.Backup(t.Context(), 2, now.Add(time.Duration(i)*time.Minute))
		must(t, err)
	}
	files, err := filepath.Glob(filepath.Join(dir, "backup", "*"))
	must(t, err)
	if len(files) != 2 || files[1] != path {
		t.Errorf("backups = %v, want the 2 newest", files)
	}
	if info, err := os.Stat(path); err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("Stat() = %v, %v, want mode 0600", info, err)
	}

	data, err := os.ReadFile(path)
	must(t, err)
	restored := t.TempDir()
	must(t, os.WriteFile(filepath.Join(restored, "pulsarium.db"), data, 0o600))
	if got := count(t, open(t, restored), "SELECT count(*) FROM sample"); got != 1 {
		t.Errorf("restored samples = %d, want 1", got)
	}

	damaged := filepath.Join(t.TempDir(), "damaged.db")
	must(t, os.WriteFile(damaged, data[:len(data)/2], 0o600))
	empty := filepath.Join(t.TempDir(), "empty.db")
	must(t, os.WriteFile(empty, nil, 0o600))
	for _, bad := range []string{damaged, empty, filepath.Join(dir, "missing.db")} {
		if store.Verify(t.Context(), bad) == nil {
			t.Errorf("Verify(%s) = nil, want an error", filepath.Base(bad))
		}
	}
}

func TestOpenRefusesOtherVersion(t *testing.T) {
	dir := t.TempDir()
	s := open(t, dir)
	must(t, s.Exec(t.Context(), "PRAGMA user_version=99"))
	if _, err := store.Open(t.Context(), dir); err == nil {
		t.Error("Open() = nil, want an error for an unknown version")
	}
}

func TestReaderCannotWrite(t *testing.T) {
	if _, err := open(t, t.TempDir()).Reader().ExecContext(context.Background(), "DELETE FROM sample"); err == nil {
		t.Error("the read-only pool could write")
	}
}

func TestQueryPlans(t *testing.T) {
	s := open(t, t.TempDir())
	for _, tt := range []struct{ query, want string }{
		{"SELECT ts FROM sample WHERE metric=1 AND ts>=1 AND ts<2 ORDER BY ts", "SEARCH sample USING PRIMARY KEY (metric=? AND ts>? AND ts<?)"},
		{"SELECT max(ts) FROM sample WHERE metric=1", "SEARCH sample USING PRIMARY KEY (metric=?)"},
		{"SELECT * FROM sleep WHERE day>='a' AND day<='b' ORDER BY day DESC", "SEARCH sleep USING INDEX sleep_day (day>? AND day<?)"},
		{"SELECT * FROM workout WHERE start>=1 AND start<2 ORDER BY start DESC", "SEARCH workout USING INDEX sqlite_autoindex_workout_1 (start>? AND start<?)"},
		{"DELETE FROM sleep WHERE start>1 AND start<9 AND end>3 AND src=1 AND start<>4", "SEARCH sleep USING INDEX sqlite_autoindex_sleep_1 (start>? AND start<?)"},
		{"SELECT raw FROM daily WHERE key='sleep' AND day='a' AND src=1", "SEARCH daily USING INDEX sqlite_autoindex_daily_1 (key=? AND day=? AND src=?)"},
	} {
		var id, parent, unused int
		var got string
		must(t, s.Reader().QueryRowContext(t.Context(), "EXPLAIN QUERY PLAN "+tt.query).Scan(&id, &parent, &unused, &got))
		if got != tt.want {
			t.Errorf("plan of %s\n got %s\nwant %s", tt.query, got, tt.want)
		}
	}
}
