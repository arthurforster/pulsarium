package query

import (
	"context"
	"database/sql"
	"slices"
	"strings"
	"time"

	"github.com/arthurforster/pulsarium/internal/localtime"
)

const (
	defaultOverviewDays = 7 // Each day costs about 500 characters.
	maxOverviewDays     = 100
)

var overviewMetrics = []string{"steps", "distance", "calories_active", "calories_total", "floors", "elevation_gained",
	"wheelchair_pushes", "water", "calories_eaten", "protein_eaten", "carbs_eaten", "fat_eaten", "mindfulness",
	"heart_rate", "resting_heart_rate", "hrv", "respiratory_rate", "spo2", "stress", "vo2_max", "training_load", "pai",
	"vitality", "weight", "body_fat", "muscle_mass", "systolic", "diastolic", "blood_glucose", "body_temperature"}

var overviewSleepFields = []string{"start", "end", "nap", "asleep_min", "deep_min", "rem_min", "score", "hrv_avg", "breath_avg"}

// dayMap collects the entries of an overview.
type dayMap map[string]Object

// section returns the named part of a day and creates it if necessary.
func (d dayMap) section(day, name string) Object {
	if d[day] == nil {
		d[day] = Object{"day": day}
	}
	s, ok := d[day][name].(Object)
	if !ok {
		s = Object{}
		d[day][name] = s
	}
	return s
}

// Overview returns the main values of each day. Values are kept apart by
// source.
func (q *Querier) Overview(ctx context.Context, in ListInput) (*List, error) {
	list, err := q.newList(in, defaultOverviewDays, "Values by source. Do not add up steps or calories of several sources. Absent days and fields were not measured or not delivered.")
	if err != nil {
		return nil, err
	}
	from, to, err := q.timespan(list.From, list.To, defaultEntries)
	if err != nil {
		return nil, err
	}
	limit := limitRows(in.Limit, defaultEntries, maxOverviewDays)
	if first := localtime.DayStart(to.Add(-time.Second), q.loc, 1-limit); from.Before(first) {
		from, list.From, list.Truncated = first, q.formatDay(first), true
	}
	names, err := q.sources(ctx)
	if err != nil {
		return nil, err
	}

	days := dayMap{}
	if err := q.addMetrics(ctx, days, names, from, to); err != nil {
		return nil, err
	}
	if err := q.addSleep(ctx, days, list.From, list.To); err != nil {
		return nil, err
	}
	if in.Details {
		if err := q.addReports(ctx, days, names, list.From, list.To); err != nil {
			return nil, err
		}
	}
	if list.Notes, err = q.notesFor(ctx, list.From, list.To); err != nil {
		return nil, err
	}
	for _, day := range days {
		list.Items = append(list.Items, day)
	}
	slices.SortFunc(list.Items, func(a, b Object) int {
		return strings.Compare(b["day"].(string), a["day"].(string))
	})
	return q.finish(ctx, list, limit, newestOfAll)
}

func (q *Querier) addMetrics(ctx context.Context, days dayMap, names map[int64]string, from, to time.Time) error {
	for _, name := range overviewMetrics {
		m, err := q.metric(ctx, name)
		if err != nil {
			return err
		}
		values, err := q.byDay(ctx, m, from, to)
		if err != nil {
			return err
		}
		for b, a := range values {
			var v any
			switch {
			case m.additive || a.n == 1:
				v = round(a.sum)
			default:
				v = Object{"avg": a.avg(), "min": a.min, "max": a.max, "n": a.n}
			}
			days.section(q.formatDay(time.Unix(b.start, 0)), name)[names[b.src]] = v
		}
	}
	return nil
}

func (q *Querier) addSleep(ctx context.Context, days dayMap, from, to string) error {
	nights, err := q.Sleep(ctx, ListInput{From: from, To: to, Limit: maxEntries})
	if err != nil {
		return err
	}
	for _, night := range nights.Items {
		short := Object{}
		for _, field := range overviewSleepFields {
			if v, ok := night[field]; ok {
				short[field] = v
			}
		}
		day := night["day"].(string)
		section := days.section(day, "sleep")
		source := night["source"].(string)
		sessions, _ := section[source].([]Object)
		section[source] = append(sessions, short)
	}
	return nil
}

// addReports adds the summaries that Xiaomi calculated.
func (q *Querier) addReports(ctx context.Context, days dayMap, names map[int64]string, from, to string) error {
	return q.each(ctx, "SELECT key, day, src, raw FROM daily WHERE day>=? AND day<=?", []any{from, to}, func(rows *sql.Rows) error {
		var key, day, raw string
		var src int64
		if err := rows.Scan(&key, &day, &src, &raw); err != nil {
			return err
		}
		fields, err := scalars(raw)
		if err != nil {
			return err
		}
		days.section(day, "xiaomi_report")[key+" / "+names[src]] = fields
		return nil
	})
}
