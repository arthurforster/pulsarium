// Package query answers questions about the stored health data. It only reads
// from the local database.
package query

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"math"
	"strconv"
	"time"

	"github.com/arthurforster/pulsarium/internal/health"
	"github.com/arthurforster/pulsarium/internal/localtime"
	"github.com/arthurforster/pulsarium/internal/store"
)

// Object is a JSON object. Fields without a measurement are absent.
type Object = map[string]any

// Querier answers queries. It is safe for concurrent use.
type Querier struct {
	db  *sql.DB
	loc *time.Location
	now func() time.Time
}

// New returns a Querier. Days follow loc.
func New(db *sql.DB, loc *time.Location, now func() time.Time) *Querier {
	return &Querier{db: db, loc: loc, now: now}
}

// Freshness tells how old the answer is. It is part of every answer.
type Freshness struct {
	LastSync   string `json:"last_successful_sync,omitempty"`
	LastState  string `json:"last_sync_state"`
	LastError  string `json:"last_sync_error,omitempty"`
	LastUpload string `json:"last_phone_upload,omitempty"`
	NewestData string `json:"newest_data,omitempty"`
}

// Queries for the newest instant of the data. They only read a few rows of an index.
const (
	newestSleep   = "SELECT max(end) FROM sleep WHERE day=(SELECT max(day) FROM sleep)"
	newestWorkout = "SELECT max(coalesce(end, start)) FROM workout WHERE start=(SELECT max(start) FROM workout)"
	newestOfAll   = "SELECT max(newest) FROM (SELECT max((SELECT max(ts) FROM sample WHERE metric=metric.id)) AS newest FROM metric" +
		" UNION ALL " + newestSleep + " UNION ALL " + newestWorkout + ")"
)

// freshness describes the last sync. newestSQL selects the newest instant of
// the data in question.
func (q *Querier) freshness(ctx context.Context, newestSQL string, args ...any) (Freshness, error) {
	f := Freshness{LastState: "never synced"}
	var message sql.NullString
	err := q.db.QueryRowContext(ctx, "SELECT state, error FROM sync_run ORDER BY id DESC LIMIT 1").Scan(&f.LastState, &message)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return Freshness{}, err
	}
	f.LastError = message.String

	var finished, uploaded, newest sql.NullInt64
	err = q.db.QueryRowContext(ctx, "SELECT finished FROM sync_run WHERE state IN(?,?) ORDER BY id DESC LIMIT 1",
		store.RunOK, store.RunPartial).Scan(&finished)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return Freshness{}, err
	}
	if err := q.db.QueryRowContext(ctx, "SELECT max(last_ok) FROM stream WHERE name LIKE ?||'%'", store.PhoneStream).Scan(&uploaded); err != nil {
		return Freshness{}, err
	}
	if err := q.db.QueryRowContext(ctx, newestSQL, args...).Scan(&newest); err != nil {
		return Freshness{}, err
	}
	f.LastSync, f.LastUpload, f.NewestData = q.formatNull(finished), q.formatNull(uploaded), q.formatNull(newest)
	return f, nil
}

// each runs a query and calls scan for every row until it returns an error.
func (q *Querier) each(ctx context.Context, query string, args []any, scan func(*sql.Rows) error) error {
	rows, err := q.db.QueryContext(ctx, query, args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		if err := scan(rows); err != nil {
			return err
		}
	}
	return rows.Err()
}

// sources returns a unique name for every data source.
func (q *Querier) sources(ctx context.Context) (map[int64]string, error) {
	names := map[int64]string{}
	count := map[string]int{}
	err := q.each(ctx, "SELECT id, coalesce(nullif(name,''), nullif(model,''), 'source '||id) FROM source", nil,
		func(rows *sql.Rows) error {
			var id int64
			var name string
			if err := rows.Scan(&id, &name); err != nil {
				return err
			}
			names[id] = name
			count[name]++
			return nil
		})
	for id, name := range names {
		if count[name] > 1 {
			names[id] = name + " #" + strconv.FormatInt(id, 10)
		}
	}
	return names, err
}

// format prints an instant in local time with its offset, which keeps the
// repeated hour of a clock change apart.
func (q *Querier) format(ts int64) string {
	t := time.Unix(ts, 0).In(q.loc)
	if t.Second() == 0 {
		return t.Format("2006-01-02T15:04Z07:00")
	}
	return t.Format(time.RFC3339)
}

func (q *Querier) formatNull(ts sql.NullInt64) string {
	if !ts.Valid {
		return ""
	}
	return q.format(ts.Int64)
}

func (q *Querier) formatDay(t time.Time) string { return t.In(q.loc).Format(time.DateOnly) }

// parseTime reads a local date, a local time or RFC 3339. isDate reports a
// date without a time.
func (q *Querier) parseTime(s string) (t time.Time, isDate bool, err error) {
	if t, err := time.ParseInLocation(time.DateOnly, s, q.loc); err == nil {
		return t, true, nil
	}
	for _, layout := range []string{"2006-01-02T15:04", "2006-01-02T15:04:05", "2006-01-02T15:04Z07:00", time.RFC3339} {
		if t, err := time.ParseInLocation(layout, s, q.loc); err == nil {
			return t, false, nil
		}
	}
	return time.Time{}, false, fmt.Errorf("cannot read time %q, use 2026-01-31 or 2026-01-31T07:30", s)
}

// timespan returns [start, end). Without to it ends today, without from it
// covers defaultDays days. A date as to includes that day.
func (q *Querier) timespan(from, to string, defaultDays int) (start, end time.Time, err error) {
	end = localtime.DayStart(q.now(), q.loc, 1)
	if to != "" {
		var isDate bool
		if end, isDate, err = q.parseTime(to); err != nil {
			return start, end, err
		}
		if isDate {
			end = localtime.DayStart(end, q.loc, 1)
		}
	}
	start = localtime.DayStart(end.Add(-time.Second), q.loc, 1-defaultDays)
	if from != "" {
		if start, _, err = q.parseTime(from); err != nil {
			return start, end, err
		}
	}
	if !start.Before(end) {
		return start, end, errors.New("from must be before to")
	}
	return start, end, nil
}

// limitRows applies a default and the allowed range to a requested limit.
func limitRows(requested, fallback, most int) int {
	const least = 10
	if requested <= 0 {
		return fallback
	}
	return min(max(requested, least), most)
}

// round keeps two decimals.
func round(v float64) float64 { return math.Round(v*100) / 100 }

// scalars returns the simple fields of a stored payload.
func scalars(raw string) (Object, error) {
	p, err := health.ParsePayload(raw)
	return Object(p.Scalars()), err
}
