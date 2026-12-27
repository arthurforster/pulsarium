package query

import (
	"context"
	"database/sql"
	"fmt"
	"maps"
	"math"
	"slices"
	"time"

	"github.com/arthurforster/pulsarium/internal/localtime"
)

const (
	defaultSummaryDays = 7
	maxSummaryDays     = 90
	minBaseline        = 28 // days before the period that show what is usual
	minUsualDays       = 14 // fewer days say nothing about what is usual
	maxUnusual         = 5  // per metric
	unusualDeviations  = 2.5
)

// SummaryInput selects a period.
type SummaryInput struct {
	Days int    `json:"days,omitempty" jsonschema:"length of the period, 1 to 90; default: 7"`
	To   string `json:"to,omitempty" jsonschema:"last day, included; default: today"`
}

// Summary compares a period with the time before it.
type Summary struct {
	From      string    `json:"from"`
	To        string    `json:"to"`
	Columns   []string  `json:"columns"`
	Metrics   [][]any   `json:"metrics"`
	Notes     []Object  `json:"notes,omitempty"`
	Note      string    `json:"note"`
	Freshness Freshness `json:"data_status"`
}

// daily holds one value per day, by the number of the day.
type daily map[int]float64

// Summary describes a period in a few lines. The values of a metric come from
// the source with the most days in the period, so that no device counts twice.
func (q *Querier) Summary(ctx context.Context, in SummaryInput) (*Summary, error) {
	if in.Days < 0 || in.Days > maxSummaryDays {
		return nil, fmt.Errorf("days must be between 1 and %d", maxSummaryDays)
	}
	if in.Days == 0 {
		in.Days = defaultSummaryDays
	}
	_, end, err := q.timespan("", in.To, 1)
	if err != nil {
		return nil, err
	}
	baseline := max(in.Days, minBaseline)
	last := end.Add(-time.Second)
	start := localtime.DayStart(last, q.loc, 1-in.Days)
	first := localtime.DayStart(last, q.loc, 1-in.Days-baseline)
	out := &Summary{
		From: q.formatDay(start), To: q.formatDay(last), Metrics: [][]any{},
		Columns: []string{"metric", "source", "days", "avg", "avg_before", "usual", "unusual_days"},
		Note: fmt.Sprintf("Averages of the daily values. avg_before: the same number of days before. usual: the %d days before. "+
			"unusual_days are far from usual. null: too little data. Today is left out of daily totals.", baseline),
	}
	names, err := q.sources(ctx)
	if err != nil {
		return nil, err
	}
	add := func(name string, bySource map[int64]daily) {
		if src, values, ok := mostDays(bySource, baseline); ok {
			if row := q.compare(values, first, baseline, in.Days); row != nil {
				out.Metrics = append(out.Metrics, append([]any{name, names[src]}, row...))
			}
		}
	}
	for _, name := range overviewMetrics {
		m, err := q.metric(ctx, name)
		if err != nil {
			return nil, err
		}
		until := end
		if today := localtime.DayStart(q.now(), q.loc, 0); m.additive && until.After(today) {
			until = today
		}
		values, err := q.byDay(ctx, m, first, until)
		if err != nil {
			return nil, err
		}
		bySource := map[int64]daily{}
		for b, a := range values {
			v := a.sum
			if !m.additive {
				v /= float64(a.n)
			}
			put(bySource, b.src, q.dayNumber(first, q.formatDay(time.Unix(b.start, 0))), v)
		}
		add(name, bySource)
	}
	if err := q.summarizeSleep(ctx, first, last, add); err != nil {
		return nil, err
	}
	if out.Notes, err = q.notesFor(ctx, out.From, out.To); err != nil {
		return nil, err
	}
	out.Freshness, err = q.freshness(ctx, newestOfAll)
	return out, err
}

