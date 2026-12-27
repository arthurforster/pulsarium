package phone_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/arthurforster/pulsarium/internal/auth"
	"github.com/arthurforster/pulsarium/internal/phone"
	"github.com/arthurforster/pulsarium/internal/query"
	"github.com/arthurforster/pulsarium/internal/store"
)

const base = "https://health.example.com"

type harness struct {
	*testing.T
	*query.Querier
	phone *phone.Service
	dir   string
	now   time.Time
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	loc, err := time.LoadLocation("Europe/Berlin")
	if err != nil {
		t.Fatal(err)
	}
	h := &harness{T: t, dir: t.TempDir(), now: time.Date(2026, 12, 25, 18, 0, 0, 0, loc)}
	st, err := store.Open(t.Context(), h.dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	clock := func() time.Time { return h.now }
	h.Querier = query.New(st.Reader(), loc, clock)
	h.phone = phone.New(st, loc, auth.New(strings.Repeat("x", 32)), 2, clock)
	return h
}

func (h *harness) key() string {
	h.Helper()
	setup, err := h.phone.Setup(base, "")
	if err != nil {
		h.Fatal(err)
	}
	return setup.Key
}

func (h *harness) upload(key, body string) int {
	h.Helper()
	r := httptest.NewRequestWithContext(h.Context(), http.MethodPost, "/upload", strings.NewReader(body))
	r.Header.Set("X-Api-Key", key)
	w := httptest.NewRecorder()
	if !h.phone.Accepts(r) {
		return http.StatusUnauthorized
	}
	h.phone.Upload(w, r)
	return w.Code
}

func (h *harness) mustUpload(body string) {
	h.Helper()
	if code := h.upload(h.key(), body); code != http.StatusNoContent {
		h.Fatalf("upload: status %d", code)
	}
}

func (h *harness) want(got any, err error, parts ...string) {
	h.Helper()
	if err != nil {
		h.Fatal(err)
	}
	b, err := json.Marshal(got)
	if err != nil {
		h.Fatal(err)
	}
	for _, part := range parts {
		if !strings.Contains(string(b), part) {
			h.Errorf("%s\nlacks %s", b, part)
		}
	}
}

// day is an upload of HC Webhook 1.9 with its default settings.
const day = `{
"timestamp":"2026-12-25T17:00:00.123+01:00","app_version":"1.9.28","timezone":"Europe/Berlin",
"steps":[
  {"count":900,"start_time":"2026-12-23T17:00:00.123+01:00","end_time":"2026-12-24T00:00:00+01:00"},
  {"count":8421,"start_time":"2026-12-24T00:00:00+01:00","end_time":"2026-12-25T00:00:00+01:00"},
  {"count":0,"start_time":"2026-12-25T00:00:00+01:00","end_time":"2026-12-25T17:00:00.1+01:00"}],
"heart_rate":[
  {"time":"2026-12-25T08:15:00+01:00","avg":72,"min":68,"max":80,"bpm":72,"metadata":{"data_origin":"com.garmin.android.apps.connectmobile","recording_method":"automatically_recorded","id":"a","device":{"manufacturer":"Garmin","model":"Venu 4","type":1}}},
  {"time":"2026-12-25T08:16:00+01:00","bpm":0,"metadata":{"data_origin":"com.garmin.android.apps.connectmobile","device":{"model":"Venu 4"}}},
  {"time":"yesterday","bpm":70}],
"skin_temperature":[{"time":"2026-12-25T05:00:00+01:00","delta_celsius":-0.4,"measurement_location":3,"metadata":{"data_origin":"com.example.new"}}],
"sleep":[{"session_end_time":"2026-12-25T00:30:00+01:00","duration_seconds":14400,"stages":[
  {"stage":"4","start_time":"2026-12-24T20:30:00+01:00","end_time":"2026-12-24T22:00:00+01:00","duration_seconds":5400},
  {"stage":"5","start_time":"2026-12-24T22:00:00+01:00","end_time":"2026-12-24T23:00:00+01:00","duration_seconds":3600},
  {"stage":"6","start_time":"2026-12-24T23:00:00+01:00","end_time":"2026-12-25T00:15:00+01:00","duration_seconds":4500},
  {"stage":"1","start_time":"2026-12-25T00:15:00+01:00","end_time":"2026-12-25T00:30:00+01:00","duration_seconds":900}],
  "metadata":{"data_origin":"com.garmin.android.apps.connectmobile","end_zone_offset_seconds":0,"device":{"model":"Venu 4"}}}],
"exercise":[{"type":"56","title":"Morning","start_time":"2026-12-25T09:00:00+01:00","end_time":"2026-12-25T09:30:00+01:00","duration_seconds":1800,"distance_meters":5012.5,"avg_heart_rate_bpm":140,"max_heart_rate_bpm":0,"metadata":{"data_origin":"com.garmin.android.apps.connectmobile"}}],
"nutrition":[{"calories":300}],
"deleted":[{"type":"steps","id":"b"}]}`

func TestUpload(t *testing.T) {
	h := newHarness(t)
	h.mustUpload(day)
	h.mustUpload(day) // The app repeats uploads after errors.

	overview, err := h.Overview(t.Context(), query.ListInput{})
	h.want(overview, err, `"steps":{"Phone total":8421}`, `"heart_rate":{"Garmin Connect (Venu 4)":72}`,
		`"last_phone_upload":"2026-12-25T18:00+01:00"`)
	if len(overview.Items) != 2 {
		t.Errorf("days = %v, want no entry for the cut off 2026-12-23", overview.Items)
	}
	skin, err := h.Timeseries(t.Context(), query.TimeseriesInput{Metric: "skin_temperature"})
	h.want(skin, err, `-0.4`, `"com.example.new"`)
	// The zone of the record moves the night to the day before.
	sleep, err := h.Sleep(t.Context(), query.ListInput{Details: true})
	h.want(sleep, err, `"day":"2026-12-24"`, `"start":"2026-12-24T20:30+01:00"`, `"asleep_min":225`, `"deep_min":60`, `"rem_min":75`,
		`"awake_min":15`, `["2026-12-24T22:00+01:00","deep",60]`)
	workouts, err := h.Workouts(t.Context(), query.ListInput{})
	h.want(workouts, err, `"type":"running"`, `"distance":5012.5`, `"duration":1800`, `"avg_hrm":140`)
	if _, ok := workouts.Items[0]["max_hrm"]; ok {
		t.Error("a heart rate of 0 is shown")
	}
	status, err := h.Status(t.Context())
	h.want(status, err, `"phone.heart_rate":"1 unreadable records"`, `"fields_not_stored":["phone.nutrition"]`, `"sleep_sessions":1`)
}

func TestCorrectedValues(t *testing.T) {
	h := newHarness(t)
	h.mustUpload(`{"steps":[{"count":100,"start_time":"2026-12-25T00:00:00+01:00","end_time":"2026-12-25T10:00:00.5+01:00"}],
		"sleep":[{"session_end_time":"2026-12-25T07:00:00+01:00","duration_seconds":3600,"stages":[]}]}`)
	h.mustUpload(`{"steps":[{"count":250,"start_time":"2026-12-25T00:00:00+01:00","end_time":"2026-12-25T11:00:00.5+01:00"}],
		"sleep":[{"session_end_time":"2026-12-25T07:30:00+01:00","duration_seconds":7200,"stages":[]}]}`)
	overview, err := h.Overview(t.Context(), query.ListInput{})
	h.want(overview, err, `"steps":{"Phone total":250}`, `"sleep":{"Phone total":[{"end":"2026-12-25T07:30+01:00","start":"2026-12-25T05:30+01:00"}]}`)
}

// The own app names the day of a total, HC Webhook does not.
func TestTotalsAbroad(t *testing.T) {
	h := newHarness(t)
	h.mustUpload(`{"steps":[{"count":4000,"start_time":"2026-12-23T23:00:00Z","day":"2026-12-24"}]}`)
	h.mustUpload(`{"steps":[{"count":6000,"start_time":"2026-12-23T17:00:00Z","day":"2026-12-24"},
		{"count":7000,"start_time":"2026-12-24T17:00:00Z","day":"2026-12-25"}]}`)
	steps, err := h.Timeseries(t.Context(), query.TimeseriesInput{Metric: "steps"})
	h.want(steps, err, `"rows":[["2026-12-24",6000,1],["2026-12-25",7000,1]]`)
}

func TestActivityAndNutrition(t *testing.T) {
	h := newHarness(t)
	const at = `"start_time":"2026-12-23T23:00:00Z","day":"2026-12-24"`
	h.mustUpload(`{"floors":[{"floors":12,` + at + `}],"elevation_gained":[{"meters":36.5,` + at + `}],
		"wheelchair_pushes":[{"count":900,` + at + `}],"hydration":[{"liters":1.75,` + at + `}],
		"mindfulness":[{"duration_seconds":400,"start_time":"2026-12-24T06:00:00Z","metadata":{"data_origin":"com.example.calm"}},
			{"duration_seconds":200,"start_time":"2026-12-24T20:00:00Z","metadata":{"data_origin":"com.example.calm"}}],
		"nutrition_total":[{"calories":2100,"protein_grams":95,"sugar_grams":0,` + at + `}],
		"height":[{"meters":1.82,"time":"2026-12-24T08:00:00Z"}],
		"exercise":[{"type":"8","start_time":"2026-12-24T09:00:00Z","end_time":"2026-12-24T10:00:00Z","active_calories":310,"elevation_meters":120,"avg_power_watts":180}]}`)
	overview, err := h.Overview(t.Context(), query.ListInput{})
	h.want(overview, err, `"floors":{"Phone total":12}`, `"elevation_gained":{"Phone total":36.5}`, `"wheelchair_pushes":{"Phone total":900}`,
		`"water":{"Phone total":1.75}`, `"mindfulness":{"com.example.calm":600}`, `"calories_eaten":{"Phone total":2100}`, `"protein_eaten":{"Phone total":95}`)
	if _, ok := overview.Items[0]["fat_eaten"]; ok {
		t.Error("fat that nobody recorded is shown")
	}
	for metric, want := range map[string]string{"sugar_eaten": `["2026-12-24",0,1]`, "height": "1.82"} {
		rows, err := h.Timeseries(t.Context(), query.TimeseriesInput{Metric: metric})
		h.want(rows, err, want)
	}
	workouts, err := h.Workouts(t.Context(), query.ListInput{})
	h.want(workouts, err, `"type":"biking"`, `"calories":310`, `"elevation_gained":120`, `"avg_power_watts":180`)
	status, err := h.Status(t.Context())
	h.want(status, err, `"nutrition.kcal"`)
}

func TestTestButtonStoresNothing(t *testing.T) {
	h := newHarness(t)
	h.mustUpload(strings.Replace(day, "{", `{"test":true,`, 1))
	if h.phone.LastContact() != h.now.Unix() {
		t.Error("the test is not reported as contact")
	}
	status, err := h.Status(t.Context())
	h.want(status, err, `"sources":{}`, `"metrics":[]`, `"sleep_sessions":0`)
}

func TestRefusedUploads(t *testing.T) {
	h := newHarness(t)
	key := h.key()
	for _, tt := range []struct {
		name, key, body string
		want            int
	}{
		{"no key", "", day, http.StatusUnauthorized},
		{"token instead of key", strings.Repeat("x", 32), day, http.StatusUnauthorized},
		{"no JSON", key, "x", http.StatusBadRequest},
		{"null", key, "null", http.StatusBadRequest},
		{"too large", key, `{"x":"` + strings.Repeat("x", 17<<20) + `"}`, http.StatusRequestEntityTooLarge},
	} {
		if got := h.upload(tt.key, tt.body); got != tt.want {
			t.Errorf("%s: status %d, want %d", tt.name, got, tt.want)
		}
	}
}

func TestBackups(t *testing.T) {
	h := newHarness(t)
	for i, want := range []int{1, 1, 2, 2} {
		h.mustUpload(day)
		files, err := os.ReadDir(filepath.Join(h.dir, "backup"))
		if err != nil || len(files) != want {
			t.Errorf("upload %d: %d backups, %v, want %d", i, len(files), err, want)
		}
		h.now = h.now.AddDate(0, 0, 5)
	}
}

func TestLink(t *testing.T) {
	h := newHarness(t)
	code, ok := strings.CutPrefix(h.phone.NewLink(base).URL, base+"/connect/")
	if !ok || !h.phone.ValidCode(code) || h.phone.ValidCode(code+"0") {
		t.Errorf("code %q is not valid, or a changed one is", code)
	}
	h.now = h.now.Add(15 * time.Minute)
	if h.phone.ValidCode(code) {
		t.Error("the link does not expire")
	}
}

func TestSetup(t *testing.T) {
	h := newHarness(t)
	setup, err := h.phone.Setup(base, "garmin")
	if err != nil || setup.URL != base+"/upload" || setup.Header != "X-Api-Key" || !strings.HasPrefix(setup.QR, "data:image/png;base64,") {
		t.Errorf("Setup() = %+v, %v", setup, err)
	}
	app, err := url.Parse(setup.App)
	if err != nil || app.Scheme != "pulsarium" || app.Host != "connect" || app.Query().Get("url") != setup.URL || app.Query().Get("key") != setup.Key {
		t.Errorf("link for the app = %q, %v", setup.App, err)
	}
	h.now = h.now.Add(59 * time.Second)
	if again, err := h.phone.Setup(base, "garmin"); err != nil || again.QR != setup.QR {
		t.Error("the QR code changes within a minute, which disturbs a camera")
	}
	if other, err := h.phone.Setup(base, "samsung"); err != nil || other.QR == setup.QR {
		t.Error("the QR code does not contain the brand")
	}
	r := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", http.NoBody)
	for proto, want := range map[string]string{"": "http://example.com", "https": "https://example.com", "https, http": "https://example.com"} {
		r.Header.Set("X-Forwarded-Proto", proto)
		if got := phone.BaseURL(r); got != want {
			t.Errorf("BaseURL with %q = %q, want %q", proto, got, want)
		}
	}
}

func FuzzRecord(f *testing.F) {
	var upload map[string]json.RawMessage
	if err := json.Unmarshal([]byte(day), &upload); err != nil {
		f.Fatal(err)
	}
	for _, raw := range upload {
		var records []json.RawMessage
		if json.Unmarshal(raw, &records) == nil {
			for _, r := range records {
				f.Add([]byte(r))
			}
		}
	}
	f.Add([]byte(`{"session_end_time":"2026-12-25T07:00:00Z","duration_seconds":1e300,"stages":[7],"metadata":{"end_zone_offset_seconds":1e300}}`))
	f.Fuzz(func(t *testing.T, raw []byte) {
		if err := phone.ParseAll(raw); err != nil {
			t.Error(err)
		}
	})
}

func TestOtherDevices(t *testing.T) {
	h := newHarness(t)
	const at = `"time":"2026-12-25T08:00:00+01:00","metadata":{"data_origin":"com.example.health"}`
	h.mustUpload(`{"app_version":"1.9.28",
		"blood_pressure":[{"systolic":121,"diastolic":79,` + at + `}],
		"blood_glucose":[{"mmol_per_liter":5.4,` + at + `}],
		"body_temperature":[{"celsius":36.7,` + at + `}],
		"bone_mass":[{"kilograms":3.1,` + at + `}],
		"basal_metabolic_rate":[{"watts":80,` + at + `}]}`)
	overview, err := h.Overview(t.Context(), query.ListInput{})
	h.want(overview, err, `"systolic":{"com.example.health":121}`, `"diastolic":{"com.example.health":79}`,
		`"blood_glucose":{"com.example.health":5.4}`, `"body_temperature":{"com.example.health":36.7}`)
	bone, err := h.Timeseries(t.Context(), query.TimeseriesInput{Metric: "bone_mass"})
	h.want(bone, err, "3.1")
	energy, err := h.Timeseries(t.Context(), query.TimeseriesInput{Metric: "basal_metabolism"})
	h.want(energy, err, "1652") // 80 W in kcal per day
}
