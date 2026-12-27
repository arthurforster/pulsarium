package query_test

import (
	"encoding/json"
	"fmt"
	"maps"
	"strings"
	"testing"
	"time"

	"github.com/arthurforster/pulsarium/internal/health"
	"github.com/arthurforster/pulsarium/internal/localtime"
	"github.com/arthurforster/pulsarium/internal/query"
	"github.com/arthurforster/pulsarium/internal/store"
)

// harness fills a database directly, without a sync.
type harness struct {
	*testing.T
	*query.Querier
	store *store.Store
	batch *store.Batch
	loc   *time.Location
	now   time.Time
}

// The cloud can have a night before it has the other values of that day.
func TestNewestData(t *testing.T) {
	h := newHarness(t, "2026-12-27T09:00")
	newest := func(want string) {
		t.Helper()
		h.must(h.batch.Commit())
		status, err := h.Status(t.Context())
		h.must(err)
		overview, err := h.Overview(t.Context(), query.ListInput{})
		h.must(err)
		summary, err := h.Summary(t.Context(), query.SummaryInput{})
		h.must(err)
		for name, got := range map[string]query.Freshness{"status": status.Freshness, "overview": overview.Freshness, "summary": summary.Freshness} {
			if got.NewestData != want {
				t.Errorf("newest data of %s = %q, want %q", name, got.NewestData, want)
			}
		}
	}
	newest("")
	h.night("2026-12-25T22:00", "2026-12-26T08:06", nil)
	h.night("2026-12-26T22:41", "2026-12-27T07:51", nil)
	newest("2026-12-27T07:51+01:00")
	h.sample("band", "heart_rate.bpm", h.at("2026-12-25T10:30"), 70)
	newest("2026-12-27T07:51+01:00")
	h.must(h.batch.PutWorkout(t.Context(), health.Workout{SourceID: "band", Type: "running", Day: "2026-12-27",
		Start: h.at("2026-12-27T08:00").Unix(), End: h.at("2026-12-27T08:30").Unix(), Raw: "{}"}))
	newest("2026-12-27T08:30+01:00")
	h.sample("band", "heart_rate.bpm", h.at("2026-12-27T08:50"), 70)
	newest("2026-12-27T08:50+01:00")
}

