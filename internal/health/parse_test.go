package health_test

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/arthurforster/pulsarium/internal/health"
)

const noon = 1766660400 // 2025-12-25 12:00 in Berlin

func item(t *testing.T, value any) health.Item {
	t.Helper()
	b, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return health.Item{SourceID: "band", Time: noon, Value: b}
}

func TestParseSamples(t *testing.T) {
	type values = map[string]float64
	for _, tt := range []struct {
		name         string
		value        any
		want         values
		wantTime     int64
		wantUnmapped []string
	}{
		{"object", map[string]any{"bpm": 70, "type": 0}, values{"k.bpm": 70}, noon, nil},
		{"JSON in a string", `{"bpm":70}`, values{"k.bpm": 70}, noon, nil},
		{"number in a string", map[string]any{"bpm": "70"}, values{"k.bpm": 70}, noon, nil},
		{"other type is kept", map[string]any{"bpm": 70, "type": 2}, values{"k.bpm": 70, "k.type": 2}, noon, nil},
		{"0 is not a heart rate", map[string]any{"bpm": 0}, values{}, noon, nil},
		{"0 steps are a value", map[string]any{"steps": 0}, values{"k.steps": 0}, noon, nil},
		{"own time wins", map[string]any{"bpm": 70, "time": noon + 5}, values{"k.bpm": 70}, noon + 5, nil},
		{"interval", map[string]any{"start_time": noon - 60, "end_time": noon}, values{"k.duration_s": 60}, noon - 60, nil},
		{"event without fields", map[string]any{"time": noon}, values{"k.event": 1}, noon, nil},
		{"list cannot be stored", map[string]any{"bpm": 70, "list": []int{1}}, values{"k.bpm": 70}, noon, []string{"list"}},
		{"null is absent", map[string]any{"bpm": 70, "x": nil}, values{"k.bpm": 70}, noon, nil},
	} {
		t.Run(tt.name, func(t *testing.T) {
			samples, unmapped, err := health.ParseSamples(item(t, tt.value), "k")
			if err != nil {
				t.Fatal(err)
			}
			if len(samples) != len(tt.want) {
				t.Errorf("samples = %v, want %v", samples, tt.want)
			}
			for _, s := range samples {
				if v, ok := tt.want[s.Metric]; !ok || v != s.Value || s.Time != tt.wantTime || s.SourceID != "band" {
					t.Errorf("sample = %+v, want %v at %d", s, tt.want, tt.wantTime)
				}
			}
			if !slices.Equal(unmapped, tt.wantUnmapped) {
				t.Errorf("unmapped = %v, want %v", unmapped, tt.wantUnmapped)
			}
		})
	}
}

// Scales have the same names for their values in Mi Fitness as elsewhere.
func TestWeightNames(t *testing.T) {
	samples, _, err := health.ParseSamples(item(t, map[string]any{"weight": 70, "body_fat_rate": 18, "bpm": 0, "moisture_rate": 0, "whr": 1.1}), "weight")
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, s := range samples {
		names = append(names, s.Metric)
	}
	slices.Sort(names)
	if want := []string{health.BodyFat, health.Weight, "weight.whr"}; !slices.Equal(names, want) {
		t.Errorf("metrics = %v, want %v", names, want)
	}
}

func TestParseWeighingUnreadable(t *testing.T) {
	for name, value := range map[string]any{
		"no weight":   map[string]any{"bfp": 18},
		"0 kg":        map[string]any{"weight": "0"},
		"damaged":     "{",
		"damaged fat": map[string]any{"weight": 70, "bodyResData": "{"},
	} {
		if _, err := health.ParseWeighing(item(t, value)); !errors.Is(err, health.ErrUnreadable) {
			t.Errorf("%s: err = %v", name, err)
		}
	}
}

func TestParseSleep(t *testing.T) {
	quarters := 4 // UTC+1
	midnight := int64(1766617200)
	s, err := health.ParseSleep(item(t, map[string]any{
		"bedtime": midnight - 1200, "wake_up_time": midnight + 60, "timezone": quarters, "duration": 21,
		"sleep_rem_duration": 0, "avg_spo2": 0, "avg_hrv": 45, "is_nap": false,
	}), time.UTC)
	if err != nil {
		t.Fatal(err)
	}
	if s.Day != "2025-12-25" {
		t.Errorf("Day = %s, want the day of waking up, 2025-12-25", s.Day)
	}
	if s.REM == nil || *s.REM != 0 {
		t.Errorf("REM = %v, want a real 0", s.REM)
	}
	if s.SpO2 != nil || s.Deep != nil {
		t.Errorf("SpO2, Deep = %v, %v, want nil for missing values", s.SpO2, s.Deep)
	}
	if s.HRV == nil || *s.HRV != 45 || s.Nap == nil || *s.Nap {
		t.Errorf("HRV, Nap = %v, %v, want 45, false", s.HRV, s.Nap)
	}
}

