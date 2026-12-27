package query

import (
	"context"
	"database/sql"
	"strings"
	"time"

	"github.com/arthurforster/pulsarium/internal/health"
)

const (
	defaultEntries = 31
	maxEntries     = 400
)

// ListInput selects days.
type ListInput struct {
	From    string `json:"from,omitempty" jsonschema:"first day, 2026-01-31; default: 31 days, for daily_overview 7"`
	To      string `json:"to,omitempty" jsonschema:"last day, included; default: today"`
	Details bool   `json:"details,omitempty" jsonschema:"include all details"`
	Limit   int    `json:"limit,omitempty" jsonschema:"most entries to return, newest first, 10 to 400 (daily_overview: 100); default: 31"`
}

// List holds entries, newest first.
type List struct {
	From      string    `json:"from"`
	To        string    `json:"to"`
	Items     []Object  `json:"items"`
	Truncated bool      `json:"truncated,omitempty"` // older entries exist
	Notes     []Object  `json:"notes,omitempty"`     // of the user and of earlier analyses
	Note      string    `json:"note"`
	Freshness Freshness `json:"data_status"`
}

// newList returns an empty list for the selected days, by default the last ones.
func (q *Querier) newList(in ListInput, days int, note string) (*List, error) {
	from, to, err := q.timespan(in.From, in.To, days)
	if err != nil {
		return nil, err
	}
	return &List{From: q.formatDay(from), To: q.formatDay(to.Add(-time.Second)), Items: []Object{}, Note: note}, nil
}

// finish cuts the list to limit entries and adds what every answer has.
func (q *Querier) finish(ctx context.Context, l *List, limit int, newestSQL string) (*List, error) {
	if len(l.Items) > limit {
		l.Items, l.Truncated = l.Items[:limit], true
	}
	if len(l.Items) == 0 {
		l.Note = "No data in this timespan."
	}
	var err error
	l.Freshness, err = q.freshness(ctx, newestSQL)
	return l, err
}

// The daily report has a source of its own, because it combines all devices. Its
// score belongs to the longest session of the day.
// Phones and other accounts have no part in it.
const selectSleep = `
WITH origin(src, account) AS MATERIALIZED (
  SELECT id, CASE WHEN sid LIKE 'phone:%' THEN 'phone' WHEN sid LIKE 'account:%' THEN substr(sid,1,17) ELSE '' END FROM source)
SELECT start, end, day, src, nap, raw, asleep_min, deep_min, light_min, rem_min, awake_min, score, efficiency,
  hr_avg, hr_min, hr_max, spo2_avg, spo2_min, breath_avg, hrv_avg, hrv_min, hrv_max,
  (SELECT CAST(nullif(json_extract(d.raw,'$.sleep_score'),0) AS REAL) FROM daily d
   WHERE d.key='sleep' AND d.day=sleep.day
     AND (SELECT account FROM origin WHERE src=d.src)=(SELECT account FROM origin WHERE src=sleep.src)
     AND NOT EXISTS (SELECT 1 FROM sleep longer WHERE longer.day=sleep.day AND longer.end-longer.start>sleep.end-sleep.start
       AND (SELECT account FROM origin WHERE src=longer.src)=(SELECT account FROM origin WHERE src=sleep.src))
   ORDER BY d.src<>sleep.src LIMIT 1)
FROM sleep WHERE day>=? AND day<=? ORDER BY day DESC, start DESC LIMIT ?`

// sleepValues names the numeric columns of selectSleep in their order.
var sleepValues = [...]string{"asleep_min", "deep_min", "light_min", "rem_min", "awake_min", "score", "efficiency",
	"hr_avg", "hr_min", "hr_max", "spo2_avg", "spo2_min", "breath_avg", "hrv_avg", "hrv_min", "hrv_max"}

// Sleep returns nights and naps. The day of a night is the day of waking up.
func (q *Querier) Sleep(ctx context.Context, in ListInput) (*List, error) {
	list, err := q.newList(in, defaultEntries, "day is the day of waking up. Absent fields were not measured or not delivered.")
	if err != nil {
		return nil, err
	}
	names, err := q.sources(ctx)
	if err != nil {
		return nil, err
	}
	limit := limitRows(in.Limit, defaultEntries, maxEntries)
	err = q.each(ctx, selectSleep, []any{list.From, list.To, limit + 1}, func(rows *sql.Rows) error {
		night, err := q.scanNight(rows, names, in.Details)
		list.Items = append(list.Items, night)
		return err
	})
	if err != nil {
		return nil, err
	}
	return q.finish(ctx, list, limit, newestSleep)
}

