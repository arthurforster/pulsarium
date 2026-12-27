package huawei

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/arthurforster/pulsarium/internal/cloud"
	"github.com/arthurforster/pulsarium/internal/health"
	"github.com/arthurforster/pulsarium/internal/huaweitest"
)

type object = map[string]any

type harness struct {
	*testing.T
	cloud  *huaweitest.Cloud
	client *Client
	tokens Tokens
	saves  int
	loc    *time.Location
	now    time.Time
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	loc, err := time.LoadLocation("Europe/Berlin")
	if err != nil {
		t.Fatal(err)
	}
	h := &harness{T: t, loc: loc, now: time.Date(2026, 10, 27, 12, 0, 0, 0, loc)}
	h.cloud = huaweitest.Start(t, loc, func() time.Time { return h.now }, "code")
	h.client = New(Options{
		Load:     func() (Tokens, error) { return h.tokens, nil },
		Save:     func(tokens Tokens) error { h.tokens = tokens; h.saves++; return nil },
		Location: loc, URL: h.cloud.URL, Now: func() time.Time { return h.now },
		HTTPClient: &http.Client{Timeout: 5 * time.Second},
		Sleep:      func(ctx context.Context, _ time.Duration) error { return ctx.Err() },
	})
	if h.tokens, err = h.client.SignIn(t.Context(), Europe, "code"); err != nil {
		t.Fatal(err)
	}
	return h
}

func (h *harness) at(s string) time.Time {
	h.Helper()
	at, err := time.ParseInLocation("2006-01-02T15:04", s, h.loc)
	if err != nil {
		h.Fatal(err)
	}
	return at
}

func (h *harness) try(name, from, to string) (Records, error) {
	h.Helper()
	i := slices.IndexFunc(Streams, func(s Stream) bool { return s.Name == name })
	return h.client.Fetch(h.Context(), Streams[i], h.at(from+"T00:00"), h.at(to+"T00:00"))
}

func (h *harness) fetch(name, from, to string) Records {
	h.Helper()
	out, err := h.try(name, from, to)
	if err != nil {
		h.Fatal(err)
	}
	return out
}

// wantSamples ignores the order.
func (h *harness) wantSamples(got []health.Sample, want ...health.Sample) {
	h.Helper()
	missing := slices.Clone(want)
	for _, s := range got {
		i := slices.IndexFunc(missing, func(w health.Sample) bool {
			return w.Metric == s.Metric && w.Time == s.Time && math.Abs(w.Value-s.Value) < 1e-9 && s.SourceID == SourceID
		})
		if i < 0 {
			h.Errorf("unexpected sample %+v", s)
			continue
		}
		missing = slices.Delete(missing, i, i+1)
	}
	if len(missing) > 0 {
		h.Errorf("missing samples %+v", missing)
	}
}

func sample(metric string, at time.Time, value float64) health.Sample {
	return health.Sample{Metric: metric, Time: at.Unix(), Value: value}
}

func TestSignIn(t *testing.T) {
	h := newHarness(t)
	want := Tokens{Access: "access-secret-1", Expires: h.now.Add(time.Hour).Unix(), Refresh: "refresh-secret", UserID: huaweitest.UserID, Site: "7"}
	if h.tokens != want {
		t.Errorf("SignIn() = %+v, want %+v", h.tokens, want)
	}
	if _, err := h.client.SignIn(t.Context(), Europe, "code"); !errors.Is(err, cloud.ErrLogin) {
		t.Errorf("SignIn() with a used code = %v, want %v", err, cloud.ErrLogin)
	}
	if _, err := h.client.SignIn(t.Context(), "99", "code"); err == nil {
		t.Error("SignIn() accepts an unknown region")
	}
	h.cloud.Fail("obtain", "503")
	requests := len(h.cloud.Requests())
	if _, err := h.client.SignIn(t.Context(), Europe, "code"); err == nil || len(h.cloud.Requests()) != requests+1 {
		t.Errorf("SignIn() = %v after %d requests, want an error after one", err, len(h.cloud.Requests())-requests)
	}
}

func TestRefresh(t *testing.T) {
	h := newHarness(t)
	h.fetch("activity", "2026-10-26", "2026-10-27")
	if h.saves != 0 {
		t.Error("a valid token was renewed")
	}
	h.cloud.RenewRefresh("other-secret")
	h.now = h.now.Add(59 * time.Minute) // shortly before the end
	h.fetch("activity", "2026-10-26", "2026-10-27")
	if h.saves != 1 || h.tokens.Refresh != "other-secret" || h.tokens.UserID != huaweitest.UserID {
		t.Errorf("tokens = %+v after %d saves", h.tokens, h.saves)
	}
	h.cloud.ExpireSession() // for example by a login of the app
	h.fetch("activity", "2026-10-26", "2026-10-27")
	if h.saves != 2 {
		t.Errorf("saves = %d, want 2", h.saves)
	}
	h.cloud.EndLogin()
	if _, err := h.try("activity", "2026-10-26", "2026-10-27"); !errors.Is(err, cloud.ErrLogin) {
		t.Errorf("Fetch() = %v, want %v", err, cloud.ErrLogin)
	}
}