// summarizeSleep adds the values of the longest session of each day.
func (q *Querier) summarizeSleep(ctx context.Context, first, last time.Time, add func(string, map[int64]daily)) error {
	fields := []string{"sleep_min", "deep_sleep_min", "rem_sleep_min"}
	values := make([]map[int64]daily, len(fields))
	for i := range values {
		values[i] = map[int64]daily{}
	}
	err := q.each(ctx, `SELECT day, src, asleep_min, deep_min, rem_min, max(end-start) FROM sleep
		WHERE day>=? AND day<=? AND nap IS NOT 1 GROUP BY day, src`, []any{q.formatDay(first), q.formatDay(last)}, func(rows *sql.Rows) error {
		var day string
		var src, length int64
		var v [3]sql.NullFloat64
		if err := rows.Scan(&day, &src, &v[0], &v[1], &v[2], &length); err != nil {
			return err
		}
		for i := range v {
			if v[i].Valid {
				put(values[i], src, q.dayNumber(first, day), v[i].Float64)
			}
		}
		return nil
	})
	for i, name := range fields {
		add(name, values[i])
	}
	return err
}

func put(bySource map[int64]daily, src int64, day int, v float64) {
	if bySource[src] == nil {
		bySource[src] = daily{}
	}
	bySource[src][day] = v
}

// mostDays returns the source with the most days in the period, which starts at
// the day start. The time before only decides between equals.
func mostDays(bySource map[int64]daily, start int) (src int64, values daily, ok bool) {
	most := 0
	for _, id := range slices.Sorted(maps.Keys(bySource)) {
		days := 0
		for day := range bySource[id] {
			if day >= start {
				days++
			}
		}
		if days > most || days == most && len(bySource[id]) > len(values) {
			src, values, ok, most = id, bySource[id], true, days
		}
	}
	return src, values, ok
}

// compare returns the columns from "days" on, or nil without data in the period.
// The period starts baseline days after first.
func (q *Querier) compare(values daily, first time.Time, baseline, days int) []any {
	period := pick(values, baseline, baseline+days)
	if len(period) == 0 {
		return nil
	}
	before, usual := pick(values, baseline-days, baseline), pick(values, 0, baseline)
	row := []any{len(period), round(mean(period)), nil, nil, nil}
	if len(before) > 0 {
		row[2] = round(mean(before))
	}
	if len(usual) < minUsualDays {
		return row
	}
	center, spread := mean(usual), deviation(usual)
	row[3] = round(center)
	var unusual []int
	for day := baseline; day < baseline+days; day++ {
		if v, ok := values[day]; ok && math.Abs(v-center) > unusualDeviations*spread {
			unusual = append(unusual, day)
		}
	}
	slices.SortStableFunc(unusual, func(a, b int) int {
		return int(math.Copysign(1, math.Abs(values[b]-center)-math.Abs(values[a]-center)))
	})
	if len(unusual) > 0 && spread > 0 {
		found := map[string]float64{}
		for _, day := range unusual[:min(len(unusual), maxUnusual)] {
			found[q.formatDay(localtime.DayStart(first, q.loc, day))] = round(values[day])
		}
		row[4] = found
	}
	return row
}

// dayNumber counts the days since first.
func (q *Querier) dayNumber(first time.Time, day string) int {
	a, _ := time.Parse(time.DateOnly, q.formatDay(first))
	b, _ := time.Parse(time.DateOnly, day) // The store only has valid days.
	return int(b.Sub(a) / (24 * time.Hour))
}

func pick(values daily, from, to int) (picked []float64) {
	for day := from; day < to; day++ {
		if v, ok := values[day]; ok {
			picked = append(picked, v)
		}
	}
	return picked
}

func mean(values []float64) float64 {
	sum := 0.0
	for _, v := range values {
		sum += v
	}
	return sum / float64(len(values))
}

func deviation(values []float64) float64 {
	center, sum := mean(values), 0.0
	for _, v := range values {
		sum += (v - center) * (v - center)
	}
	return math.Sqrt(sum / float64(len(values)))
}