func TestLocalDayPrefersRecordOffset(t *testing.T) {
	it := item(t, map[string]any{"sleep_score": 80})
	offset := 14 * 3600
	it.ZoneOffset = &offset
	r, err := health.ParseReport(it, "sleep", time.UTC)
	if err != nil || r.Day != "2025-12-26" {
		t.Errorf("Day = %q, %v, want 2025-12-26 in UTC+14", r.Day, err)
	}
}

func TestDropOlderVersions(t *testing.T) {
	old := health.Sleep{SourceID: "band", RecordTime: 1, Start: 100, End: 900}
	corrected := health.Sleep{SourceID: "band", RecordTime: 2, Start: 200, End: 800}
	other := health.Sleep{SourceID: "phone", RecordTime: 1, Start: 100, End: 900}
	nap := health.Sleep{SourceID: "band", RecordTime: 3, Start: 900, End: 950}
	got := health.DropOlderVersions([]health.Sleep{old, corrected, other, nap})
	if len(got) != 3 || slices.Contains(got, old) {
		t.Errorf("DropOlderVersions() = %v, want all but the old version", got)
	}
}

func TestParseWorkout(t *testing.T) {
	it := item(t, map[string]any{"start_time": noon, "end_time": noon + 60})
	it.Category = "Running"
	w, err := health.ParseWorkout(it, time.UTC)
	if err != nil || w.Type != "running" || w.End != noon+60 || w.Day != "2025-12-25" {
		t.Errorf("ParseWorkout() = %+v, %v", w, err)
	}
	w, err = health.ParseWorkout(item(t, map[string]any{"end_time": noon - 60}), time.UTC)
	if err != nil || w.End != 0 || w.Type != "unknown" {
		t.Errorf("ParseWorkout() = %+v, %v, want an unknown end and type", w, err)
	}
}

func TestStages(t *testing.T) {
	p, err := health.ParsePayload(`{"items":[
		{"start_time":1766660400,"end_time":1766660460,"state":2},{"start":1766660460,"end":1766660520,"state":3},
		{"start_time":1766660520,"end_time":1766660580,"state":4},{"start_time":1766660580,"end_time":1766660640,"state":5},
		{"start_time":1766660640,"end_time":1766660700,"state":9},{"state":2},7,
		{"start_time":1766660700,"end_time":1766660760,"state":"asleep"}]}`)
	if err != nil {
		t.Fatal(err)
	}
	stages, unreadable := health.Stages(p)
	var names []string
	for _, s := range stages {
		names = append(names, s.Name)
	}
	if got, want := strings.Join(names, " "), "deep light rem awake unknown_9 asleep"; got != want {
		t.Errorf("stages = %q, want %q", got, want)
	}
	if unreadable != 2 {
		t.Errorf("unreadable = %d, want 2", unreadable)
	}
}

// parseAll runs every parser on a value.
func parseAll(value []byte) []error {
	it := health.Item{SourceID: "band", Time: noon, Value: value}
	_, _, err1 := health.ParseSamples(it, "k")
	_, err2 := health.ParseSleep(it, time.UTC)
	_, err3 := health.ParseReport(it, "k", time.UTC)
	_, err4 := health.ParseWorkout(it, time.UTC)
	return []error{err1, err2, err3, err4}
}

func TestUnreadable(t *testing.T) {
	for _, value := range []string{``, `null`, `7`, `[]`, `"x"`, `"`, `"null"`} {
		for i, err := range parseAll([]byte(value)) {
			if !errors.Is(err, health.ErrUnreadable) {
				t.Errorf("parser %d on %q = %v, want %v", i, value, err, health.ErrUnreadable)
			}
		}
	}
	for _, value := range []string{
		`{}`, `{"bedtime":1766660400}`, `{"bedtime":1766660400,"wake_up_time":1766660300}`,
		`{"bedtime":1766660400,"wake_up_time":1767660400}`,
	} {
		if _, err := health.ParseSleep(health.Item{Value: []byte(value)}, time.UTC); !errors.Is(err, health.ErrUnreadable) {
			t.Errorf("ParseSleep(%s) = %v, want %v", value, err, health.ErrUnreadable)
		}
	}
}

func FuzzParse(f *testing.F) {
	for _, s := range []string{
		`{"bpm":70,"time":1766660400}`, `"{\"steps\":1}"`, `{"bedtime":1766660400,"wake_up_time":1766670400,"items":[{"state":2}]}`,
		`{"timezone":1e300}`, `{"bpm":"NaN"}`, `null`,
	} {
		f.Add([]byte(s))
	}
	f.Fuzz(func(_ *testing.T, value []byte) {
		parseAll(value) // It must not panic.
		if p, err := health.ParsePayload(string(value)); err == nil {
			health.Stages(p)
		}
	})
}