func TestErrors(t *testing.T) {
	for _, tt := range []struct{ name, answer, want string }{
		{"code", `{"resultCode":"30005","resultDesc":"secret"}`, "Huawei error code 30005"},
		{"other name of the code", `{"retCode":7}`, "Huawei error code 7"},
		{"status", "404", "HTTP status 404"},
		{"outage", "500", "HTTP status 500"},
		{"session refused again and again", `{"resultCode":1004}`, "not allowed for this account"},
		{"no JSON", `<html>`, "unreadable response"},
		{"other structure", `{"resultCode":0,"sportStat":5}`, "unexpected response format"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			h := newHarness(t)
			h.cloud.Fail("getSportsStat", tt.answer)
			if _, err := h.try("activity", "2026-10-26", "2026-10-27"); err == nil || err.Error() != tt.want {
				t.Errorf("Fetch() = %v, want %s", err, tt.want)
			}
		})
	}
	t.Run("an unsaved token is not used", func(t *testing.T) {
		h := newHarness(t)
		h.client.opts.Save = func(Tokens) error { return errors.New("disk full") }
		h.cloud.ExpireSession()
		if _, err := h.try("activity", "2026-10-26", "2026-10-27"); err == nil || !strings.Contains(err.Error(), "disk full") {
			t.Errorf("Fetch() = %v, want the error of the disk", err)
		}
	})
}

func TestIsHost(t *testing.T) {
	for host, want := range map[string]bool{
		"sportdata-dre.things.dbankcloud.com":              true,
		"healthcommon-drru.things.dbankcloud.ru":           true,
		"sportdata-dre.things.dbankcloud.com.evil.example": false,
		"things.dbankcloud.com":                            false,
		"":                                                 false,
	} {
		if got := isHost(host); got != want {
			t.Errorf("isHost(%s) = %v, want %v", host, got, want)
		}
	}
}

func TestActivity(t *testing.T) {
	h := newHarness(t)
	sunday, monday := h.at("2026-10-25T00:00"), h.at("2026-10-26T00:00") // The clocks change on Sunday.
	h.cloud.AddDay(sunday, 0, object{"steps": 8000, "distance": "5600", "calorie": 312500, "duration": 80, "floor": 7})
	h.cloud.AddDay(sunday, 4, object{"steps": 3000})
	h.cloud.AddDay(monday, 0, object{"steps": 900, "distance": 0, "calorie": -1}) // the smaller copy of another device
	h.cloud.AddDay(monday, 0, object{"steps": 1000, "distance": 0, "calorie": -1})
	h.cloud.AddDay(h.at("2026-10-27T00:00"), 0, object{"steps": 5}) // outside
	h.wantSamples(h.fetch("activity", "2026-10-20", "2026-10-27").Samples,
		sample("steps.steps", sunday, 8000), sample("steps.distance", sunday, 5600), sample("calories.calories", sunday, 312.5),
		sample("floors.floors", sunday, 7),
		sample("steps.steps", monday, 1000))
}

func TestHealth(t *testing.T) {
	h := newHarness(t)
	day := h.at("2026-10-25T00:00")
	h.cloud.AddHealth(day, "heartRateTotal", "heartRateBasic", object{"lastRestHeartRate": 58, "minHeartRate": 47, "maxHeartRate": 151, "lastHeartRate": 0})
	h.cloud.AddHealth(day, "stressTotal", "stressBasic", object{"meanScore": 31, "minScore": -1, "maxScore": 77})
	// The clocks go back in this night, so that it is an hour longer.
	h.cloud.AddHealth(day, "professionalSleepTotal", "professionalSleep", object{
		"allSleepTime": 480, "deepSleepTime": 100, "lightSleepTime": 280, "dreamTime": 100, "awakeTime": 0, "sleepScore": 84,
		"lastAvgHrv": 0, "lastAvgSpO2": "96", "fallAsleepTime": h.at("2026-10-24T23:30").UnixMilli(), "wakeupTime": h.at("2026-10-25T07:00").UnixMilli(),
	})
	h.cloud.AddHealth(h.at("2026-10-26T00:00"), "professionalSleepTotal", "professionalSleep", object{"allSleepTime": 400, "fallAsleepTime": 0}) // no times
	h.cloud.AddHealth(h.at("2026-10-24T00:00"), "professionalSleepTotal", "professionalSleep", object{"allSleepTime": 0})                        // not worn

	out := h.fetch("health", "2026-10-20", "2026-10-27")
	h.wantSamples(out.Samples,
		sample("resting_heart_rate.bpm", day, 58), sample("daily_heart_rate.min", day, 47), sample("daily_heart_rate.max", day, 151),
		sample("stress.stress", day, 31), sample("daily_stress.max", day, 77))
	if len(out.Nights) != 1 || out.Unreadable != 1 {
		t.Fatalf("%d nights and %d unreadable, want one each", len(out.Nights), out.Unreadable)
	}
	n := out.Nights[0]
	if n.Day != "2026-10-25" || n.End-n.Start != 8.5*3600 || *n.Asleep != 480 || *n.REM != 100 || *n.Score != 84 || *n.SpO2 != 96 {
		t.Errorf("night = %+v", n)
	}
	if n.Awake != nil || n.HRV != nil || n.Efficiency != nil {
		t.Errorf("night = %+v, want no values that were not measured", n)
	}
}

