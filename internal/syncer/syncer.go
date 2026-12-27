// Package syncer copies new data from the clouds of the vendors into the store.
package syncer

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/arthurforster/pulsarium/internal/cloud"
	"github.com/arthurforster/pulsarium/internal/config"
	"github.com/arthurforster/pulsarium/internal/huawei"
	"github.com/arthurforster/pulsarium/internal/store"
	"github.com/arthurforster/pulsarium/internal/xiaomi"
)

const (
	syncTimeout  = 20 * time.Minute
	deepInterval = 7*24*time.Hour - time.Hour // one hour less, because start times vary
	maxJitter    = 3 * time.Minute
	stopped      = "service was stopped"

	reasonSchedule = "schedule"
	reasonCatchUp  = "catch-up"

	// ReasonConnect starts a sync regardless of the shortest time between two:
	// a new account has no data yet.
	ReasonConnect = "connect"
)

// Reasons why a sync does not start.
var (
	ErrBusy      = errors.New("a sync is already running")
	ErrNoAccount = errors.New("no account of a vendor is connected")
	ErrHalted    = errors.New("syncs are stopped because the login was refused, connect the account again")
)

// Syncer runs syncs, never two at the same time.
type Syncer struct {
	cfg   config.Config
	store *store.Store
	now   func() time.Time

	xiaomi          xiaomi.Options // without Load and Save
	huawei          huawei.Options // without Load and Save
	huaweiConnected atomic.Int64
	accountsMu      sync.Mutex
	accounts        []*account

	mu      sync.Mutex     // held during a sync
	wanted  atomic.Bool    // somebody waits for mu
	turn    *Turn          // taken while data is fetched
	running sync.WaitGroup // syncs started by Start
	active  atomic.Bool    // whether there is one
}

// Option changes a Syncer for tests.
type Option func(*Syncer)

// WithClock replaces time.Now.
func WithClock(now func() time.Time) Option {
	return func(s *Syncer) { s.now = now }
}

// WithXiaomi changes the options of the client for Xiaomi.
func WithXiaomi(change func(*xiaomi.Options)) Option {
	return func(s *Syncer) { change(&s.xiaomi) }
}

// WithHuawei changes the options of the client for Huawei.
func WithHuawei(change func(*huawei.Options)) Option {
	return func(s *Syncer) { change(&s.huawei) }
}

// Turn lets several Syncers fetch one after the other, which limits the memory.
type Turn struct {
	taken   chan struct{} // Those who wait get it in their order.
	waiting atomic.Int32
}

// NewTurn returns a Turn for WithTurn.
func NewTurn() *Turn { return &Turn{taken: make(chan struct{}, 1)} }

func (t *Turn) enter() {
	t.waiting.Add(1)
	defer t.waiting.Add(-1)
	t.taken <- struct{}{}
}

func (t *Turn) leave() { <-t.taken }

// Wanted reports whether somebody waits.
func (t *Turn) Wanted() bool { return t.waiting.Load() > 0 }

// WithTurn shares a Turn with other Syncers.
func WithTurn(turn *Turn) Option {
	return func(s *Syncer) { s.turn = turn }
}

// New returns a Syncer. It does not connect.
func New(cfg config.Config, st *store.Store, options ...Option) *Syncer {
	s := &Syncer{cfg: cfg, store: st, now: time.Now, turn: NewTurn()}
	s.huawei.Location = cfg.Location
	for _, o := range options {
		o(s)
	}
	s.accounts = s.findAccounts()
	return s
}

// Ready returns nil if an account can sync, ErrNoAccount or ErrHalted.
func (s *Syncer) Ready(ctx context.Context) error {
	_, err := s.ready(ctx)
	return err
}

// Resume allows syncs again after a login was refused.
func (s *Syncer) Resume(ctx context.Context) error {
	for _, a := range s.list() {
		if err := s.store.SetRefusedLogin(ctx, a.id, ""); err != nil {
			return err
		}
	}
	return nil
}

// Next returns the time of the next scheduled sync.
func (s *Syncer) Next() (time.Time, bool) { return s.cfg.Schedule.Next(s.now()) }

// Sync runs a sync and waits for its result. days > 0 fetches that many days
// again. An error means that the sync did not start.
func (s *Syncer) Sync(ctx context.Context, reason string, days int) (store.Run, error) {
	done, err := s.Start(ctx, reason, days)
	if err != nil {
		return store.Run{}, err
	}
	return <-done, nil
}

