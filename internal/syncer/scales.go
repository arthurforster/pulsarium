package syncer

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"time"

	"github.com/arthurforster/pulsarium/internal/cloud"
	"github.com/arthurforster/pulsarium/internal/config"
	"github.com/arthurforster/pulsarium/internal/health"
	"github.com/arthurforster/pulsarium/internal/localtime"
	"github.com/arthurforster/pulsarium/internal/store"
	"github.com/arthurforster/pulsarium/internal/xiaomi"
)

// searchStream is the search for scales in Xiaomi Home.
const searchStream = "scales"

var errOthers = errors.New("belong to other people or are not assigned to anybody in the app")

// weighings fetches the scales in Xiaomi Home. A scale can be registered in any
// region, whatever that of the watch is. Because that takes a request for each,
// scheduled syncs only search once a week, and otherwise ask the known scales.
//
// Mi Fitness has already worked at this point. So no problem here ends the sync,
// apart from a stop and the local database.
func (p *xiaomiPull) weighings(ctx context.Context) error {
	if _, searched := p.state(searchStream); !searched || p.search || p.deep || p.days > 0 {
		if err := p.optional(ctx, searchStream, p.findScales(ctx)); err != nil {
			return err
		}
	}
	scales, err := p.store.Scales(ctx, p.account.id)
	if err != nil {
		return &storeError{err}
	}
	for _, scale := range scales {
		err := p.weigh(ctx, scale)
		p.parts = append(p.parts, &part{name: scale.Source(), whole: true, refused: err != nil && !errors.Is(err, errOthers),
			fetch: func(ctx context.Context, from, to time.Time) (found, unreadable int, err error) {
				found, unreadable, _, err = p.fetchWeighings(ctx, scale, from, to)
				if errors.Is(err, cloud.ErrLogin) || errors.Is(err, cloud.ErrSession) { // Mi Fitness still works.
					err = errors.New("Xiaomi Home: " + err.Error())
				}
				return found, unreadable, err
			}})
		if err := p.optional(ctx, scale.Source(), err); err != nil {
			return err
		}
	}
	return nil
}

// optional records a failure of a stream and returns only errors that end the
// sync.
func (p *xiaomiPull) optional(ctx context.Context, stream string, err error) error {
	if err == nil {
		return nil
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if isStoreError(err) {
		return err
	}
	if err := p.batch.StreamFailed(ctx, stream, "Xiaomi Home: "+err.Error()); err != nil {
		return &storeError{err}
	}
	return nil
}

func (p *xiaomiPull) findScales(ctx context.Context) error {
	var refusal error
	answered := false
	for _, region := range config.Regions {
		var found, shared []xiaomi.Device
		err := p.home.ask(ctx, func() (err error) {
			found, err = p.login.home.Scales(ctx, region)
			return err
		})
		switch {
		case isRefusal(err): // An account need not exist in every region.
			refusal = err
			continue
		case err != nil:
			return err
		}
		answered = true
		err = p.home.ask(ctx, func() (err error) {
			shared, err = p.login.home.SharedScales(ctx, region)
			return err
		})
		switch {
		case isRefusal(err): // The others still count.
			slog.Info("shared homes refused", "region", region, "cause", err)
		case err != nil:
			return err
		}
		for _, d := range append(found, shared...) {
			scale := store.Scale{Region: region, ID: d.ID, Model: d.Model}
			if err := p.batch.PutSource(ctx, scale.Source(), cmp.Or(d.Name, "Scale"), d.Model); err != nil {
				return &storeError{err}
			}
		}
	}
	if !answered {
		return refusal
	}
	now := p.now()
	if err := p.batch.StreamDone(ctx, searchStream, now, now, 0); err != nil {
		return &storeError{err}
	}
	// The next step reads the scales.
	if err := p.batch.Commit(); err != nil {
		return &storeError{err}
	}
	return nil
}

func (p *xiaomiPull) weigh(ctx context.Context, scale store.Scale) error {
	state, _ := p.state(scale.Source())
	now := p.now()
	found, unreadable, others, err := p.fetchWeighings(ctx, scale, p.start(state, now), localtime.DayStart(now, p.cfg.Location, 1))
	if err != nil {
		return err
	}
	if err := p.batch.StreamDone(ctx, scale.Source(), now, now, unreadable); err != nil {
		return &storeError{err}
	}
	if found == 0 && others > 0 {
		return fmt.Errorf("%d measurements %w", others, errOthers)
	}
	return nil
}

// fetchWeighings stores the measurements of the owner. others counts those of
// other people.
func (p *xiaomiPull) fetchWeighings(ctx context.Context, scale store.Scale, from, to time.Time) (found, unreadable, others int, err error) {
	var items []xiaomi.Item
	if err := p.home.ask(ctx, func() (err error) {
		items, others, err = p.login.home.Weighings(ctx, scale.Region, xiaomi.Device{ID: scale.ID, Model: scale.Model}, from, to)
		return err
	}); err != nil {
		return 0, 0, 0, err
	}
	for _, it := range items {
		it.SourceID = scale.Source()
		samples, err := health.ParseWeighing(it)
		if err != nil {
			unreadable++
			continue
		}
		for _, s := range samples {
			if err := p.batch.PutSample(ctx, s); err != nil {
				return 0, 0, 0, &storeError{err}
			}
		}
	}
	return len(items), unreadable, others, nil
}

// firstOfUsers returns for each account whether it is the first one of its user.
// The others would find the same scales again.
func firstOfUsers(accounts []*account) ([]bool, error) {
	first := make([]bool, len(accounts))
	var users []string
	for i, a := range accounts {
		user, _, err := a.owner()
		if err != nil {
			return nil, err
		}
		user = string(a.vendor()) + " " + user
		first[i] = !slices.Contains(users, user)
		users = append(users, user)
	}
	return first, nil
}
