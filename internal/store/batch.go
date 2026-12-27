package store

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/arthurforster/pulsarium/internal/health"
)

const (
	// flushRows limits the size of a transaction and thus of the write-ahead log.
	flushRows = 20000
	// flushAge limits how long notes and uploads wait for a sync, which writes
	// between requests to a slow cloud.
	flushAge   = 2 * time.Second
	maxSession = 2 * 24 * 60 * 60 // seconds, see deleteOverlappingSleep
)

// Batch collects the writes of one sync in few transactions. Rows that did not
// change are not written again. It must not be used by several goroutines.
type Batch struct {
	// Older means that the data gets older with each write, see PutSleep.
	Older bool

	db      *sql.DB
	prefix  string  // of the names of streams and sources
	tx      *sql.Tx // nil between transactions
	stmts   map[string]*sql.Stmt
	ids     map[string]int64
	pending int
	begun   time.Time // start of the transaction
	changed int64
}

// NewBatch returns an empty batch for the data of a Xiaomi account. Everything
// else belongs to the account "". It starts a transaction at the first write.
func (s *Store) NewBatch(account string) *Batch {
	return &Batch{db: s.writer, prefix: AccountPrefix(account), stmts: map[string]*sql.Stmt{}, ids: map[string]int64{}}
}

// Changed returns the number of health data rows written so far.
func (b *Batch) Changed() int64 { return b.changed }

// Commit writes everything collected so far.
func (b *Batch) Commit() error {
	if b.tx == nil {
		return nil
	}
	err := b.tx.Commit()
	b.reset()
	return err
}

// Rollback drops everything since the last commit.
func (b *Batch) Rollback() error {
	if b.tx == nil {
		return nil
	}
	err := b.tx.Rollback()
	b.reset()
	clear(b.ids)
	return err
}

func (b *Batch) reset() {
	b.tx, b.pending = nil, 0
	clear(b.stmts) // Statements end with their transaction.
}

// begin starts a transaction if there is none.
func (b *Batch) begin(ctx context.Context) error {
	if b.tx != nil {
		return nil
	}
	tx, err := b.db.BeginTx(ctx, nil)
	if err == nil {
		b.tx, b.begun = tx, time.Now()
	}
	return err
}

// exec returns the number of changed rows.
func (b *Batch) exec(ctx context.Context, query string, args ...any) (int64, error) {
	// The transaction outlives ctx, so that a stopped sync keeps its data. It
	// also saves CPU time: for a context that can end, the driver starts a
	// goroutine per statement.
	ctx = context.WithoutCancel(ctx)
	if err := b.begin(ctx); err != nil {
		return 0, err
	}
	stmt := b.stmts[query]
	if stmt == nil {
		var err error
		if stmt, err = b.tx.PrepareContext(ctx, query); err != nil {
			return 0, err
		}
		b.stmts[query] = stmt
	}
	res, err := stmt.ExecContext(ctx, args...)
	if err != nil {
		return 0, err
	}
	b.pending++
	return res.RowsAffected()
}

// execData is exec for health data.
func (b *Batch) execData(ctx context.Context, query string, args ...any) error {
	n, err := b.exec(ctx, query, args...)
	b.changed += n
	return err
}

// lookup returns the ID of a name and creates it if necessary.
func (b *Batch) lookup(ctx context.Context, name, insert, query string) (int64, error) {
	key := query + name
	if id, ok := b.ids[key]; ok {
		return id, nil
	}
	if _, err := b.exec(ctx, insert, name); err != nil {
		return 0, err
	}
	var id int64
	if err := b.tx.QueryRowContext(ctx, query, name).Scan(&id); err != nil {
		return 0, err
	}
	b.ids[key] = id
	return id, nil
}

func (b *Batch) source(ctx context.Context, sid string) (int64, error) {
	return b.lookup(ctx, b.prefix+sid,
		"INSERT INTO source(sid) VALUES(?) ON CONFLICT DO NOTHING", "SELECT id FROM source WHERE sid=?")
}

func (b *Batch) metric(ctx context.Context, name string) (int64, error) {
	return b.lookup(ctx, name,
		"INSERT INTO metric(name) VALUES(?) ON CONFLICT DO NOTHING", "SELECT id FROM metric WHERE name=?")
}

