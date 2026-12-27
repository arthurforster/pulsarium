package syncer_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/arthurforster/pulsarium/internal/cloud"
	"github.com/arthurforster/pulsarium/internal/huawei"
	"github.com/arthurforster/pulsarium/internal/huaweitest"
	"github.com/arthurforster/pulsarium/internal/store"
	"github.com/arthurforster/pulsarium/internal/syncer"
)

// newHuaweiHarness has an account at Huawei and none at Xiaomi.
func newHuaweiHarness(t *testing.T) (*harness, *huaweitest.Cloud) {
	t.Helper()
	h := newHarness(t)
	h.cfg.UserID, h.cfg.PassToken = "", ""
	fake := huaweitest.Start(t, h.cfg.Location, func() time.Time { return h.now }, "code", "second-code")
	h.huawei = fake.URL
	h.restart()
	h.must(h.syncer.ConnectHuawei(t.Context(), huawei.Europe, "code"))
	return h, fake
}

func (h *harness) account() syncer.Account {
	h.Helper()
	accounts, err := h.syncer.Accounts(h.Context())
	h.must(err)
	if len(accounts) != 1 {
		h.Fatalf("Accounts() = %+v, want one", accounts)
	}
	return accounts[0]
}

func TestHuawei(t *testing.T) {
	h, fake := newHuaweiHarness(t)
	night := func(end string) object {
		return object{"allSleepTime": 420, "fallAsleepTime": h.at("2026-12-24T23:10").UnixMilli(), "wakeupTime": h.at(end).UnixMilli()}
	}
	fake.AddDay(h.at("2026-12-25T00:00"), 0, object{"steps": 1200})
	fake.AddHealth(h.at("2026-12-25T00:00"), "professionalSleepTotal", "professionalSleep", night("2026-12-25T06:40"))
	for i := range 30 {
		fake.AddMinute(h.at("2026-12-20T23:50").Add(time.Duration(i)*time.Minute), 4, object{"distance": 150, "duration": 1})
	}
	fake.AddRecord(h.at("2026-12-25T07:30"), 7, "DATA_POINT_DYNAMIC_HEARTRATE", "64")
	if run := h.sync(store.RunOK); run.Requests != 13 { // A new access token, and two weeks of six streams.
		t.Errorf("Requests = %d, want 13", run.Requests)
	}
	if a := h.account(); a.Vendor != syncer.Huawei || a.UserID != huaweitest.UserID || a.Refused || a.LastError != "" {
		t.Errorf("Accounts() = %+v", a)
	}
	h.wantCount(2, "SELECT count(*) FROM sample")
	h.wantCount(1, "SELECT count(*) FROM sleep WHERE day='2026-12-25'")
	h.wantCount(1, "SELECT count(*) FROM workout WHERE day='2026-12-20' AND end-start=1800")

	// Corrections and a longer night replace the old values.
	fake.Clear()
	fake.AddDay(h.at("2026-12-25T00:00"), 0, object{"steps": 5000})
	fake.AddHealth(h.at("2026-12-25T00:00"), "professionalSleepTotal", "professionalSleep", night("2026-12-25T08:15"))
	h.restart()
	if run := h.sync(store.RunOK); run.Requests != 6+1 {
		t.Errorf("Requests = %d, want 7", run.Requests)
	}
	h.wantCount(1, "SELECT count(*) FROM sample JOIN metric ON metric.id=metric WHERE name='steps.steps' AND value=5000")
	h.wantCount(1, "SELECT count(*) FROM sleep")
	h.wantCount(1, "SELECT count(*) FROM workout") // Data that is gone at Huawei stays.
}

func TestHuaweiRefusedLogin(t *testing.T) {
	h, fake := newHuaweiHarness(t)
	h.sync(store.RunOK)
	fake.EndLogin()
	if run := h.sync(store.RunFailed); run.Error != cloud.ErrLogin.Error() {
		t.Errorf("Error = %q, want %q", run.Error, cloud.ErrLogin)
	}
	h.restart()
	requests := len(fake.Requests())
	if _, err := h.syncer.Sync(t.Context(), "test", 0); !errors.Is(err, syncer.ErrHalted) || len(fake.Requests()) != requests {
		t.Errorf("Sync() = %v after %d requests, want %v without any", err, len(fake.Requests())-requests, syncer.ErrHalted)
	}
	id := h.account().ID

	// The same account goes on after a new login.
	if err := h.syncer.ConnectHuawei(t.Context(), huawei.Europe, "wrong"); !errors.Is(err, cloud.ErrLogin) {
		t.Errorf("ConnectHuawei() = %v, want %v", err, cloud.ErrLogin)
	}
	h.must(h.syncer.ConnectHuawei(t.Context(), huawei.Europe, "second-code"))
	if a := h.account(); a.ID != id || a.Refused {
		t.Errorf("Accounts() = %+v, want %s without a refusal", a, id)
	}
	h.sync(store.RunOK)

	path := filepath.Join(h.cfg.DataDir, "huawei-"+id+".json")
	if info, err := os.Stat(path); err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("Stat() = %v, %v, want a file for the service only", info, err)
	}
	h.must(h.syncer.Disconnect(t.Context(), id))
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("Stat() = %v, want no file after Disconnect", err)
	}
	if strings.Contains(h.log.String(), "secret") || strings.Contains(h.log.String(), huaweitest.UserID) {
		t.Error("the log contains tokens or the user")
	}
}

func TestHuaweiOptionalStreams(t *testing.T) {
	h, fake := newHuaweiHarness(t)
	fake.Fail("getHealthData", `{"resultCode":30005}`) // heart rate, HRV and weight
	h.sync(store.RunOK)
	if got := h.problem("account:" + h.account().ID + ":weight"); got != "Huawei error code 30005" {
		t.Errorf("problem = %q", got)
	}
	before := len(fake.Requests())
	h.sync(store.RunOK)
	if slices.Contains(fake.Requests()[before:], "getHealthData") {
		t.Error("data that never worked was asked for again on the same day")
	}
	fake.Fail("getSportsStat", `{"resultCode":30005}`)
	if run := h.sync(store.RunPartial); run.Error != "refused: [activity]" {
		t.Errorf("Error = %q", run.Error)
	}
}

// A code works once, so it must not get lost because of a running sync.
func TestHuaweiWaitsForTheSync(t *testing.T) {
	h, fake := newHuaweiHarness(t)
	other, err := os.OpenFile(filepath.Join(h.cfg.DataDir, "sync.lock"), os.O_RDWR, 0)
	h.must(err)
	h.must(syscall.Flock(int(other.Fd()), syscall.LOCK_EX))
	ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer cancel()
	requests := len(fake.Requests())
	if err := h.syncer.ConnectHuawei(ctx, huawei.Europe, "second-code"); !errors.Is(err, context.DeadlineExceeded) || len(fake.Requests()) != requests {
		t.Errorf("ConnectHuawei() = %v, want %v and no request", err, context.DeadlineExceeded)
	}
	h.must(other.Close())
	h.must(h.syncer.ConnectHuawei(t.Context(), huawei.Europe, "second-code"))
}

func TestDamagedHuaweiLogin(t *testing.T) {
	h, _ := newHuaweiHarness(t)
	h.must(os.WriteFile(filepath.Join(h.cfg.DataDir, "huawei-"+h.account().ID+".json"), []byte("{"), 0o600))
	if err := h.syncer.Ready(t.Context()); !errors.Is(err, syncer.ErrNoAccount) {
		t.Errorf("Ready() = %v, want %v", err, syncer.ErrNoAccount)
	}
}
