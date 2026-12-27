package query

import (
	"cmp"
	"context"
	"database/sql"
	"fmt"
	"slices"
	"time"

	"github.com/arthurforster/pulsarium/internal/localtime"
)

const (
	defaultPoints = 200
	maxPoints     = 2000
)

// TimeseriesInput selects a metric, a timespan and a resolution.
type TimeseriesInput struct {
	Metric     string `json:"metric" jsonschema:"for example heart_rate, spo2, stress, steps, weight, body_fat, systolic or blood_glucose; the status tool lists all metrics"`
	From       string `json:"from,omitempty" jsonschema:"start in local time, 2026-01-31 or 2026-01-31T07:30; default: 7 days"`
	To         string `json:"to,omitempty" jsonschema:"end in local time, a date includes that day; default: today"`
	Resolution string `json:"resolution,omitempty" jsonschema:"raw, 5min, 15min, hour, day, week or month; default: day"`
	Limit      int    `json:"limit,omitempty" jsonschema:"most rows to return, 10 to 2000; default: 200"`
}

// Timeseries is a table. Columns names the values of each row.
type Timeseries struct {
	Metric     string           `json:"metric"`
	Resolution string           `json:"resolution"`
	From       string           `json:"from"`
	To         string           `json:"to"`
	Sources    map[int64]string `json:"sources,omitempty"`
	Columns    []string         `json:"columns"`
	Rows       [][]any          `json:"rows"`
	NextFrom   string           `json:"next_from,omitempty"` // start of the next page
	Note       string           `json:"note,omitempty"`
	Freshness  Freshness        `json:"data_status"`
}

type point struct {
	bucket
	aggregate
}

// Timeseries returns one metric over time.
func (q *Querier) Timeseries(ctx context.Context, in TimeseriesInput) (*Timeseries, error) {
	from, to, err := q.timespan(in.From, in.To, 7)
	if err != nil {
		return nil, err
	}
	m, err := q.metric(ctx, in.Metric)
	if err != nil {
		return nil, err
	}
	resolution := cmp.Or(in.Resolution, "day")
	limit := limitRows(in.Limit, defaultPoints, maxPoints)
	points, err := q.points(ctx, m, resolution, from, to, limit+1)
	if err != nil {
		return nil, err
	}
	names, err := q.sources(ctx)
	if err != nil {
		return nil, err
	}
	out := &Timeseries{Metric: in.Metric, Resolution: resolution, From: q.format(from.Unix()), To: q.format(to.Unix())}
	if len(points) > limit {
		cut := pageEnd(points, limit)
		out.NextFrom = q.format(points[cut].start)
		points = points[:cut]
	}
	q.fill(out, points, m, names)
	out.Freshness, err = q.freshness(ctx, "SELECT max(ts) FROM sample WHERE metric=?", m.id)
	return out, err
}

// points returns at most limit points in order of time and source.
func (q *Querier) points(ctx context.Context, m metric, resolution string, from, to time.Time, limit int) ([]point, error) {
	switch resolution {
	case "raw":
		return q.scanPoints(ctx, 1, `SELECT ts, src, 1, value, value, value FROM sample
			WHERE metric=? AND ts>=? AND ts<? ORDER BY ts, src LIMIT ?`, m.id, from.Unix(), to.Unix(), limit)
	case "5min":
		return q.fixedBuckets(ctx, m, 5*time.Minute, from, to, limit)
	case "15min":
		return q.fixedBuckets(ctx, m, 15*time.Minute, from, to, limit)
	case "hour":
		return q.fixedBuckets(ctx, m, time.Hour, from, to, limit)
	case "day":
		return q.calendarBuckets(ctx, m, from, to, limit, func(day time.Time) time.Time { return day })
	case "week":
		return q.calendarBuckets(ctx, m, from, to, limit, func(day time.Time) time.Time {
			return localtime.DayStart(day, q.loc, -(int(day.Weekday())+6)%7) // Monday
		})
	case "month":
		return q.calendarBuckets(ctx, m, from, to, limit, func(day time.Time) time.Time {
			return localtime.DayStart(day, q.loc, 1-day.Day())
		})
	}
	return nil, fmt.Errorf("unknown resolution %q, use raw, 5min, 15min, hour, day, week or month", resolution)
}

