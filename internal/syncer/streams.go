package syncer

import (
	"context"
	"time"

	"github.com/arthurforster/pulsarium/internal/health"
	"github.com/arthurforster/pulsarium/internal/store"
	"github.com/arthurforster/pulsarium/internal/xiaomi"
)

// stream is one kind of data that a sync asks for.
type stream struct {
	name string
	core bool // a refusal makes the sync partial

	fetch func(ctx context.Context, c *xiaomi.Client, from, to time.Time) ([]xiaomi.Item, error)
	// save returns the number of unreadable records.
	save func(ctx context.Context, b *store.Batch, items []xiaomi.Item, loc *time.Location) (int, error)
}

// streams lists everything that the service fetches. Core streams come first:
// once one of them works, a refusal of another one is not a login problem.
var streams = []stream{
	samples("heart_rate", true),
	{name: "sleep", core: true, fetch: fetchKey("sleep"), save: saveSleep},
	samples("steps", true),
	samples("calories", true),
	samples("spo2", true),
	samples("stress", true),
	samples("resting_heart_rate", true),
	{name: "workouts", core: true, fetch: fetchWorkouts, save: saveWorkouts},
	reports("sleep"),
	reports("steps"),
	reports("calories"),
	reports("heart_rate"),
	reports("spo2"),
	reports("stress"),
	samples("single_heart_rate", false),
	samples("abnormal_heart_rate", false),
	samples("abnormal_heart_beat", false),
	samples("single_spo2", false),
	samples("single_stress", false),
	samples("high_stress", false),
	samples("vo2_max", false),
	samples("training_load", false),
	samples("pai", false),
	samples("vitality", false),
	samples("valid_stand", false),
	samples("intensity", false),
	samples("floors", false),
	samples("energy", false),
	samples("body_momentum", false),
	samples("light_sensitivity_value", false),
	samples("weight", false),
}

func fetchKey(key string) func(context.Context, *xiaomi.Client, time.Time, time.Time) ([]xiaomi.Item, error) {
	return func(ctx context.Context, c *xiaomi.Client, from, to time.Time) ([]xiaomi.Item, error) {
		return c.FitnessData(ctx, key, from, to)
	}
}

func fetchWorkouts(ctx context.Context, c *xiaomi.Client, from, to time.Time) ([]xiaomi.Item, error) {
	return c.Workouts(ctx, from, to)
}

func samples(key string, core bool) stream {
	return stream{name: key, core: core, fetch: fetchKey(key),
		save: func(ctx context.Context, b *store.Batch, items []xiaomi.Item, _ *time.Location) (unreadable int, err error) {
			for _, it := range items {
				values, unmapped, err := health.ParseSamples(it, key)
				if err != nil {
					unreadable++
					continue
				}
				for _, v := range values {
					if err := b.PutSample(ctx, v); err != nil {
						return unreadable, err
					}
				}
				for _, field := range unmapped {
					if err := b.PutUnmapped(ctx, key, field); err != nil {
						return unreadable, err
					}
				}
			}
			return unreadable, nil
		},
	}
}

func reports(key string) stream {
	return stream{
		name: "daily_report." + key,
		fetch: func(ctx context.Context, c *xiaomi.Client, from, to time.Time) ([]xiaomi.Item, error) {
			return c.DailyReports(ctx, key, from, to)
		},
		save: func(ctx context.Context, b *store.Batch, items []xiaomi.Item, loc *time.Location) (unreadable int, err error) {
			for _, it := range items {
				r, err := health.ParseReport(it, key, loc)
				if err != nil {
					unreadable++
					continue
				}
				if err := b.PutReport(ctx, r); err != nil {
					return unreadable, err
				}
			}
			return unreadable, nil
		},
	}
}

func saveSleep(ctx context.Context, b *store.Batch, items []xiaomi.Item, loc *time.Location) (unreadable int, err error) {
	var nights []health.Sleep
	for _, it := range items {
		night, err := health.ParseSleep(it, loc)
		if err != nil {
			unreadable++
			continue
		}
		nights = append(nights, night)
	}
	for _, night := range health.DropOlderVersions(nights) {
		if err := b.PutSleep(ctx, night); err != nil {
			return unreadable, err
		}
	}
	return unreadable, nil
}

func saveWorkouts(ctx context.Context, b *store.Batch, items []xiaomi.Item, loc *time.Location) (unreadable int, err error) {
	for _, it := range items {
		w, err := health.ParseWorkout(it, loc)
		if err != nil {
			unreadable++
			continue
		}
		if err := b.PutWorkout(ctx, w); err != nil {
			return unreadable, err
		}
	}
	return unreadable, nil
}
