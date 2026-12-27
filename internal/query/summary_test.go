package query_test

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/arthurforster/pulsarium/internal/health"
	"github.com/arthurforster/pulsarium/internal/query"
	"github.com/arthurforster/pulsarium/internal/store"
)

// json returns the compact answer, as clients get it.
func (h *harness) json(v any, err error) string {
	h.Helper()
	h.must(err)
	b, err := json.Marshal(v)
	h.must(err)
	return string(b)
}

func (h *harness) wantParts(got string, parts ...string) {
	h.Helper()
	for _, part := range parts {
		if !strings.Contains(got, part) {
			h.Errorf("%s\nlacks %s", got, part)
		}
	}
}

func TestSummary(t *testing.T) {
	// The time before contains the end of the summer time.
	h := newHarness(t, "2026-11-10T12:00")
	noon := h.at("2026-11-10T11:00")
	for day := range 60 {
		at := noon.AddDate(0, 0, -day)
		h.sample("band", "resting_heart_rate.bpm", at, float64(60+day%2))
		h.sample("band", "steps.steps", at, 5000)
		if day < 5 {
			h.sample("phone", "steps.steps", at, 100) // fewer days, so it does not count
		}
	}
	h.sample("band", "resting_heart_rate.bpm", h.at("2026-11-08T11:00"), 80)
	h.sample("band", "weight.weight", noon, 80)
	h.night("2026-11-09T23:00", "2026-11-10T07:00", nil)
	h.must(h.batch.Commit())
	_, err := h.store.SaveNote(t.Context(), store.Note{Day: "2026-11-08", Until: "2026-11-08", Kind: store.NoteEvent, Text: "Fever"}, h.now)
	h.must(err)

	got := h.json(h.Summary(t.Context(), query.SummaryInput{}))
	h.wantParts(got, `"from":"2026-11-04","to":"2026-11-10"`,
		`["steps","Band",6,5000,5000,5000,null]`, // not today, which is not over yet
		`["resting_heart_rate","Band",7,63.29,60.57,60.5,{"2026-11-08":80}]`,
		`["weight","Band",1,80,null,null,null]`,
		`["sleep_min","Band",1,`, `"text":"Fever"`, `"data_status"`)
	if strings.Contains(got, "spo2") {
		t.Errorf("%s\nhas a metric without data", got)
	}
	if _, err := h.Summary(t.Context(), query.SummaryInput{Days: 91}); err == nil {
		t.Error("Summary() with 91 days = nil, want an error")
	}
	h.wantParts(h.json(h.Summary(t.Context(), query.SummaryInput{To: "2026-01-01"})), `"metrics":[]`)
}

// After a change of the watch, the old one still has more days in the time before.
func TestSummaryAfterNewDevice(t *testing.T) {
	h := newHarness(t, "2026-12-27T12:00")
	for day := 1; day <= 30; day++ {
		source := "phone"
		if day <= 4 {
			source = "band"
		}
		at := h.now.AddDate(0, 0, -day)
		h.sample(source, "steps.steps", at, 5000)
		h.night(at.Add(-14*time.Hour).Format("2006-01-02T15:04"), at.Add(-5*time.Hour).Format("2006-01-02T15:04"), nil)
	}
	h.must(h.batch.Commit())
	h.wantParts(h.json(h.Summary(t.Context(), query.SummaryInput{Days: 3})), `["steps","Band",2,5000,`)
}

