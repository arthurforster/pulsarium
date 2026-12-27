package health

import (
	"cmp"
	"slices"
	"strconv"
	"strings"
	"time"
)

const maxSleep = 2 * 24 * 60 * 60 // seconds, longer sessions are errors

// zeroIsMissing lists the sample fields in which 0 means "not measured".
var zeroIsMissing = map[string]bool{
	"bpm": true, "prev_bpm": true, "spo2": true, "stress": true, "vo2_max": true, "weight": true,
	// Type 0 is the normal case. Storing it would double the heart rate rows.
	"type": true,
}

// ParseSamples returns every numeric field of a record as a sample. The second
// result names the fields that cannot be stored as numbers. A record without
// any fields becomes the sample "key.event" with the value 1.
func ParseSamples(it Item, key string) (samples []Sample, unmapped []string, err error) {
	p, _, err := payloadOf(it)
	if err != nil {
		return nil, nil, err
	}
	start, end := p.Epoch("start_time"), p.Epoch("end_time")
	ts := cmp.Or(start, p.Epoch("time"), it.Time)
	if ts < minEpoch || ts >= maxEpoch {
		return nil, nil, ErrUnreadable
	}
	add := func(field string, v float64) {
		metric := key + "." + field
		if key == weightKey {
			metric = cmp.Or(bodyMetric(field), metric)
		}
		samples = append(samples, Sample{SourceID: it.SourceID, Metric: metric, Time: ts, Value: v})
	}
	if start != 0 && end >= start {
		add("duration_s", float64(end-start))
	}
	notMeasured := false
	for field, value := range p {
		switch field {
		case "time", "date_time", "start_time", "end_time", "timezone":
			continue
		}
		number := p.Number(field)
		switch {
		case value == nil:
		case number == nil:
			unmapped = append(unmapped, field)
		case *number == 0 && (zeroIsMissing[field] || key == weightKey && bodyMetric(field) != ""):
			notMeasured = true
		default:
			add(field, *number)
		}
	}
	if len(samples) == 0 && len(unmapped) == 0 && !notMeasured {
		add("event", 1)
	}
	return samples, unmapped, nil
}

// ParseSleep reads a night or nap. Days follow loc if the record has no zone.
func ParseSleep(it Item, loc *time.Location) (Sleep, error) {
	p, raw, err := payloadOf(it)
	if err != nil {
		return Sleep{}, err
	}
	start, end := p.Epoch("bedtime", "device_bedtime"), p.Epoch("wake_up_time", "device_wake_up_time")
	if start == 0 || end <= start || end-start > maxSleep {
		return Sleep{}, ErrUnreadable
	}
	s := Sleep{
		SourceID: it.SourceID, RecordTime: it.Time, Start: start, End: end,
		Day:          localDay(end, it, p, loc),
		Asleep:       p.Positive("duration"),
		Deep:         p.Number("sleep_deep_duration"),
		Light:        p.Number("sleep_light_duration"),
		REM:          p.Number("sleep_rem_duration"),
		Awake:        p.Number("sleep_awake_duration"),
		Score:        p.Positive("sleep_score"),
		Efficiency:   p.Positive("sleep_efficiency"),
		HeartRate:    p.Positive("avg_hr"),
		HeartRateMin: p.Positive("min_hr"),
		HeartRateMax: p.Positive("max_hr"),
		SpO2:         p.Positive("avg_spo2"),
		SpO2Min:      p.Positive("min_spo2"),
		Breath:       p.Positive("avg_breath"),
		HRV:          p.Positive("avg_hrv"),
		HRVMin:       p.Positive("min_hrv"),
		HRVMax:       p.Positive("max_hrv"),
		Raw:          raw,
	}
	if v := p.Number("is_nap"); v != nil {
		nap := *v != 0
		s.Nap = &nap
	}
	return s, nil
}

// DropOlderVersions keeps one of several overlapping nights of the same
// source: the one with the latest record time, then the longest one.
func DropOlderVersions(nights []Sleep) []Sleep {
	slices.SortStableFunc(nights, func(a, b Sleep) int {
		return cmp.Or(cmp.Compare(b.RecordTime, a.RecordTime), cmp.Compare(b.End-b.Start, a.End-a.Start))
	})
	var kept []Sleep
	for _, n := range nights {
		if !slices.ContainsFunc(kept, func(k Sleep) bool {
			return k.SourceID == n.SourceID && k.Start < n.End && n.Start < k.End
		}) {
			kept = append(kept, n)
		}
	}
	return kept
}

// ParseReport reads a daily summary. Its payload stays as it is.
func ParseReport(it Item, key string, loc *time.Location) (Report, error) {
	p, raw, err := payloadOf(it)
	if err != nil {
		return Report{}, err
	}
	if it.Time < minEpoch || it.Time >= maxEpoch {
		return Report{}, ErrUnreadable
	}
	return Report{SourceID: it.SourceID, Key: key, Day: localDay(it.Time, it, p, loc), Raw: raw}, nil
}

// ParseWorkout reads a workout summary. Its payload stays as it is.
func ParseWorkout(it Item, loc *time.Location) (Workout, error) {
	p, raw, err := payloadOf(it)
	if err != nil {
		return Workout{}, err
	}
	start, end := cmp.Or(p.Epoch("start_time"), it.Time), p.Epoch("end_time")
	if start < minEpoch || start >= maxEpoch {
		return Workout{}, ErrUnreadable
	}
	if end < start {
		end = 0
	}
	return Workout{
		SourceID: it.SourceID, Start: start, End: end,
		Type: strings.ToLower(cmp.Or(it.Key, it.Category, "unknown")),
		Day:  localDay(start, it, p, loc), Raw: raw,
	}, nil
}

// Stage is one phase of a night.
type Stage struct {
	Start, End int64 // Unix seconds
	Name       string
}

// Stages returns the phases in a sleep payload. The second result counts the
// phases that are unreadable.
func Stages(p Payload) (stages []Stage, unreadable int) {
	items, _ := p["items"].([]any)
	for _, i := range items {
		fields, _ := i.(map[string]any)
		s := Payload(fields)
		start, end, code := s.Epoch("start_time", "start"), s.Epoch("end_time", "end"), s.Number("state")
		name, _ := s["state"].(string) // Phones send names instead of codes.
		if code != nil {
			name = stageName(int(*code))
		}
		if start == 0 || end < start || name == "" {
			unreadable++
			continue
		}
		stages = append(stages, Stage{Start: start, End: end, Name: name})
	}
	return stages, unreadable
}

// stageName translates Xiaomi's codes. Unknown codes stay visible.
func stageName(code int) string {
	switch code {
	case 2:
		return "deep"
	case 3:
		return "light"
	case 4:
		return "rem"
	case 5:
		return "awake"
	}
	return "unknown_" + strconv.Itoa(code)
}