func TestWorkouts(t *testing.T) {
	h := newHarness(t)
	run := func(at string, minutes int, distance float64) {
		start := h.at(at)
		for i := range minutes {
			at := start.Add(time.Duration(i) * time.Minute)
			h.cloud.AddMinute(at, 4, object{"distance": distance, "steps": 160, "calorie": 10000, "duration": 1})
			h.cloud.AddMinute(at, 4, object{"distance": distance - 10, "steps": 170, "calorie": 9000, "duration": 1}) // copy of the phone
		}
	}
	run("2026-10-22T18:00", 10, 150)
	run("2026-10-22T18:20", 10, 150) // after a break
	run("2026-10-22T19:00", 5, 150)  // another one
	run("2026-10-20T23:50", 20, 150) // across the start of the timespan
	h.cloud.AddMinute(h.at("2026-10-22T18:05"), 3, object{"distance": 300})
	h.cloud.AddMinute(h.at("2026-10-22T18:06"), 5, object{"steps": 90}) // walking all day

	h.cloud.AddMinute(h.at("2026-10-20T12:00"), 9, object{"duration": 1}) // before the timespan
	out := h.fetch("workouts", "2026-10-21", "2026-10-28")
	var got []string
	for _, w := range out.Workouts {
		got = append(got, w.Day+" "+w.Type+" "+time.Duration((w.End-w.Start)*int64(time.Second)).String()+" "+w.Raw)
	}
	slices.Sort(got)
	want := []string{
		`2026-10-20 running 20m0s {"calories":200,"distance":3000,"duration":1200,"steps":3200}`,
		`2026-10-22 biking 1m0s {"distance":300}`,
		`2026-10-22 running 30m0s {"calories":200,"distance":3000,"duration":1200,"steps":3200}`,
		`2026-10-22 running 5m0s {"calories":50,"distance":750,"duration":300,"steps":800}`,
	}
	if !slices.Equal(got, want) {
		t.Errorf("workouts = %s, want %s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestSingleValues(t *testing.T) {
	h := newHarness(t)
	at := h.at("2026-10-26T07:30")
	h.cloud.AddRecord(at, typeHeartRate, pointHeartRate, "72")
	h.cloud.AddRecord(at, typeHeartRate, "DATA_POINT_REST_HEARTRATE", "55")
	h.cloud.AddRecord(h.at("2026-10-26T07:31"), typeHeartRate, pointHeartRate, "x")
	out := h.fetch("heart_rate", "2026-10-20", "2026-10-27")
	h.wantSamples(out.Samples, sample("heart_rate.bpm", at, 72))
	if out.Unreadable != 1 {
		t.Errorf("Unreadable = %d, want 1", out.Unreadable)
	}

	h.cloud.AddRecord(at, typeHRV, pointHRV, `{"heartRateVariabilityRMSSD":42}`)
	h.cloud.AddRecord(h.at("2026-10-26T07:31"), typeHRV, pointHRV, `{"other":42}`)
	out = h.fetch("hrv", "2026-10-20", "2026-10-27")
	h.wantSamples(out.Samples, sample("hrv.rmssd", at, 42))
	if out.Unreadable != 1 {
		t.Errorf("Unreadable = %d, want 1", out.Unreadable)
	}

	weighing := func(at time.Time, values object) {
		text, _ := json.Marshal(values)
		h.cloud.AddRecord(at, typeWeight, pointWeight, string(text))
	}
	weighing(at, object{"bodyWeight": 81.25, "bodyFatRate": "19.4", "proteinRate": 13.1, "bodyAge": 0, "conflictFlag": 0})
	weighing(at.Add(time.Hour), object{"bodyWeight": 22, "conflictFlag": nobody}) // the suitcase
	weighing(at.Add(2*time.Hour), object{"bodyFatRate": 20})
	out = h.fetch("weight", "2026-10-20", "2026-10-27")
	h.wantSamples(out.Samples, sample(health.Weight, at, 81.25), sample(health.BodyFat, at, 19.4), sample("protein.kg", at, 13.1))
	if out.Unreadable != 1 {
		t.Errorf("Unreadable = %d, want 1", out.Unreadable)
	}
}