func (q *Querier) scanNight(rows *sql.Rows, names map[int64]string, details bool) (Object, error) {
	var (
		start, end, src int64
		day, raw        string
		nap             sql.NullBool
		values          [len(sleepValues)]sql.NullFloat64
		reported        sql.NullFloat64
	)
	dest := []any{&start, &end, &day, &src, &nap, &raw}
	for i := range values {
		dest = append(dest, &values[i])
	}
	if err := rows.Scan(append(dest, &reported)...); err != nil {
		return nil, err
	}
	night := Object{"day": day, "start": q.format(start), "end": q.format(end), "source": names[src]}
	if nap.Valid {
		night["nap"] = nap.Bool
	}
	for i, name := range sleepValues {
		if values[i].Valid {
			night[name] = round(values[i].Float64)
		}
	}
	// The score of a night can be missing there but present in the daily report.
	if _, ok := night["score"]; !ok && reported.Valid && !nap.Bool {
		night["score"], night["score_from"] = reported.Float64, "daily_report"
	}
	if !details {
		return night, nil
	}

	payload, err := health.ParsePayload(raw)
	if err != nil {
		return nil, err
	}
	stages, unreadable := health.Stages(payload)
	table := make([][]any, 0, len(stages))
	for _, s := range stages {
		table = append(table, []any{q.format(s.Start), s.Name, round(float64(s.End-s.Start) / 60)})
	}
	night["stages"], night["stages_columns"] = table, []string{"start", "stage", "minutes"}
	if unreadable > 0 {
		night["unreadable_stages"] = unreadable
	}
	night["raw_fields"] = payload.Scalars()
	return night, nil
}

// workoutFields are the fields that are shown without details.
var workoutFields = []string{"duration", "distance", "calories", "steps", "avg_hrm", "max_hrm", "min_hrm", "avg_pace",
	"elevation_gained", "avg_power_watts",
	"train_effect", "anaerobic_train_effect", "train_load", "recover_time", "vo2_max"}

// Workouts returns workout summaries.
func (q *Querier) Workouts(ctx context.Context, in ListInput) (*List, error) {
	list, err := q.newList(in, defaultEntries, "duration and recover_time in seconds, distance in meters, pace in seconds per km, elevation_gained in meters, power in watts.")
	if err != nil {
		return nil, err
	}
	names, err := q.sources(ctx)
	if err != nil {
		return nil, err
	}
	from, to, err := q.timespan(list.From, list.To, defaultEntries)
	if err != nil {
		return nil, err
	}
	limit := limitRows(in.Limit, defaultEntries, maxEntries)
	// The day can follow another zone than the start, so the index search on
	// start is one day wider.
	const slack = 24 * time.Hour
	err = q.each(ctx, `SELECT start, end, src, type, day, raw FROM workout
		WHERE start>=? AND start<? AND day>=? AND day<=? ORDER BY start DESC LIMIT ?`,
		[]any{from.Add(-slack).Unix(), to.Add(slack).Unix(), list.From, list.To, limit + 1},
		func(rows *sql.Rows) error {
			workout, err := q.scanWorkout(rows, names, in.Details)
			list.Items = append(list.Items, workout)
			return err
		})
	if err != nil {
		return nil, err
	}
	return q.finish(ctx, list, limit, newestWorkout)
}

func (q *Querier) scanWorkout(rows *sql.Rows, names map[int64]string, details bool) (Object, error) {
	var (
		start, src    int64
		end           sql.NullInt64
		typ, day, raw string
	)
	if err := rows.Scan(&start, &end, &src, &typ, &day, &raw); err != nil {
		return nil, err
	}
	workout := Object{"day": day, "type": typ, "start": q.format(start), "source": names[src]}
	if end.Valid {
		workout["end"] = q.formatNull(end)
	}
	fields, err := scalars(raw)
	if err != nil {
		return nil, err
	}
	if details {
		workout["raw_fields"] = fields
		return workout, nil
	}
	for _, name := range workoutFields {
		v, ok := fields[name]
		notMeasured := v == 0.0 && (strings.HasSuffix(name, "_hrm") || name == "vo2_max")
		if ok && !notMeasured {
			workout[name] = v
		}
	}
	return workout, nil
}
