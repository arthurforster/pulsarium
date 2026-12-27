package query

import (
	"context"
	"database/sql"
	"time"

	"github.com/arthurforster/pulsarium/internal/localtime"
)

// aggregate summarizes the samples of a period.
type aggregate struct {
	n             int64
	sum, min, max float64
}

func (a *aggregate) merge(b aggregate) {
	if a.n == 0 {
		*a = b
		return
	}
	a.n, a.sum, a.min, a.max = a.n+b.n, a.sum+b.sum, min(a.min, b.min), max(a.max, b.max)
}

func (a aggregate) avg() float64 { return round(a.sum / float64(a.n)) }

// bucket is a period of one source.
type bucket struct {
	start int64 // Unix seconds
	src   int64
}

const (
	selectDay = `
SELECT coalesce(min(src),0), coalesce(max(src),0), count(*), sum(value), min(value), max(value)
FROM sample WHERE metric=? AND ts>=? AND ts<?`

	selectDayBySource = `
SELECT src, count(*), sum(value), min(value), max(value)
FROM sample WHERE metric=? AND ts>=? AND ts<? GROUP BY src`
)

// byDay aggregates per local day. One range search per day is about twice as
// fast as a GROUP BY day, which has to sort all rows, and it is correct on days
// with a clock change.
func (q *Querier) byDay(ctx context.Context, m metric, from, to time.Time) (map[bucket]aggregate, error) {
	days := map[bucket]aggregate{}
	from, to, err := q.clip(ctx, m, from, to)
	if err != nil {
		return nil, err
	}
	stmt, err := q.db.PrepareContext(ctx, selectDay)
	if err != nil {
		return nil, err
	}
	defer stmt.Close()
	for from.Before(to) {
		start := localtime.DayStart(from, q.loc, 0).Unix()
		next := localtime.DayStart(from, q.loc, 1)
		if next.After(to) {
			next = to
		}
		var first, last int64
		var sum, low, high sql.NullFloat64
		var a aggregate
		if err := stmt.QueryRowContext(ctx, m.id, from.Unix(), next.Unix()).Scan(&first, &last, &a.n, &sum, &low, &high); err != nil {
			return nil, err
		}
		switch {
		case a.n == 0:
		case first == last:
			a.sum, a.min, a.max = sum.Float64, low.Float64, high.Float64
			days[bucket{start, first}] = a
		default:
			err := q.each(ctx, selectDayBySource, []any{m.id, from.Unix(), next.Unix()}, func(rows *sql.Rows) error {
				var src int64
				var a aggregate
				err := rows.Scan(&src, &a.n, &a.sum, &a.min, &a.max)
				days[bucket{start, src}] = a
				return err
			})
			if err != nil {
				return nil, err
			}
		}
		from = next
	}
	return days, nil
}

// clip shortens a timespan to the existing data, so that a long empty one
// costs nothing.
func (q *Querier) clip(ctx context.Context, m metric, from, to time.Time) (start, end time.Time, err error) {
	var oldest, newest sql.NullInt64
	err = q.db.QueryRowContext(ctx, `SELECT (SELECT min(ts) FROM sample WHERE metric=?1), (SELECT max(ts) FROM sample WHERE metric=?1)`,
		m.id).Scan(&oldest, &newest)
	if err != nil || !oldest.Valid {
		return from, from, err
	}
	if t := time.Unix(oldest.Int64, 0); from.Before(t) {
		from = t
	}
	if t := time.Unix(newest.Int64+1, 0); to.After(t) {
		to = t
	}
	return from, to, nil
}