// fixedBuckets aggregates over periods that do not depend on the calendar.
func (q *Querier) fixedBuckets(ctx context.Context, m metric, size time.Duration, from, to time.Time, limit int) ([]point, error) {
	seconds := int64(size / time.Second)
	return q.scanPoints(ctx, seconds, `SELECT ts/? AS b, src, count(*), sum(value), min(value), max(value) FROM sample
		WHERE metric=? AND ts>=? AND ts<? GROUP BY b, src ORDER BY b, src LIMIT ?`,
		seconds, m.id, from.Unix(), to.Unix(), limit)
}

// scanPoints reads points whose time is given in units of so many seconds.
func (q *Querier) scanPoints(ctx context.Context, unit int64, query string, args ...any) ([]point, error) {
	var points []point
	err := q.each(ctx, query, args, func(rows *sql.Rows) error {
		var p point
		err := rows.Scan(&p.start, &p.src, &p.n, &p.sum, &p.min, &p.max)
		p.start *= unit
		points = append(points, p)
		return err
	})
	return points, err
}

// calendarBuckets merges days into the periods that startOf returns.
func (q *Querier) calendarBuckets(ctx context.Context, m metric, from, to time.Time, limit int, startOf func(time.Time) time.Time) ([]point, error) {
	days, err := q.byDay(ctx, m, from, to)
	if err != nil {
		return nil, err
	}
	merged := map[bucket]aggregate{}
	for day, a := range days {
		key := bucket{startOf(time.Unix(day.start, 0).In(q.loc)).Unix(), day.src}
		sum := merged[key]
		sum.merge(a)
		merged[key] = sum
	}
	points := make([]point, 0, len(merged))
	for b, a := range merged {
		points = append(points, point{b, a})
	}
	slices.SortFunc(points, func(a, b point) int {
		return cmp.Or(cmp.Compare(a.start, b.start), cmp.Compare(a.src, b.src))
	})
	return points[:min(len(points), limit)], nil
}

// pageEnd returns the index at which the page ends. It does not separate the
// sources of one instant, unless a page has room for a single instant only.
func pageEnd(points []point, limit int) int {
	cut := limit
	for cut > 0 && points[cut-1].start == points[limit].start {
		cut--
	}
	if cut == 0 {
		return limit
	}
	return cut
}

// fill converts points into a table. The source is a column only if there is
// more than one.
func (q *Querier) fill(out *Timeseries, points []point, m metric, names map[int64]string) {
	out.Sources = map[int64]string{}
	for _, p := range points {
		out.Sources[p.src] = names[p.src]
	}
	severalSources := len(out.Sources) > 1
	calendar := out.Resolution == "day" || out.Resolution == "week" || out.Resolution == "month"

	out.Columns = []string{"time"}
	if calendar {
		out.Columns = []string{"day"}
	}
	if severalSources {
		out.Columns = append(out.Columns, "source")
	}
	switch {
	case out.Resolution == "raw":
		out.Columns = append(out.Columns, "value")
	case m.additive:
		out.Columns = append(out.Columns, "sum", "n")
	default:
		out.Columns = append(out.Columns, "avg", "min", "max", "n")
	}

	out.Rows = make([][]any, 0, len(points))
	for _, p := range points {
		row := make([]any, 0, len(out.Columns))
		if calendar {
			row = append(row, q.formatDay(time.Unix(p.start, 0)))
		} else {
			row = append(row, q.format(p.start))
		}
		if severalSources {
			row = append(row, p.src)
		}
		switch {
		case out.Resolution == "raw":
			row = append(row, p.sum)
		case m.additive:
			row = append(row, round(p.sum), p.n)
		default:
			row = append(row, p.avg(), p.min, p.max, p.n)
		}
		out.Rows = append(out.Rows, row)
	}

	switch {
	case len(points) == 0:
		out.Note = "No measurements in this timespan."
	case severalSources && m.additive:
		out.Note = "Several sources can count the same movement. Do not add them up."
	}
}
