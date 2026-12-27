package syncer_test

import (
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/arthurforster/pulsarium/internal/cloud"
	"github.com/arthurforster/pulsarium/internal/huawei"
	"github.com/arthurforster/pulsarium/internal/huaweitest"
	"github.com/arthurforster/pulsarium/internal/localtime"
	"github.com/arthurforster/pulsarium/internal/store"
	"github.com/arthurforster/pulsarium/internal/syncer"
	"github.com/arthurforster/pulsarium/internal/xiaomitest"
)

const loading = "SELECT count(*) FROM history WHERE NOT done"

// newHistoryHarness has an account with steps and heart rates of three years.
func newHistoryHarness(t *testing.T) *harness {
	t.Helper()
	h := newHarness(t)
	h.cfg.InitialDays = 3650
	h.restart()
	for _, at := range []string{"2026-12-25T08:00", "2026-12-10T08:00", "2026-03-29T03:30", "2025-06-01T00:00", "2023-12-24T23:59"} {
		h.cloud.Add("steps", "band", h.at(at), object{"steps": 10})
		h.addHeartRate(at, 70)
	}
	return h
}

func TestHistory(t *testing.T) {
	h := newHistoryHarness(t)
	h.addNight("2024-06-01T23:00", "2024-06-02T07:00")
	h.cloud.SetScale("cn", xiaomitest.Scale{ID: "a", Model: "yunmai.scales.ms104", Weighings: []xiaomitest.Weighing{
		h.weighing(43, "2026-12-24T08:00", 60), h.weighing(42, "2020-02-29T08:00", 70),
	}})
	first := h.sync(store.RunOK)
	h.wantCount(5, "SELECT count(*) FROM sample JOIN metric ON metric.id=metric WHERE name='heart_rate.bpm'")
	h.wantCount(1, "SELECT count(*) FROM sleep")
	h.wantCount(1, ownWeights)
	h.wantCount(0, loading)

	// This happens once.
	h.restart()
	if run := h.sync(store.RunOK); run.Requests*20 > first.Requests {
		t.Errorf("Requests = %d, then %d, want far less", first.Requests, run.Requests)
	}
}

// Older data comes last. The first part of a night must not replace all of it.
func TestHistoryKeepsCompleteNight(t *testing.T) {
	h := newHistoryHarness(t)
	begin := localtime.DayStart(h.now, h.cfg.Location, -7).Format(time.DateOnly)
	before := localtime.DayStart(h.now, h.cfg.Location, -8).Format(time.DateOnly)
	h.addNight(before+"T21:00", before+"T23:50")
	h.addNight(before+"T21:00", begin+"T07:00")
	h.sync(store.RunOK)
	h.wantCount(1, "SELECT count(*) FROM sleep")
	h.wantCount(h.at(begin+"T07:00").Unix(), "SELECT max(end) FROM sleep")
}

// An account without data must not cause requests for ten years.
func TestHistoryOfNewAccount(t *testing.T) {
	h := newHarness(t)
	h.sync(store.RunOK)
	h.later(time.Hour)
	normal := h.sync(store.RunOK).Requests
	h.cfg.InitialDays = 3650
	h.restart()
	if got := h.sync(store.RunOK).Requests - normal; got > 250 {
		t.Errorf("%d requests for the history, want at most 250", got)
	}
	h.wantCount(0, loading)
}

// The new data counts, and the next sync goes on where the last one stopped.
func TestHistoryAfterOutage(t *testing.T) {
	h := newHistoryHarness(t)
	requests := 0
	h.cloud.SetIntercept(func(string, string) (int, string) {
		if requests++; requests > 100 {
			return http.StatusBadGateway, ""
		}
		return 0, ""
	})
	first := h.sync(store.RunOK)
	h.wantCount(1, "SELECT count(*) FROM sample JOIN metric ON metric.id=metric WHERE name='heart_rate.bpm'")
	h.cloud.SetIntercept(nil)
	h.restart()
	h.sync(store.RunOK)
	h.wantCount(5, "SELECT count(*) FROM sample JOIN metric ON metric.id=metric WHERE name='heart_rate.bpm'")
	h.wantCount(0, loading)
	if first.Requests > 120 {
		t.Errorf("Requests = %d during an outage, want few", first.Requests)
	}
}

// The cloud may refuse to look at old data.
func TestHistoryIsRefused(t *testing.T) {
	h := newHistoryHarness(t)
	h.cloud.RefuseBefore(h.at("2026-02-01T00:00"))
	h.sync(store.RunOK)
	h.wantCount(3, "SELECT count(*) FROM sample JOIN metric ON metric.id=metric WHERE name='heart_rate.bpm'")
	h.wantCount(0, loading)
	if got := h.problem("heart_rate"); got != "" {
		t.Errorf("problem = %q, want none", got)
	}
}