func newHarness(t *testing.T, now string) *harness {
	t.Helper()
	loc, err := time.LoadLocation("Europe/Berlin")
	if err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(t.Context(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	h := &harness{T: t, store: st, batch: st.NewBatch(""), loc: loc}
	h.now = h.at(now)
	h.Querier = query.New(st.Reader(), loc, func() time.Time { return h.now })
	h.must(h.batch.PutSource(t.Context(), "band", "Band", "m1"))
	h.must(h.batch.PutSource(t.Context(), "phone", "Phone", "m2"))
	return h
}

func (h *harness) must(err error) {
	h.Helper()
	if err != nil {
		h.Fatal(err)
	}
}

func (h *harness) at(s string) time.Time {
	h.Helper()
	t, err := time.ParseInLocation("2006-01-02T15:04", s, h.loc)
	h.must(err)
	return t
}

func (h *harness) sample(source, metric string, at time.Time, value float64) {
	h.Helper()
	h.must(h.batch.PutSample(h.Context(), health.Sample{SourceID: source, Metric: metric, Time: at.Unix(), Value: value}))
}

func (h *harness) record(at string, value map[string]any) health.Item {
	h.Helper()
	b, err := json.Marshal(value)
	h.must(err)
	return health.Item{SourceID: "band", Time: h.at(at).Unix(), Value: b}
}

func (h *harness) night(start, end string, extra map[string]any) {
	h.Helper()
	v := map[string]any{"bedtime": h.at(start).Unix(), "wake_up_time": h.at(end).Unix(), "duration": 400}
	maps.Copy(v, extra)
	s, err := health.ParseSleep(h.record(end, v), h.loc)
	h.must(err)
	h.must(h.batch.PutSleep(h.Context(), s))
}

func (h *harness) timeseries(in query.TimeseriesInput) *query.Timeseries {
	h.Helper()
	h.must(h.batch.Commit())
	out, err := h.Timeseries(h.Context(), in)
	h.must(err)
	return out
}

func wantJSON(t *testing.T, got any, want string) {
	t.Helper()
	b, err := json.Marshal(got)
	if err != nil {
		t.Fatal(err)
	}
	if string(b) != want {
		t.Errorf("got  %s\nwant %s", b, want)
	}
}

func TestClockChangeDays(t *testing.T) {
	for _, tt := range []struct {
		day   string
		hours int
	}{{"2026-03-29", 23}, {"2026-10-25", 25}, {"2026-06-01", 24}} {
		t.Run(tt.day, func(t *testing.T) {
			h := newHarness(t, tt.day+"T12:00")
			first := localtime.DayStart(h.now, h.loc, -1)
			for i := range 73 {
				h.sample("band", "heart_rate.bpm", first.Add(time.Duration(i)*time.Hour), float64(60+i))
			}
			day := h.timeseries(query.TimeseriesInput{Metric: "heart_rate", From: tt.day, To: tt.day})
			if len(day.Rows) != 1 || day.Rows[0][0] != tt.day || day.Rows[0][4] != int64(tt.hours) {
				t.Errorf("day = %v, want %s with %d values", day.Rows, tt.day, tt.hours)
			}
			// 02:00 occurs twice in October.
			hours := h.timeseries(query.TimeseriesInput{Metric: "heart_rate", From: tt.day, To: tt.day, Resolution: "hour"})
			if len(hours.Rows) != tt.hours {
				t.Errorf("hours = %d, want %d", len(hours.Rows), tt.hours)
			}
		})
	}
}

func TestResolutions(t *testing.T) {
	h := newHarness(t, "2026-12-25T09:00")
	for _, v := range []struct {
		at  string
		bpm float64
	}{{"2026-11-30T23:59", 50}, {"2026-12-24T08:01", 60}, {"2026-12-24T08:09", 70}, {"2026-12-25T08:16", 80}} {
		h.sample("band", "heart_rate.bpm", h.at(v.at), v.bpm)
	}
	for _, tt := range []struct{ resolution, want string }{
		{"raw", `[["2026-11-30T23:59+01:00",50],["2026-12-24T08:01+01:00",60],["2026-12-24T08:09+01:00",70],["2026-12-25T08:16+01:00",80]]`},
		{"5min", `[["2026-11-30T23:55+01:00",50,50,50,1],["2026-12-24T08:00+01:00",60,60,60,1],["2026-12-24T08:05+01:00",70,70,70,1],["2026-12-25T08:15+01:00",80,80,80,1]]`},
		{"15min", `[["2026-11-30T23:45+01:00",50,50,50,1],["2026-12-24T08:00+01:00",65,60,70,2],["2026-12-25T08:15+01:00",80,80,80,1]]`},
		{"day", `[["2026-11-30",50,50,50,1],["2026-12-24",65,60,70,2],["2026-12-25",80,80,80,1]]`},
		{"week", `[["2026-11-30",50,50,50,1],["2026-12-21",70,60,80,3]]`},
		{"month", `[["2026-11-01",50,50,50,1],["2026-12-01",70,60,80,3]]`},
	} {
		t.Run(tt.resolution, func(t *testing.T) {
			out := h.timeseries(query.TimeseriesInput{Metric: "heart_rate", From: "2026-11-01", Resolution: tt.resolution})
			wantJSON(t, out.Rows, tt.want)
		})
	}
}

func TestSourcesStayApart(t *testing.T) {
	h := newHarness(t, "2026-12-25T09:00")
	for _, source := range []string{"band", "phone"} {
		h.sample(source, "steps.steps", h.at("2026-12-25T08:00"), 100)
	}
	out := h.timeseries(query.TimeseriesInput{Metric: "steps", From: "2026-12-25"})
	wantJSON(t, out.Columns, `["day","source","sum","n"]`)
	wantJSON(t, out.Rows, `[["2026-12-25",1,100,1],["2026-12-25",2,100,1]]`)
	wantJSON(t, out.Sources, `{"1":"Band","2":"Phone"}`)
	if out.Note == "" {
		t.Error("no warning about counting twice")
	}
}

func TestSameNamesAreNumbered(t *testing.T) {
	h := newHarness(t, "2026-12-25T09:00")
	h.must(h.batch.PutSource(t.Context(), "band2", "Band", "m1"))
	h.must(h.batch.Commit())
	out, err := h.Status(t.Context())
	h.must(err)
	wantJSON(t, out.Sources, `{"1":"Band #1","2":"Phone","3":"Band #3"}`)
}

func TestPages(t *testing.T) {
	h := newHarness(t, "2026-12-25T09:00")
	for i := range 50 {
		at := h.at("2026-12-25T02:00").Add(time.Duration(i) * time.Minute)
		h.sample("band", "heart_rate.bpm", at, 60)
		h.sample("phone", "heart_rate.bpm", at, 61)
	}
	rows, pages := 0, 0
	for from := "2026-12-25"; from != "" && pages < 20; pages++ {
		out := h.timeseries(query.TimeseriesInput{Metric: "heart_rate", From: from, Resolution: "raw", Limit: 15})
		rows, from = rows+len(out.Rows), out.NextFrom
	}
	if rows != 100 || pages != 8 { // 14 rows each: the two sources stay together
		t.Errorf("rows, pages = %d, %d, want 100, 8", rows, pages)
	}
}

func TestInvalidInput(t *testing.T) {
	h := newHarness(t, "2026-12-25T09:00")
	for _, in := range []query.TimeseriesInput{
		{Metric: "nonsense"},
		{Metric: "heart_rate", Resolution: "decade"},
		{Metric: "heart_rate", From: "yesterday"},
		{Metric: "heart_rate", To: "25.12.2026"},
		{Metric: "heart_rate", From: "2026-12-25", To: "2026-12-24"},
	} {
		if _, err := h.Timeseries(t.Context(), in); err == nil {
			t.Errorf("Timeseries(%+v) = nil, want an error", in)
		}
	}
}

func TestSleepAcrossMidnight(t *testing.T) {
	h := newHarness(t, "2026-12-25T09:00")
	h.night("2026-12-23T23:40", "2026-12-24T07:10", map[string]any{"avg_hrv": 41, "avg_spo2": 0, "is_nap": false, "items": []any{
		map[string]any{"start_time": h.at("2026-12-23T23:40").Unix(), "end_time": h.at("2026-12-24T00:20").Unix(), "state": 3},
		map[string]any{"start_time": h.at("2026-12-24T00:20").Unix(), "end_time": h.at("2026-12-24T01:00").Unix(), "state": 9},
		map[string]any{"state": 2},
	}})
	h.night("2026-12-25T00:30", "2026-12-25T08:00", nil)
	r, err := health.ParseReport(h.record("2026-12-24T00:00", map[string]any{"sleep_score": 86}), "sleep", h.loc)
	h.must(err)
	h.must(h.batch.PutReport(t.Context(), r))
	h.must(h.batch.Commit())

	out, err := h.Sleep(t.Context(), query.ListInput{From: "2026-12-24", To: "2026-12-24", Details: true})
	h.must(err)
	if len(out.Items) != 1 {
		t.Fatalf("nights = %d, want 1", len(out.Items))
	}
	night := out.Items[0]
	for field, want := range map[string]any{
		"day": "2026-12-24", "start": "2026-12-23T23:40+01:00", "hrv_avg": 41.0, "score": 86.0,
		"score_from": "daily_report", "nap": false, "unreadable_stages": 1,
	} {
		if night[field] != want {
			t.Errorf("%s = %v, want %v", field, night[field], want)
		}
	}
	if v, ok := night["spo2_avg"]; ok {
		t.Errorf("spo2_avg = %v, want it to be absent", v)
	}
	wantJSON(t, night["stages"], `[["2026-12-23T23:40+01:00","light",40],["2026-12-24T00:20+01:00","unknown_9",40]]`)
}

func TestScoreOfCombinedReport(t *testing.T) {
	h := newHarness(t, "2026-12-25T18:00")
	h.night("2026-12-25T00:33", "2026-12-25T08:09", nil)
	h.night("2026-12-25T14:00", "2026-12-25T14:40", nil) // a nap that is not marked as such
	it := h.record("2026-12-25T00:00", map[string]any{"sleep_score": 83})
	it.SourceID = "combined"
	r, err := health.ParseReport(it, "sleep", h.loc)
	h.must(err)
	h.must(h.batch.PutReport(t.Context(), r))
	h.must(h.batch.Commit())
	out, err := h.Sleep(t.Context(), query.ListInput{})
	h.must(err)
	if len(out.Items) != 2 || out.Items[0]["score"] != nil || out.Items[1]["score"] != 83.0 {
		t.Errorf("sessions = %v, want the score for the night only", out.Items)
	}
}

func TestStatusWithoutProblems(t *testing.T) {
	out, err := newHarness(t, "2026-12-25T09:00").Status(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	wantJSON(t, []any{out.StreamProblems, out.NotStored}, `[{},[]]`)
}

func TestWorkouts(t *testing.T) {
	h := newHarness(t, "2026-12-25T09:00")
	for i, at := range []string{"2026-12-20T18:00", "2026-12-24T18:00"} {
		w, err := health.ParseWorkout(h.record(at, map[string]any{
			"end_time": h.at(at).Unix() + 3600, "distance": 1000 * (i + 1), "avg_hrm": 150 * i, "secret_sauce": 1,
		}), h.loc)
		h.must(err)
		h.must(h.batch.PutWorkout(t.Context(), w))
	}
	h.must(h.batch.Commit())
	out, err := h.Workouts(t.Context(), query.ListInput{})
	h.must(err)
	wantJSON(t, out.Items, `[{"avg_hrm":150,"day":"2026-12-24","distance":2000,"end":"2026-12-24T19:00+01:00","source":"Band","start":"2026-12-24T18:00+01:00","type":"unknown"},`+
		`{"day":"2026-12-20","distance":1000,"end":"2026-12-20T19:00+01:00","source":"Band","start":"2026-12-20T18:00+01:00","type":"unknown"}]`)
	out, err = h.Workouts(t.Context(), query.ListInput{From: "2026-12-24", Details: true})
	h.must(err)
	if len(out.Items) != 1 || out.Items[0]["raw_fields"].(query.Object)["secret_sauce"] != 1.0 {
		t.Errorf("details = %v, want all fields of one workout", out.Items)
	}
}

func TestOverview(t *testing.T) {
	h := newHarness(t, "2026-12-25T09:00")
	h.sample("band", "heart_rate.bpm", h.at("2026-12-25T07:00"), 60)
	h.sample("band", "heart_rate.bpm", h.at("2026-12-25T08:00"), 71)
	h.sample("band", "steps.steps", h.at("2026-12-25T08:00"), 0) // a real zero
	h.night("2026-12-24T23:00", "2026-12-25T06:00", map[string]any{"avg_hrv": 40})
	r, err := health.ParseReport(h.record("2026-12-25T00:00", map[string]any{"avg": 9}), "stress", h.loc)
	h.must(err)
	h.must(h.batch.PutReport(t.Context(), r))
	h.must(h.batch.Commit())

	out, err := h.Overview(t.Context(), query.ListInput{Details: true})
	h.must(err)
	wantJSON(t, out.Items, `[{"day":"2026-12-25","heart_rate":{"Band":{"avg":65.5,"max":71,"min":60,"n":2}},`+
		`"sleep":{"Band":[{"asleep_min":400,"end":"2026-12-25T06:00+01:00","hrv_avg":40,"start":"2026-12-24T23:00+01:00"}]},`+
		`"steps":{"Band":0},"xiaomi_report":{"stress / Band":{"avg":9}}}]`)

	out, err = h.Overview(t.Context(), query.ListInput{From: "2020-01-01", Limit: 5000})
	h.must(err)
	if !out.Truncated || out.From != "2026-09-17" {
		t.Errorf("From, Truncated = %s, %v, want 100 days", out.From, out.Truncated)
	}
}

func TestLimits(t *testing.T) {
	h := newHarness(t, "2026-12-25T09:00")
	for i := 1; i <= 15; i++ {
		h.night(fmt.Sprintf("2026-12-%02dT01:00", i), fmt.Sprintf("2026-12-%02dT07:00", i), nil)
	}
	h.must(h.batch.Commit())
	out, err := h.Sleep(t.Context(), query.ListInput{Limit: 1})
	h.must(err)
	if len(out.Items) != 10 || !out.Truncated || out.Items[0]["day"] != "2026-12-15" {
		t.Errorf("items = %d, truncated = %v, want the 10 newest", len(out.Items), out.Truncated)
	}
}

func TestEmptyDatabase(t *testing.T) {
	h := newHarness(t, "2026-12-25T09:00")
	if out := h.timeseries(query.TimeseriesInput{Metric: "heart_rate"}); len(out.Rows) != 0 || out.Note == "" {
		t.Errorf("Timeseries() = %+v, want no rows and a note", out)
	}
	out, err := h.Overview(t.Context(), query.ListInput{})
	h.must(err)
	if len(out.Items) != 0 || out.Freshness.LastState != "never synced" || out.Freshness.NewestData != "" {
		t.Errorf("Overview() = %+v, want nothing", out)
	}
}

func TestStatusAndFreshness(t *testing.T) {
	h := newHarness(t, "2026-12-25T09:00")
	h.sample("band", "heart_rate.bpm", h.at("2026-12-25T08:00"), 60)
	h.sample("band", "unusual.field", h.at("2026-12-25T08:30"), 1)
	h.must(h.batch.StreamFailed(t.Context(), "spo2", "code 7"))
	h.must(h.batch.StreamDone(t.Context(), "sleep", h.now, h.now, 3))
	h.must(h.batch.PutUnmapped(t.Context(), "stress", "list"))
	h.must(h.batch.PutHistory(t.Context(), "sleep", store.History{Since: h.now, First: h.now}))
	h.must(h.batch.Commit())
	for _, run := range []store.Run{{State: store.RunOK}, {State: store.RunFailed, Error: "no network"}} {
		id, err := h.store.BeginRun(t.Context(), "test", h.now, 0)
		h.must(err)
		h.must(h.store.FinishRun(t.Context(), id, run, h.now, false))
		h.now = h.now.Add(time.Hour)
	}
	out, err := h.Status(t.Context())
	h.must(err)
	wantJSON(t, out.Metrics, `[["heart_rate","heart_rate.bpm","2026-12-25T08:00+01:00","2026-12-25T08:00+01:00"],`+
		`["unusual.field","unusual.field","2026-12-25T08:30+01:00","2026-12-25T08:30+01:00"]]`)
	wantJSON(t, out.StreamProblems, `{"sleep":"3 unreadable records","spo2":"code 7"}`)
	wantJSON(t, out.NotStored, `["stress.list"]`)
	if !out.Loading {
		t.Error("Loading = false, want true while older data is missing")
	}
	wantJSON(t, out.Freshness, `{"last_successful_sync":"2026-12-25T09:00+01:00","last_sync_state":"failed",`+
		`"last_sync_error":"no network","newest_data":"2026-12-25T08:30+01:00"}`)
	if got := h.timeseries(query.TimeseriesInput{Metric: "unusual.field"}); !strings.HasPrefix(got.Freshness.NewestData, "2026-12-25T08:30") {
		t.Errorf("NewestData = %s, want that of the metric", got.Freshness.NewestData)
	}
}