// Start starts a sync in a goroutine and delivers its result on the channel.
// The goroutine ends with the sync, soon after ctx is canceled. See Wait.
func (s *Syncer) Start(ctx context.Context, reason string, days int) (<-chan store.Run, error) {
	unlock, err := s.lock()
	if err != nil {
		return nil, err
	}
	id, err := s.begin(ctx, reason)
	if err != nil {
		unlock()
		return nil, err
	}
	done := make(chan store.Run, 1) // Nobody has to receive.
	s.active.Store(true)
	s.running.Go(func() {
		run := s.run(ctx, id, reason, days)
		s.active.Store(false)
		unlock()
		done <- run
	})
	return done, nil
}

// Running reports whether a sync is running.
func (s *Syncer) Running() bool { return s.active.Load() }

// Wait blocks until no sync is running.
func (s *Syncer) Wait() { s.running.Wait() }

// lock keeps syncs apart, also those of another process on the same directory.
func (s *Syncer) lock() (unlock func(), err error) {
	if !s.mu.TryLock() {
		s.wanted.Store(true) // Older data can wait.
		return nil, ErrBusy
	}
	s.wanted.Store(false)
	f, err := os.OpenFile(filepath.Join(s.store.Dir(), "sync.lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		s.mu.Unlock()
		return nil, err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		_ = f.Close() // Nothing was written.
		s.mu.Unlock()
		if errors.Is(err, syscall.EWOULDBLOCK) {
			return nil, ErrBusy
		}
		return nil, fmt.Errorf("lock data directory: %w", err)
	}
	return func() {
		_ = f.Close() // This releases the lock.
		s.mu.Unlock()
	}, nil
}

func (s *Syncer) begin(ctx context.Context, reason string) (int64, error) {
	if err := s.Ready(ctx); err != nil {
		return 0, err
	}
	interval := s.cfg.MinInterval
	if reason == ReasonConnect {
		interval = 0
	}
	return s.store.BeginRun(ctx, reason, s.now().In(s.cfg.Location), interval)
}

// run does the work of a sync and records its result, also if it was stopped.
func (s *Syncer) run(ctx context.Context, id int64, reason string, days int) store.Run {
	started := time.Now()
	run, deep := s.fetch(ctx, days, reason != reasonSchedule && reason != reasonCatchUp)

	ctx = context.WithoutCancel(ctx)
	if err := s.store.FinishRun(ctx, id, run, s.now(), deep && run.State.Complete()); err != nil {
		slog.Error("cannot record the result of the sync", "error", err)
		run.State, run.Error = store.RunFailed, "database error"
	}
	slog.Info("sync finished", "reason", reason, "state", run.State, "requests", run.Requests,
		"changed", run.Changed, "duration", time.Since(started).Round(time.Millisecond), "error", run.Error)

	if deep && run.State.Complete() && s.cfg.BackupKeep > 0 {
		if _, err := s.store.Backup(ctx, s.cfg.BackupKeep, s.now().In(s.cfg.Location)); err != nil {
			slog.Error("backup failed", "error", err)
		}
	}
	if err := s.store.Checkpoint(ctx); err != nil {
		slog.Warn("checkpoint failed", "error", err)
	}
	return run
}

// fetch pulls the data of all accounts. The result covers all of them. search
// looks for new scales.
func (s *Syncer) fetch(ctx context.Context, days int, search bool) (run store.Run, deep bool) {
	s.turn.enter()
	defer s.turn.leave()
	if ctx.Err() != nil { // The syncs before this one have ended early for the same reason.
		return store.Run{State: store.RunInterrupted, Error: stopped}, false
	}
	ctx, cancel := context.WithTimeout(ctx, syncTimeout)
	defer cancel()
	accounts, err := s.ready(ctx)
	if err != nil {
		return store.Run{State: store.RunFailed, Error: err.Error()}, false
	}
	first, err := firstOfUsers(accounts)
	if err != nil {
		return store.Run{State: store.RunFailed, Error: err.Error()}, false
	}
	started := time.Now()
	pulls, runs := make([]*pull, len(accounts)), make([]store.Run, len(accounts))
	deep = true
	for i, a := range accounts {
		p := &pull{Syncer: s, account: a, days: days, search: search, first: first[i], batch: s.store.NewBatch(a.id)}
		pulls[i], runs[i] = p, s.conclude(ctx, p, p.run(ctx))
		if runs[i].State == store.RunInterrupted {
			return runs[i], false
		}
		deep = deep && p.deep && runs[i].State.Complete()
	}
	// Older data only follows when everybody has the new one.
	for i, p := range pulls {
		if !runs[i].State.Complete() {
			continue
		}
		runs[i] = s.conclude(ctx, p, p.history(ctx, started))
		if runs[i].State == store.RunInterrupted {
			return runs[i], false
		}
	}
	return combine(runs), deep
}

// combine sums up the results of several accounts.
func combine(runs []store.Run) store.Run {
	sum := store.Run{State: store.RunOK}
	failed := 0
	var problems []string
	for _, r := range runs {
		sum.Requests += r.Requests
		sum.Changed += r.Changed
		if r.Error != "" {
			problems = append(problems, r.Error)
		}
		switch r.State {
		case store.RunFailed:
			failed++
		case store.RunPartial:
			sum.State = store.RunPartial
		}
	}
	sum.Error = strings.Join(problems, "; ")
	switch failed {
	case 0:
	case len(runs):
		sum.State = store.RunFailed
	default:
		sum.State = store.RunPartial
	}
	return sum
}

// conclude writes what was fetched for an account and describes the result. err
// is the reason why the work ended early, or nil.
func (s *Syncer) conclude(ctx context.Context, p *pull, err error) (run store.Run) {
	a := p.account
	// Streams that were complete before a failure count. After a failed write
	// nothing does.
	if isStoreError(err) {
		err = errors.Join(err, p.batch.Rollback())
	} else if commitErr := p.batch.Commit(); commitErr != nil {
		err = errors.Join(err, &storeError{commitErr})
	}

	run = store.Run{State: store.RunOK, Requests: a.requests(), Changed: p.batch.Changed()}
	switch {
	case errors.Is(err, context.Canceled):
		run.State, run.Error = store.RunInterrupted, stopped
	case errors.Is(err, context.DeadlineExceeded):
		run.State, run.Error = store.RunFailed, "sync took too long"
	case err != nil:
		run.State, run.Error = store.RunFailed, err.Error()
	case len(p.refused) > 0:
		run.State, run.Error = store.RunPartial, fmt.Sprintf("refused: %v", p.refused)
	}
	if errors.Is(err, cloud.ErrLogin) {
		s.halt(ctx, a)
	}
	a.lastError.Store(&run.Error)
	return run
}

// halt stops the syncs of an account until its credentials change.
func (s *Syncer) halt(ctx context.Context, a *account) {
	ctx = context.WithoutCancel(ctx)
	slog.Error("login refused, syncs are stopped until the account is connected again", "vendor", a.vendor())
	if err := s.store.SetRefusedLogin(ctx, a.id, a.fingerprint()); err != nil {
		slog.Error("cannot record the refused login", "error", err)
	}
}

// RunSchedule syncs at the scheduled times until ctx is canceled. It sleeps in
// between. If the service was down at the last time, it syncs at once.
func (s *Syncer) RunSchedule(ctx context.Context) {
	if s.missedLast(ctx) {
		s.scheduled(ctx, reasonCatchUp)
	}
	for {
		next, ok := s.Next()
		if !ok {
			return
		}
		// The jitter spreads the load on the servers of the vendors.
		delay := next.Sub(s.now()) + rand.N(maxJitter) //nolint:gosec // Jitter needs no secure randomness.
		timer := time.NewTimer(delay)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
			s.scheduled(ctx, reasonSchedule)
		}
	}
}

func (s *Syncer) missedLast(ctx context.Context) bool {
	slot, ok := s.cfg.Schedule.Previous(s.now())
	if !ok {
		return false
	}
	last, err := s.store.LastCompleteStart(ctx)
	if err != nil {
		slog.Error("cannot read the last sync", "error", err)
		return false
	}
	return last.Before(slot)
}

func (s *Syncer) scheduled(ctx context.Context, reason string) {
	if _, err := s.Sync(ctx, reason, 0); err != nil && !errors.Is(err, ErrNoAccount) {
		slog.Warn("sync skipped", "reason", reason, "cause", err)
	}
}
