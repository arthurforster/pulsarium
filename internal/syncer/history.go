package syncer

import (
	"cmp"
	"context"
	"errors"
	"log/slog"
	"slices"
	"time"

	"github.com/arthurforster/pulsarium/internal/cloud"
	"github.com/arthurforster/pulsarium/internal/localtime"
	"github.com/arthurforster/pulsarium/internal/store"
)

const (
	// recentDays come first at the first sync, everything older after that.
	recentDays = 7

	// historyTime ends the search for older data. The next sync goes on.
	historyTime = 10 * time.Minute

	// No cloud says when the data begins. The search ends after a time without
	// any. The leading part, which every device delivers, is patient. All others
	// follow it and only look a little further.
	leadGapDays = 728
	gapDays     = 28

	// Far fewer requests are necessary with larger chunks where there is little
	// data. The limit keeps the memory small.
	wideDays      = 28
	sparseRecords = 1000
)

// part is one kind of data in a cloud.
type part struct {
	name  string
	core  bool // a refusal makes the sync partial
	lead  bool // shows where the data of the account begins
	whole bool // needs no chunks
	wide  bool // allows chunks of wideDays
	// fetch stores the data of a timespan and counts the records.
	fetch   func(ctx context.Context, from, to time.Time) (found, unreadable int, err error)
	refused bool // in this sync
}

// history fetches what is older than the first sync, the newest first. It
// remembers how far it came and never does it again. Its problems do not spoil
// the sync, whose new data is already there. Only a stop, a refused login and
// the database end it with an error.
func (p *pull) history(ctx context.Context, started time.Time) error {
	if p.days > 0 || p.cfg.InitialDays <= recentDays {
		return nil
	}
	known, err := p.store.Histories(ctx, p.account.id)
	if err != nil {
		return &storeError{err}
	}
	p.batch.Older = true
	begin := localtime.DayStart(p.now(), p.cfg.Location, -recentDays)
	var open []*part
	for _, part := range p.parts {
		h, ok := known[part.name]
		if part.refused || h.Done {
			continue
		}
		if !ok { // The status shows what is still missing.
			known[part.name] = store.History{Since: begin, First: begin}
			if err := p.batch.PutHistory(ctx, part.name, known[part.name]); err != nil {
				return &storeError{err}
			}
		}
		open = append(open, part)
	}
	slices.SortStableFunc(open, func(a, b *part) int { return cmp.Compare(rank(a), rank(b)) })

	search := search{started: started, gap: gapDays, first: begin}
	lead := slices.IndexFunc(p.parts, func(part *part) bool { return part.lead })
	if h, ok := known[p.parts[lead].name]; ok {
		search.first = h.First
	} else { // It is refused, so all others have to find the beginning.
		search.gap = leadGapDays
	}
	failures := 0
	for _, part := range open {
		h, err := p.older(ctx, part, known[part.name], search)
		switch {
		case err == nil:
			if part.lead {
				search.first = h.First
			}
		case errors.Is(err, errPaused), errors.Is(ctx.Err(), context.DeadlineExceeded):
			return nil
		case isStoreError(err), ctx.Err() != nil, errors.Is(err, cloud.ErrLogin):
			return err
		default:
			slog.Warn("cannot fetch older data now", "stream", part.name, "cause", err)
			// Without the lead nobody knows where to stop. After two failures
			// probably nothing works.
			if failures++; part.lead || failures == 2 {
				return nil
			}
		}
	}
	return nil
}

func rank(p *part) int {
	if p.lead {
		return 0
	}
	return 1
}

// errPaused leaves the rest of the history to the next sync.
var errPaused = errors.New("paused")

// search says when to stop looking for older data.
type search struct {
	started time.Time
	first   time.Time // where the leading part begins
	gap     int       // days without data that end the search
}

// older goes back in time until there is nothing more.
func (p *pull) older(ctx context.Context, part *part, h store.History, search search) (store.History, error) {
	oldest := localtime.DayStart(p.now(), p.cfg.Location, -p.cfg.InitialDays)
	if part.lead {
		search.gap = leadGapDays
	}
	days, wide := chunkDays, part.wide
	for !h.Done {
		if p.wanted.Load() || time.Since(search.started) > historyTime {
			return h, errPaused
		}
		if err := p.giveWay(ctx); err != nil {
			return h, err
		}
		from := localtime.DayStart(h.Since, p.cfg.Location, -days)
		if part.whole || from.Before(oldest) {
			from = oldest
		}
		found, _, err := part.fetch(ctx, from, h.Since)
		switch {
		case isRefusal(err) && days > chunkDays: // Perhaps only because it was too much at once.
			days, wide = chunkDays, false
			continue
		case isRefusal(err):
			if err := p.stillWorks(ctx, part); err != nil {
				return h, err
			}
			slog.Info("no older data", "stream", part.name, "until", h.Since.Format(time.DateOnly), "cause", err)
			h.Done = true
		case errors.Is(err, cloud.ErrSession):
			return h, cloud.ErrLogin
		case err != nil:
			return h, err
		default:
			h.Since = from
			if found > 0 {
				h.First = from
			}
			end := h.First
			if search.first.Before(end) {
				end = search.first
			}
			h.Done = !from.After(oldest) || !from.After(localtime.DayStart(end, p.cfg.Location, -search.gap))
			if days = chunkDays; wide && found < sparseRecords {
				days = wideDays
			}
		}
		if err := p.batch.PutHistory(ctx, part.name, h); err != nil {
			return h, &storeError{err}
		}
	}
	return h, nil
}

// stillWorks tells the end of the data from a vendor that refuses everything
// for now, for example because of too many requests.
func (p *pull) stillWorks(ctx context.Context, part *part) error {
	today := localtime.DayStart(p.now(), p.cfg.Location, 0)
	_, _, err := part.fetch(ctx, today, localtime.DayStart(today, p.cfg.Location, 1))
	if isRefusal(err) {
		return errPaused
	}
	return err
}

// giveWay lets the syncs of other people go first.
func (p *pull) giveWay(ctx context.Context) error {
	if !p.turn.Wanted() {
		return nil
	}
	if err := p.batch.Commit(); err != nil { // Uploads must not wait for it.
		return &storeError{err}
	}
	p.turn.leave()
	// The caller leaves again, so this must not give up. The others end with ctx too.
	p.turn.enter()
	return ctx.Err()
}