// PutSource stores the name and the model of a device.
func (b *Batch) PutSource(ctx context.Context, sid, name, model string) error {
	_, err := b.exec(ctx, upsertSource, b.prefix+sid, name, model)
	return err
}

// PutSample stores a value and replaces an older one of the same instant.
func (b *Batch) PutSample(ctx context.Context, s health.Sample) error {
	src, err := b.source(ctx, s.SourceID)
	if err != nil {
		return err
	}
	metric, err := b.metric(ctx, s.Metric)
	if err != nil {
		return err
	}
	return b.execData(ctx, upsertSample, metric, s.Time, src, s.Value)
}

// PutSleep stores a night. A corrected night can start and end at other times
// than before, so it replaces every night of the same source that it overlaps.
// If the batch goes back in time, it can meet the first part of a night that is
// already complete, and leaves that one.
func (b *Batch) PutSleep(ctx context.Context, s health.Sleep) error {
	src, err := b.source(ctx, s.SourceID)
	if err != nil {
		return err
	}
	if b.Older {
		ctx := context.WithoutCancel(ctx) // like exec
		if err := b.begin(ctx); err != nil {
			return err
		}
		var complete bool
		err := b.tx.QueryRowContext(ctx, selectLaterSleep, s.Start-maxSession, s.End, s.End, src).Scan(&complete)
		if err != nil || complete {
			return err
		}
	}
	if err := b.execData(ctx, deleteOverlappingSleep, s.Start-maxSession, s.End, s.Start, src, s.Start); err != nil {
		return err
	}
	return b.execData(ctx, upsertSleep, s.Start, src, s.End, s.Day, s.Nap,
		s.Asleep, s.Deep, s.Light, s.REM, s.Awake, s.Score, s.Efficiency,
		s.HeartRate, s.HeartRateMin, s.HeartRateMax, s.SpO2, s.SpO2Min, s.Breath,
		s.HRV, s.HRVMin, s.HRVMax, s.Raw)
}

// PutWorkout stores a workout. It replaces overlapping ones of the same source
// and type.
func (b *Batch) PutWorkout(ctx context.Context, w health.Workout) error {
	src, err := b.source(ctx, w.SourceID)
	if err != nil {
		return err
	}
	if err := b.execData(ctx, deleteOverlappingWorkouts, w.Start-maxSession, w.End, w.Start, src, w.Start, w.Type); err != nil {
		return err
	}
	return b.execData(ctx, upsertWorkout, w.Start, src, w.Type, w.End, w.Day, w.Raw)
}

// PutReport stores a daily summary.
func (b *Batch) PutReport(ctx context.Context, r health.Report) error {
	src, err := b.source(ctx, r.SourceID)
	if err != nil {
		return err
	}
	return b.execData(ctx, upsertReport, r.Key, r.Day, src, r.Raw)
}

// PutUnmapped remembers that a field was delivered but not stored.
func (b *Batch) PutUnmapped(ctx context.Context, key, field string) error {
	_, err := b.exec(ctx, "INSERT INTO unmapped(key, field) VALUES(?,?) ON CONFLICT DO NOTHING", key, field)
	return err
}

// StreamDone records that a stream is synced until the given instant. That
// mark never moves back. A large or old batch is committed.
func (b *Batch) StreamDone(ctx context.Context, name string, until, now time.Time, unreadable int) error {
	if _, err := b.exec(ctx, upsertStreamDone, b.prefix+name, until.Unix(), now.Unix(), unreadable); err != nil {
		return err
	}
	return b.commitIfDue()
}

func (b *Batch) commitIfDue() error {
	if b.pending < flushRows && time.Since(b.begun) < flushAge {
		return nil
	}
	if err := b.Commit(); err != nil {
		return fmt.Errorf("commit: %w", err)
	}
	return nil
}

// StreamFailed records why a stream was refused. Its mark stays.
func (b *Batch) StreamFailed(ctx context.Context, name, reason string) error {
	_, err := b.exec(ctx, upsertStreamError, b.prefix+name, reason)
	return err
}
