package query

import (
	"context"
	"database/sql"
	"fmt"
)

// Status describes what data exists and what went wrong.
type Status struct {
	Person         string            `json:"person,omitempty"`
	People         []string          `json:"people,omitempty"`
	Login          string            `json:"cloud_login"`
	NextSync       string            `json:"next_scheduled_sync,omitempty"`
	Freshness      Freshness         `json:"data_status"`
	Loading        bool              `json:"older_data_still_loading,omitempty"`
	Sources        map[int64]string  `json:"sources"`
	MetricColumns  []string          `json:"metrics_columns"`
	Metrics        [][]string        `json:"metrics"`
	SleepSessions  int64             `json:"sleep_sessions"`
	Workouts       int64             `json:"workouts"`
	StreamProblems map[string]string `json:"stream_problems"`
	NotStored      []string          `json:"fields_not_stored"`
}

// Status returns the state of the database. The caller fills in the
// people, Login and NextSync.
func (q *Querier) Status(ctx context.Context) (*Status, error) {
	out := &Status{
		MetricColumns: []string{"metric", "stored_as", "first", "last"}, Metrics: [][]string{},
		StreamProblems: map[string]string{}, NotStored: []string{},
	}
	var err error
	if out.Sources, err = q.sources(ctx); err != nil {
		return nil, err
	}
	if err := q.listMetrics(ctx, out); err != nil {
		return nil, err
	}
	err = q.db.QueryRowContext(ctx, "SELECT (SELECT count(*) FROM sleep), (SELECT count(*) FROM workout), EXISTS(SELECT 1 FROM history WHERE NOT done)").
		Scan(&out.SleepSessions, &out.Workouts, &out.Loading)
	if err != nil {
		return nil, err
	}
	err = q.each(ctx, "SELECT name, coalesce(error,''), unreadable FROM stream WHERE error IS NOT NULL OR unreadable>0", nil,
		func(rows *sql.Rows) error {
			var name, problem string
			var unreadable int
			if err := rows.Scan(&name, &problem, &unreadable); err != nil {
				return err
			}
			if problem == "" {
				problem = fmt.Sprintf("%d unreadable records", unreadable)
			}
			out.StreamProblems[name] = problem
			return nil
		})
	if err != nil {
		return nil, err
	}
	err = q.each(ctx, "SELECT key||'.'||field FROM unmapped LIMIT 100", nil, func(rows *sql.Rows) error {
		var field string
		err := rows.Scan(&field)
		out.NotStored = append(out.NotStored, field)
		return err
	})
	if err != nil {
		return nil, err
	}
	out.Freshness, err = q.freshness(ctx, "SELECT max((SELECT max(ts) FROM sample WHERE metric=metric.id)) FROM metric")
	return out, err
}

func (q *Querier) listMetrics(ctx context.Context, out *Status) error {
	short := map[string]string{}
	for alias, stored := range aliases {
		short[stored] = alias
	}
	return q.each(ctx, `SELECT name, (SELECT min(ts) FROM sample WHERE metric=m.id), (SELECT max(ts) FROM sample WHERE metric=m.id)
		FROM metric m ORDER BY name`, nil, func(rows *sql.Rows) error {
		var stored string
		var first, last sql.NullInt64
		if err := rows.Scan(&stored, &first, &last); err != nil {
			return err
		}
		if !first.Valid {
			return nil
		}
		name, ok := short[stored]
		if !ok {
			name = stored
		}
		out.Metrics = append(out.Metrics, []string{name, stored, q.formatNull(first), q.formatNull(last)})
		return nil
	})
}
