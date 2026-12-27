package syncer

import (
	"context"
	"errors"
	"time"

	"github.com/arthurforster/pulsarium/internal/cloud"
	"github.com/arthurforster/pulsarium/internal/localtime"
	"github.com/arthurforster/pulsarium/internal/store"
)

// chunkDays limits how much data is in memory at once.
const chunkDays = 7

// storeError marks a failure of the local database.
type storeError struct{ err error }

func (e *storeError) Error() string { return "database: " + e.err.Error() }
func (e *storeError) Unwrap() error { return e.err }

// pull is the state of the sync of one account.
type pull struct {
	*Syncer
	account *account
	batch   *store.Batch
	days    int  // days to fetch again on request, or 0
	search  bool // whether to look for new scales
	first   bool // whether this is the first account of its user
	parts   []*part

	states  map[string]store.StreamState
	deep    bool     // the weekly sync with the large overlap
	refused []string // core streams that the vendor refused
}

func isStoreError(err error) bool {
	_, ok := errors.AsType[*storeError](err)
	return ok
}

// run fetches what is new. A failure of the network, the login or the database
// ends it. The refusal of a single stream does not.
func (p *pull) run(ctx context.Context) error {
	lastDeep, err := p.store.LastDeep(ctx)
	if err != nil {
		return &storeError{err}
	}
	p.deep = p.now().Sub(lastDeep) >= deepInterval
	if p.states, err = p.store.StreamStates(ctx); err != nil {
		return &storeError{err}
	}
	if p.parts, err = p.account.connect(ctx, p); err != nil {
		return err
	}
	for _, part := range p.parts {
		if err := p.recent(ctx, part); err != nil {
			return err
		}
	}
	return p.account.finish(ctx, p)
}

func (p *pull) state(stream string) (state store.StreamState, known bool) {
	state, known = p.states[store.AccountPrefix(p.account.id)+stream]
	return state, known
}

// recent fetches the new data of a part in chunks.
func (p *pull) recent(ctx context.Context, part *part) error {
	state, _ := p.state(part.name)
	if state.NeverWorked && !part.core && !p.deep && p.days == 0 {
		part.refused = true
		return nil // Optional data that is refused is tried again once a week.
	}
	now := p.now()
	end := localtime.DayStart(now, p.cfg.Location, 1)
	unreadable := 0
	for from := p.start(state, now); from.Before(end); {
		to := localtime.DayStart(from, p.cfg.Location, chunkDays)
		if to.After(end) {
			to = end
		}
		_, bad, err := part.fetch(ctx, from, to)
		switch {
		case isRefusal(err):
			part.refused = true
			if part.core {
				p.refused = append(p.refused, part.name)
			}
			if err := p.batch.StreamFailed(ctx, part.name, err.Error()); err != nil {
				return &storeError{err}
			}
			return nil
		case errors.Is(err, cloud.ErrSession):
			// Nothing works, even with a new session.
			return cloud.ErrLogin
		case err != nil:
			return err
		}
		unreadable += bad
		until := to
		if until.After(now) {
			until = now
		}
		if err := p.batch.StreamDone(ctx, part.name, until, now, unreadable); err != nil {
			return &storeError{err}
		}
		from = to
	}
	return nil
}

// start returns the first instant to fetch. The overlap with the last sync
// finds corrections and late uploads.
func (p *pull) start(state store.StreamState, now time.Time) time.Time {
	switch {
	case p.days > 0:
		return localtime.DayStart(now, p.cfg.Location, -p.days)
	case state.SyncedUntil.IsZero():
		return localtime.DayStart(now, p.cfg.Location, -min(recentDays, p.cfg.InitialDays))
	}
	overlap := p.cfg.OverlapDays
	if p.deep {
		overlap = max(overlap, p.cfg.DeepDays)
	}
	last := state.SyncedUntil
	if last.After(now) {
		last = now // The clock was set back.
	}
	return localtime.DayStart(last, p.cfg.Location, -overlap)
}

func isRefusal(err error) bool {
	_, ok := errors.AsType[*cloud.RefusedError](err)
	return ok
}
