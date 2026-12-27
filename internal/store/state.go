package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// RunState is the outcome of a sync.
type RunState string

// States of a sync. Partial means that Xiaomi refused some of the data.
const (
	RunRunning     RunState = "running"
	RunOK          RunState = "ok"
	RunPartial     RunState = "partial"
	RunFailed      RunState = "failed"
	RunInterrupted RunState = "interrupted"
)

// Complete reports whether the sync went through all data.
func (s RunState) Complete() bool { return s == RunOK || s == RunPartial }

// AccountPrefix starts the names of all streams and sources of an additional
// Xiaomi account, so that they do not collide with those of another one.
func AccountPrefix(account string) string {
	if account == "" {
		return ""
	}
	return accountMark + account + ":"
}

// AccountOf returns the account of such a name, "" for the first one.
func AccountOf(name string) string {
	tail, ok := strings.CutPrefix(name, accountMark)
	if !ok {
		return ""
	}
	account, _, _ := strings.Cut(tail, ":")
	return account
}

// PhoneStream starts the names of the streams that a phone uploads.
const PhoneStream = "phone."

// PhoneSource starts the IDs of the sources behind a phone. Without anything
// after it, it stands for totals of all of them.
const PhoneSource = "phone:"

const (
	keptRuns    = 500
	accountMark = "account:"

	metaLastDeep     = "last_deep"
	metaRefusedLogin = "login_refused"
)

// TooSoonError means that the shortest time between two syncs is not over.
type TooSoonError struct{ Next time.Time }

func (e *TooSoonError) Error() string {
	return "too soon after the last sync, next one possible at " + e.Next.Format("15:04")
}

// BeginRun records the start of a sync and returns its ID. The caller must
// hold the sync lock: a run that still counts as running was cut off then.
func (s *Store) BeginRun(ctx context.Context, reason string, now time.Time, minInterval time.Duration) (id int64, err error) {
	err = s.write(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, "UPDATE sync_run SET state=?, error='service was stopped' WHERE state=?",
			RunInterrupted, RunRunning); err != nil {
			return err
		}
		var last int64
		if err := tx.QueryRowContext(ctx, "SELECT coalesce(max(started),0) FROM sync_run").Scan(&last); err != nil {
			return err
		}
		// A start in the future means that the clock was set back.
		next := time.Unix(last, 0).Add(minInterval)
		if last <= now.Unix() && now.Before(next) {
			return &TooSoonError{next.In(now.Location())}
		}
		return tx.QueryRowContext(ctx, "INSERT INTO sync_run(started,reason,state) VALUES(?,?,?) RETURNING id",
			now.Unix(), reason, RunRunning).Scan(&id)
	})
	return id, err
}

// Run is the result of a sync.
type Run struct {
	State    RunState `json:"state"`
	Requests int      `json:"requests"`
	Changed  int64    `json:"changed_rows"`
	Error    string   `json:"error,omitempty"`
}

// FinishRun records the result of a sync. deep marks a complete weekly sync.
func (s *Store) FinishRun(ctx context.Context, id int64, r Run, now time.Time, deep bool) error {
	return s.write(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, "UPDATE sync_run SET finished=?, state=?, requests=?, changed=?, error=nullif(?,'') WHERE id=?",
			now.Unix(), r.State, r.Requests, r.Changed, r.Error, id); err != nil {
			return err
		}
		if deep {
			if _, err := tx.ExecContext(ctx, upsertMeta, metaLastDeep, strconv.FormatInt(now.Unix(), 10)); err != nil {
				return err
			}
		}
		_, err := tx.ExecContext(ctx, "DELETE FROM sync_run WHERE id<=?", id-keptRuns)
		return err
	})
}

// LastCompleteStart returns the start of the last complete sync, or the zero
// time.
func (s *Store) LastCompleteStart(ctx context.Context) (time.Time, error) {
	var ts int64
	err := s.reader.QueryRowContext(ctx, "SELECT started FROM sync_run WHERE state IN(?,?) ORDER BY id DESC LIMIT 1",
		RunOK, RunPartial).Scan(&ts)
	if errors.Is(err, sql.ErrNoRows) {
		return time.Time{}, nil
	}
	return time.Unix(ts, 0), err
}

// LastDeep returns the time of the last weekly sync, or the zero time.
func (s *Store) LastDeep(ctx context.Context) (time.Time, error) {
	v, err := s.meta(ctx, metaLastDeep)
	if err != nil || v == "" {
		return time.Time{}, err
	}
	ts, err := strconv.ParseInt(v, 10, 64)
	if err != nil {
		return time.Time{}, fmt.Errorf("meta %s: %w", metaLastDeep, err)
	}
	return time.Unix(ts, 0), nil
}

// RefusedLogin returns the fingerprint of the credentials that Xiaomi refused.
func (s *Store) RefusedLogin(ctx context.Context, account string) (string, error) {
	return s.meta(ctx, AccountPrefix(account)+metaRefusedLogin)
}

// SetRefusedLogin stores that fingerprint. An empty one clears the refusal.
func (s *Store) SetRefusedLogin(ctx context.Context, account, fingerprint string) error {
	_, err := s.writer.ExecContext(ctx, upsertMeta, AccountPrefix(account)+metaRefusedLogin, fingerprint)
	return err
}

func (s *Store) meta(ctx context.Context, key string) (string, error) {
	var v string
	err := s.reader.QueryRowContext(ctx, "SELECT value FROM meta WHERE key=?", key).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return v, err
}

// StreamState says how far one kind of data is synced.
type StreamState struct {
	SyncedUntil time.Time // zero if never synced
	NeverWorked bool      // refused every time so far
}

// StreamStates returns the state of all streams by name.
func (s *Store) StreamStates(ctx context.Context) (map[string]StreamState, error) {
	rows, err := s.reader.QueryContext(ctx, "SELECT name, synced_until, error IS NOT NULL AND last_ok IS NULL FROM stream")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	states := map[string]StreamState{}
	for rows.Next() {
		var (
			name  string
			until int64
			state StreamState
		)
		if err := rows.Scan(&name, &until, &state.NeverWorked); err != nil {
			return nil, err
		}
		if until != 0 {
			state.SyncedUntil = time.Unix(until, 0)
		}
		states[name] = state
	}
	return states, rows.Err()
}