func TestNotes(t *testing.T) {
	h := newHarness(t, "2026-12-25T12:00")
	h.must(h.batch.Commit())
	save := func(in query.NoteInput) {
		t.Helper()
		note, err := in.Note()
		h.must(err)
		_, err = h.store.SaveNote(t.Context(), note, h.now)
		h.must(err)
	}
	save(query.NoteInput{Day: "2026-12-01", Until: "2026-12-10", Kind: "analysis", Text: strings.Repeat("ä", 400)})
	save(query.NoteInput{Day: "2026-12-20", Until: "2026-12-26", Kind: "analysis", Text: "too early"})
	save(query.NoteInput{Day: "2026-12-24", Time: "18:00", Kind: "event", Text: "Party"})

	h.wantParts(h.json(h.Notes(t.Context(), query.NotesInput{From: "2026-12-10", To: "2026-12-10"})), `"day":"2026-12-01"`, strings.Repeat("ä", 400))
	h.wantParts(h.json(h.Notes(t.Context(), query.NotesInput{From: "2026-12-11"})),
		`{"items":[{"day":"2026-12-24","id":3,"kind":"event","text":"Party","time":"18:00"},{"day":"2026-12-20","id":2,"incomplete":true,`)
	h.wantParts(h.json(h.Notes(t.Context(), query.NotesInput{Search: "PARTY"})), `"id":3`)
	h.wantParts(h.json(h.Overview(t.Context(), query.ListInput{})), `"from":"2026-12-19"`)
	h.wantParts(h.json(h.Overview(t.Context(), query.ListInput{From: "2026-12-01"})), strings.Repeat("ä", 300)+"…", `"shortened":true`)

	for _, in := range []query.NoteInput{
		{Day: "yesterday", Kind: "event", Text: "x"}, {Day: "2026-12-24", Until: "2026-12-23", Kind: "event", Text: "x"},
		{Day: "2026-12-24", Time: "25:00", Kind: "event", Text: "x"}, {Day: "2026-12-24", Kind: "event", Text: " "},
		{Day: "2026-12-24", Kind: "event", Text: strings.Repeat("ä", 2001)}, {Day: "2026-12-24", Text: "x"},
	} {
		if _, err := in.Note(); err == nil {
			t.Errorf("Note() of %+v = nil, want an error", in)
		}
	}
	if _, err := h.Notes(t.Context(), query.NotesInput{From: "x"}); err == nil {
		t.Error("Notes() with a wrong day = nil, want an error")
	}
}

func TestAccountsStayApart(t *testing.T) {
	h := newHarness(t, "2026-12-25T12:00")
	h.night("2026-12-24T23:00", "2026-12-25T07:00", nil)
	h.must(h.batch.StreamDone(t.Context(), "sleep", h.now, h.now, 0))
	h.must(h.batch.Commit())
	second := h.store.NewBatch("0a1b2c3d")
	recent, old := h.now.Add(-time.Hour).Unix(), h.now.Add(-8*24*time.Hour).Unix()
	h.must(second.PutSource(t.Context(), "band", "Watch", "m3"))
	h.must(second.PutSample(t.Context(), health.Sample{SourceID: "band", Metric: "steps.steps", Time: recent, Value: 1}))
	h.must(second.PutSource(t.Context(), "old", "Old phone", ""))
	h.must(second.PutSample(t.Context(), health.Sample{SourceID: "old", Metric: "steps.steps", Time: old, Value: 1}))
	h.must(second.PutSource(t.Context(), "app", "Unused app", ""))
	h.must(second.PutSource(t.Context(), store.Scale{Region: "cn", ID: "1"}.Source(), "Scale", ""))
	h.must(second.PutReport(t.Context(), health.Report{SourceID: "band", Key: "sleep", Day: "2026-12-25", Raw: `{"sleep_score":90}`}))
	h.must(second.StreamDone(t.Context(), "weight", h.now, h.now, 0))
	h.must(second.Commit())
	ofPhone := h.store.NewBatch("")
	h.must(ofPhone.PutSource(t.Context(), "phone:app", "Venu 4", ""))
	h.must(ofPhone.PutSample(t.Context(), health.Sample{SourceID: "phone:app", Metric: "steps.steps", Time: recent, Value: 1}))
	h.must(ofPhone.StreamDone(t.Context(), "phone.sleep", h.now, h.now, 0))
	h.must(ofPhone.Commit())

	if got := h.json(h.Sleep(t.Context(), query.ListInput{})); strings.Contains(got, "score") {
		t.Errorf("%s\nhas the score of another account", got)
	}
	connections, err := h.Connections(t.Context())
	h.must(err)
	for key, devices := range map[string]string{"": "Band", "0a1b2c3d": "Scale, Watch", query.PhoneConnection: "Venu 4"} {
		if c := connections[key]; c.Last != h.now.Unix() || strings.Join(c.Devices, ", ") != devices {
			t.Errorf("connection %q = %+v, want %s", key, c, devices)
		}
	}
}