// A cloud that refuses everything for a while still has old data.
func TestHistoryAfterTooManyRequests(t *testing.T) {
	h := newHistoryHarness(t)
	requests := 0
	h.cloud.SetIntercept(func(string, string) (int, string) {
		if requests++; requests > 150 {
			return 0, `{"code":-1,"message":"too frequent"}`
		}
		return 0, ""
	})
	h.sync(store.RunOK)
	h.cloud.SetIntercept(nil)
	h.sync(store.RunOK)
	h.wantCount(5, "SELECT count(*) FROM sample JOIN metric ON metric.id=metric WHERE name='heart_rate.bpm'")
	h.wantCount(0, loading)
}

// Connecting another account must not wait for old data.
func TestHistoryMakesWay(t *testing.T) {
	h := newHistoryHarness(t)
	requests := 0
	h.cloud.SetIntercept(func(string, string) (int, string) {
		if requests++; requests == 150 {
			if err := h.syncer.Disconnect(h.Context(), "other"); !errors.Is(err, syncer.ErrBusy) {
				t.Errorf("Disconnect() = %v, want %v", err, syncer.ErrBusy)
			}
		}
		return 0, ""
	})
	if run := h.sync(store.RunOK); run.Requests > 160 { // The logins count too.
		t.Errorf("Requests = %d, want a stop soon after 150", run.Requests)
	}
	h.sync(store.RunOK)
	h.wantCount(0, loading)
}

func TestHistoryOfHuawei(t *testing.T) {
	h, fake := newHuaweiHarness(t)
	h.cfg.InitialDays = 3650
	h.restart()
	for _, day := range []string{"2026-12-24T00:00", "2026-01-10T00:00", "2025-03-30T00:00"} {
		fake.AddDay(h.at(day), 0, object{"steps": 1200})
	}
	fake.AddRecord(h.at("2025-04-02T07:30"), 7, "DATA_POINT_DYNAMIC_HEARTRATE", "64")
	h.sync(store.RunOK)
	h.wantCount(3, "SELECT count(*) FROM sample JOIN metric ON metric.id=metric WHERE name='steps.steps'")
	h.wantCount(1, "SELECT count(*) FROM sample JOIN metric ON metric.id=metric WHERE name='heart_rate.bpm'")
	h.wantCount(0, loading)
}

func TestLoginEndsDuringHistory(t *testing.T) {
	h, fake := newHuaweiHarness(t)
	h.cfg.InitialDays = 3650
	h.sync(store.RunOK)
	h.restart()
	fake.Fail("getSportsStat", `{"resultCode":1005}`)
	if run := h.sync(store.RunFailed); run.Error != cloud.ErrLogin.Error() || !h.account().Refused {
		t.Errorf("Sync() = %+v, want a refused login", run)
	}
	fake.Fail("getSportsStat", "")
	h.must(h.syncer.ConnectHuawei(h.Context(), huawei.Europe, "second-code"))
	h.sync(store.RunOK)
	h.wantCount(0, loading)
	if h.account().UserID != huaweitest.UserID {
		t.Error("the account has changed")
	}
}

// Somebody else must not wait until the history of the first person is complete.
func TestHistoryLetsOthersGoFirst(t *testing.T) {
	h := newHistoryHarness(t)
	turn := syncer.NewTurn()
	h.options = []syncer.Option{syncer.WithTurn(turn)}
	h.restart()
	first := h.syncer
	h.cfg.DataDir, h.cfg.InitialDays = t.TempDir(), 7
	_, other := h.open()
	var done <-chan store.Run
	requests := 0
	h.cloud.SetIntercept(func(string, string) (int, string) {
		if requests++; requests == 150 {
			var err error
			done, err = other.Start(t.Context(), syncer.ReasonConnect, 0)
			h.must(err)
			for !other.Running() || !turn.Wanted() {
				time.Sleep(time.Millisecond)
			}
		}
		return 0, ""
	})
	run, err := first.Sync(t.Context(), syncer.ReasonConnect, 0)
	h.must(err)
	select {
	case got := <-done:
		if got.State != store.RunOK || run.State != store.RunOK {
			t.Errorf("states = %v and %v, want ok", got.State, run.State)
		}
	default:
		t.Error("the other sync has not finished before the history")
	}
	h.wantCount(0, loading)
}

// The cloud may accept only short timespans.
func TestHistoryWithSmallChunks(t *testing.T) {
	h := newHistoryHarness(t)
	h.cloud.LimitTimespan(8 * 24 * time.Hour)
	h.cfg.InitialDays = 400
	h.restart()
	h.sync(store.RunOK)
	h.wantCount(3, "SELECT count(*) FROM sample JOIN metric ON metric.id=metric WHERE name='heart_rate.bpm'")
	h.wantCount(0, loading)
}
