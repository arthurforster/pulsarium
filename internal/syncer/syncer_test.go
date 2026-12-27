package syncer_test

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/arthurforster/pulsarium/internal/cloud"

	"github.com/arthurforster/pulsarium/internal/config"
	"github.com/arthurforster/pulsarium/internal/huawei"
	"github.com/arthurforster/pulsarium/internal/localtime"
	"github.com/arthurforster/pulsarium/internal/store"
	"github.com/arthurforster/pulsarium/internal/syncer"
	"github.com/arthurforster/pulsarium/internal/xiaomi"
	"github.com/arthurforster/pulsarium/internal/xiaomitest"
)

const token = "secret-pass-token"

type object = map[string]any

// harness connects a Syncer to an artificial cloud and a clock.
type harness struct {
	*testing.T
	cloud   *xiaomitest.Cloud
	huawei  string // address of another cloud
	cfg     config.Config
	store   *store.Store
	syncer  *syncer.Syncer
	now     time.Time
	waits   int
	options []syncer.Option
	log     bytes.Buffer
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	loc, err := time.LoadLocation("Europe/Berlin")
	if err != nil {
		t.Fatal(err)
	}
	h := &harness{T: t, cloud: xiaomitest.Start(t, token), cfg: config.Config{
		Region: "de", UserID: "42", PassToken: token, DataDir: t.TempDir(), Location: loc,
		InitialDays: 7, OverlapDays: 3, DeepDays: 30, MinInterval: 15 * time.Minute, BackupKeep: 2,
	}}
	h.now = h.at("2026-12-25T09:00")
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&h.log, nil)))
	t.Cleanup(func() { slog.SetDefault(old) })
	h.restart()
	return h
}

// restart opens the data directory again, as after a crash.
func (h *harness) restart() {
	h.Helper()
	h.store, h.syncer = h.open()
}

func (h *harness) open() (*store.Store, *syncer.Syncer) {
	h.Helper()
	st, err := store.Open(h.Context(), h.cfg.DataDir)
	h.must(err)
	h.Cleanup(func() { _ = st.Close() })
	return st, syncer.New(h.cfg, st, append([]syncer.Option{
		syncer.WithClock(func() time.Time { return h.now }),
		syncer.WithHuawei(func(o *huawei.Options) {
			o.URL, o.Now = h.huawei, func() time.Time { return h.now }
			o.HTTPClient = &http.Client{Timeout: 5 * time.Second}
		}),
		syncer.WithXiaomi(func(o *xiaomi.Options) {
			o.LoginURL, o.DataURL = h.cloud.LoginURL(), h.cloud.URL()
			o.HTTPClient = &http.Client{Timeout: 5 * time.Second}
			o.Sleep = func(ctx context.Context, _ time.Duration) error { h.waits++; return ctx.Err() }
		}),
	}, h.options...)...)
}

func (h *harness) must(err error) {
	h.Helper()
	if err != nil {
		h.Fatal(err)
	}
}

func (h *harness) at(s string) time.Time {
	h.Helper()
	t, err := time.ParseInLocation("2006-01-02T15:04", s, h.cfg.Location)
	h.must(err)
	return t
}

func (h *harness) later(d time.Duration) { h.now = h.now.Add(d) }

// sync runs a sync an hour after the last one and checks its state.
func (h *harness) sync(want store.RunState) store.Run {
	h.Helper()
	h.later(time.Hour)
	run, err := h.syncer.Sync(h.Context(), "test", 0)
	h.must(err)
	if run.State != want {
		h.Fatalf("sync = %+v, want state %s", run, want)
	}
	return run
}

func (h *harness) wantCount(want int64, query string) {
	h.Helper()
	var got int64
	h.must(h.store.Reader().QueryRowContext(h.Context(), query).Scan(&got))
	if got != want {
		h.Errorf("%s = %d, want %d", query, got, want)
	}
}

func (h *harness) wantLogins(want int) {
	h.Helper()
	if got, _ := h.cloud.Counts(); got != want {
		h.Errorf("logins = %d, want %d", got, want)
	}
}

func (h *harness) addHeartRate(at string, bpm int) {
	h.cloud.Add("heart_rate", "band", h.at(at), object{"bpm": bpm})
}

func (h *harness) addNight(start, end string) {
	h.cloud.Add("sleep", "band", h.at(end), object{"bedtime": h.at(start).Unix(), "wake_up_time": h.at(end).Unix(), "duration": 400})
}

func TestFullSync(t *testing.T) {
	h := newHarness(t)
	h.cloud.Fill(h.now.AddDate(0, 0, -7), h.now, h.cfg.Location)
	if run := h.sync(store.RunOK); run.Changed == 0 || run.Requests == 0 {
		t.Errorf("run = %+v, want changes and requests", run)
	}
	for _, table := range []string{"sample", "sleep", "workout", "daily", "source"} {
		var n int
		h.must(h.store.Reader().QueryRowContext(t.Context(), "SELECT count(*) FROM "+table).Scan(&n))
		if n == 0 {
			t.Errorf("table %s is empty", table)
		}
	}
	h.wantCount(0, "SELECT count(*) FROM stream WHERE error IS NOT NULL OR unreadable>0")
	files, err := filepath.Glob(filepath.Join(h.cfg.DataDir, "backup", "*.db"))
	if err != nil || len(files) != 1 {
		t.Errorf("backups after the weekly sync = %v, %v, want 1", files, err)
	}
	if run := h.sync(store.RunOK); run.Changed != 0 {
		t.Errorf("Changed = %d for the same data, want 0", run.Changed)
	}
}

func TestDuplicatesAndCorrections(t *testing.T) {
	h := newHarness(t)
	h.addHeartRate("2026-12-25T08:00", 70)
	h.addHeartRate("2026-12-25T08:00", 70)
	h.addNight("2026-12-24T23:00", "2026-12-25T06:00")
	h.sync(store.RunOK)
	h.wantCount(1, "SELECT count(*) FROM sample")

	// A corrected heart rate, and a night with another start and end.
	h.cloud.Clear("heart_rate")
	h.cloud.Clear("sleep")
	h.addHeartRate("2026-12-25T08:00", 75)
	h.addNight("2026-12-24T22:45", "2026-12-25T06:40")
	h.sync(store.RunOK)
	h.wantCount(1, "SELECT count(*) FROM sample")
	h.wantCount(75, "SELECT value FROM sample")
	h.wantCount(1, "SELECT count(*) FROM sleep")
	h.wantCount(h.at("2026-12-24T22:45").Unix(), "SELECT start FROM sleep")

	// The cloud lists the old and the new version together.
	h.addNight("2026-12-24T23:00", "2026-12-25T06:00")
	if run := h.sync(store.RunOK); run.Changed != 0 {
		t.Errorf("Changed = %d, want 0", run.Changed)
	}
	h.wantCount(h.at("2026-12-24T22:45").Unix(), "SELECT start FROM sleep")
}

func TestLateUploads(t *testing.T) {
	h := newHarness(t)
	h.addHeartRate("2026-12-25T08:00", 70)
	h.sync(store.RunOK)

	h.addHeartRate("2026-12-23T12:00", 65) // within the overlap
	h.sync(store.RunOK)
	h.wantCount(2, "SELECT count(*) FROM sample")

	h.addHeartRate("2026-12-05T12:00", 66) // found by the weekly sync only
	h.sync(store.RunOK)
	h.wantCount(2, "SELECT count(*) FROM sample")
	h.later(7 * 24 * time.Hour)
	h.sync(store.RunOK)
	h.wantCount(3, "SELECT count(*) FROM sample")
}

func TestRequestedDays(t *testing.T) {
	h := newHarness(t)
	h.addHeartRate("2026-11-01T12:00", 60)
	h.sync(store.RunOK)
	h.wantCount(0, "SELECT count(*) FROM sample")
	h.later(time.Hour)
	if run, err := h.syncer.Sync(t.Context(), "test", 60); err != nil || run.Changed != 1 {
		t.Errorf("Sync(60 days) = %+v, %v, want 1 change", run, err)
	}
}

func TestLastingOutage(t *testing.T) {
	h := newHarness(t)
	h.addHeartRate("2026-12-25T08:00", 70)
	h.sync(store.RunOK)
	var before int64
	h.must(h.store.Reader().QueryRowContext(t.Context(), "SELECT synced_until FROM stream WHERE name='sleep'").Scan(&before))

	h.addHeartRate("2026-12-25T09:30", 71)
	tries := 0
	h.cloud.SetIntercept(func(_, key string) (int, string) {
		if key == "sleep" {
			tries++
			return http.StatusInternalServerError, ""
		}
		if tries > 0 {
			t.Errorf("request for %s after the outage", key)
		}
		return 0, ""
	})
	h.sync(store.RunFailed)
	if tries != 4 {
		t.Errorf("tries = %d, want 4", tries)
	}
	// What came before stays. The mark of the failed stream does not move.
	h.wantCount(2, "SELECT count(*) FROM sample")
	h.wantCount(before, "SELECT synced_until FROM stream WHERE name='sleep'")
}

func TestRefusedStreams(t *testing.T) {
	h := newHarness(t)
	asked, refuseCore := 0, false
	h.cloud.SetIntercept(func(_, key string) (int, string) {
		switch {
		case key == "pai":
			asked++
			return 0, `{"code":-6,"message":"unauthorized"}` // although the session works
		case key == "spo2" && refuseCore:
			return 0, `{"code":7,"message":"x"}`
		}
		return 0, ""
	})
	h.sync(store.RunOK)
	h.sync(store.RunOK)
	if asked != 2 { // twice in the first sync, the second time with a new session
		t.Errorf("requests for an optional refused stream = %d, want 2", asked)
	}
	refuseCore = true
	if run := h.sync(store.RunPartial); !strings.Contains(run.Error, "spo2") {
		t.Errorf("Error = %q, want the refused stream", run.Error)
	}
	h.later(7 * 24 * time.Hour)
	h.sync(store.RunPartial)
	if asked <= 2 {
		t.Error("the weekly sync did not try the refused stream again")
	}
}

func TestRefusedDeviceList(t *testing.T) {
	h := newHarness(t)
	h.addHeartRate("2026-12-25T08:00", 70)
	h.cloud.SetIntercept(func(path, _ string) (int, string) {
		if strings.HasSuffix(path, "/get_source_list") {
			return http.StatusUnauthorized, ""
		}
		return 0, ""
	})
	h.sync(store.RunOK)
	h.wantCount(1, "SELECT count(*) FROM sample")
}

func TestUnreadableRecords(t *testing.T) {
	h := newHarness(t)
	h.addHeartRate("2026-12-25T08:00", 70)
	for _, key := range []string{"heart_rate", "sleep", xiaomitest.WorkoutKey, xiaomitest.ReportKey("sleep")} {
		h.cloud.Add(key, "band", h.at("2026-12-25T07:00"), 7)
	}
	h.sync(store.RunOK)
	h.wantCount(1, "SELECT count(*) FROM sample")
	h.wantCount(4, "SELECT sum(unreadable) FROM stream")
}

func TestSessionRenewal(t *testing.T) {
	h := newHarness(t)
	h.cloud.RenewToken("renewed-token")
	h.sync(store.RunOK)
	h.sync(store.RunOK)
	h.wantLogins(1) // The session is used again.
	path := filepath.Join(h.cfg.DataDir, "token.json")
	if info, err := os.Stat(path); err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("Stat(token.json) = %v, %v, want mode 0600", info, err)
	}
	h.cloud.ExpireSessions()
	h.sync(store.RunOK)
	h.wantLogins(2)

	h.restart() // The new process uses the renewed token.
	h.sync(store.RunOK)

	// Another process renews the token while this one keeps running.
	_, other := h.open()
	h.cloud.RenewToken("third-token")
	h.cloud.ExpireSessions()
	h.later(time.Hour)
	if run, err := other.Sync(t.Context(), "test", 0); err != nil || run.State != store.RunOK {
		t.Fatalf("Sync() = %+v, %v", run, err)
	}
	h.cloud.ExpireSessions()
	h.sync(store.RunOK)
}

func TestRefusedLogin(t *testing.T) {
	h := newHarness(t)
	h.addHeartRate("2026-12-25T08:00", 70)
	h.sync(store.RunOK)
	h.cloud.SetToken("new-token")
	h.cloud.ExpireSessions()
	if run := h.sync(store.RunFailed); run.Error != cloud.ErrLogin.Error() {
		t.Errorf("Error = %q, want %q", run.Error, cloud.ErrLogin)
	}
	if h.waits != 0 {
		t.Errorf("waits = %d, want no retry", h.waits)
	}

	// Not even a restart sends another request.
	logins, requests := h.cloud.Counts()
	h.restart()
	h.later(time.Hour)
	if _, err := h.syncer.Sync(t.Context(), "test", 0); !errors.Is(err, syncer.ErrHalted) {
		t.Errorf("Sync() = %v, want %v", err, syncer.ErrHalted)
	}
	if l, r := h.cloud.Counts(); l != logins || r != requests {
		t.Errorf("a stopped service sent requests")
	}
	h.must(h.syncer.Resume(t.Context()))
	h.must(h.syncer.Ready(t.Context()))
	h.sync(store.RunFailed) // The old token is still wrong.

	h.cfg.PassToken = "new-token"
	h.restart()
	h.sync(store.RunOK)
	for _, secret := range []string{token, "new-token", "secret-ticket"} {
		if strings.Contains(h.log.String(), secret) {
			t.Errorf("the log contains %q", secret)
		}
	}
}

func TestConnect(t *testing.T) {
	h := newHarness(t)
	h.must(h.syncer.Disconnect(t.Context(), ""))
	h.restart()
	if _, err := h.syncer.Sync(t.Context(), "test", 0); !errors.Is(err, syncer.ErrNoAccount) {
		t.Errorf("Sync() = %v, want %v although the configuration has an account", err, syncer.ErrNoAccount)
	}
	if err := h.syncer.ConnectXiaomi(t.Context(), xiaomi.Credentials{UserID: "7", PassToken: "wrong", Region: "de"}); !errors.Is(err, cloud.ErrLogin) {
		t.Errorf("Connect() = %v, want %v", err, cloud.ErrLogin)
	}
	if accounts, err := h.syncer.Accounts(t.Context()); err != nil || len(accounts) != 0 {
		t.Errorf("Accounts() = %+v, %v, want none", accounts, err)
	}

	// The configured account comes back in its old place.
	h.must(h.syncer.ConnectXiaomi(t.Context(), xiaomi.Credentials{UserID: "42", PassToken: token, Region: "de"}))
	accounts, err := h.syncer.Accounts(t.Context())
	if err != nil || len(accounts) != 1 || accounts[0].ID != "" {
		t.Errorf("Accounts() = %+v, %v", accounts, err)
	}
	h.restart()
	h.sync(store.RunOK)

	// A change of the configuration wins.
	h.cfg.UserID = "43"
	h.restart()
	if accounts, err := h.syncer.Accounts(t.Context()); err != nil || accounts[0].UserID != "43" {
		t.Errorf("Accounts() = %+v, %v, want the configured one", accounts, err)
	}
}

func TestSeveralAccounts(t *testing.T) {
	h := newHarness(t)
	h.addHeartRate("2026-12-25T08:00", 70)
	h.sync(store.RunOK)

	// Both accounts see the same artificial data, with the same source IDs.
	china := xiaomi.Credentials{UserID: "42", PassToken: token, Region: "cn"}
	h.must(h.syncer.ConnectXiaomi(t.Context(), china))
	h.must(h.syncer.ConnectXiaomi(t.Context(), china)) // renews it
	h.restart()
	accounts, err := h.syncer.Accounts(t.Context())
	h.must(err)
	if len(accounts) != 2 || accounts[0].Region != "de" || accounts[1].Region != "cn" || accounts[1].ID == "" {
		t.Fatalf("Accounts() = %+v, want de and cn", accounts)
	}
	// A new account does not have to wait.
	run, err := h.syncer.Sync(t.Context(), syncer.ReasonConnect, 0)
	if err != nil || run.State != store.RunOK {
		t.Fatalf("Sync() = %+v, %v", run, err)
	}
	h.wantCount(2, "SELECT count(*) FROM sample")
	h.wantCount(2, "SELECT count(DISTINCT src) FROM sample")

	// The refusal of one account does not stop the other one.
	h.cloud.SetToken("new-token")
	h.cloud.ExpireSessions()
	h.must(h.syncer.ConnectXiaomi(t.Context(), xiaomi.Credentials{UserID: "42", PassToken: "new-token", Region: "cn"}))
	h.addHeartRate("2026-12-25T09:00", 71)
	h.sync(store.RunPartial)
	h.wantCount(3, "SELECT count(*) FROM sample")
	accounts, err = h.syncer.Accounts(t.Context())
	h.must(err)
	if !accounts[0].Refused || accounts[0].LastError == "" || accounts[1].Refused || accounts[1].LastError != "" {
		t.Errorf("Accounts() = %+v, want only the first one refused", accounts)
	}
	h.sync(store.RunOK)

	h.must(h.syncer.Disconnect(t.Context(), accounts[1].ID))
	h.must(h.syncer.Disconnect(t.Context(), "unknown"))
	h.restart()
	if _, err := h.syncer.Sync(t.Context(), "test", 0); !errors.Is(err, syncer.ErrHalted) {
		t.Errorf("Sync() = %v, want %v", err, syncer.ErrHalted)
	}
	h.wantCount(3, "SELECT count(*) FROM sample") // The data stays.
}

func TestNoAccount(t *testing.T) {
	h := newHarness(t)
	h.cfg.PassToken = ""
	h.restart()
	if _, err := h.syncer.Sync(t.Context(), "test", 0); !errors.Is(err, syncer.ErrNoAccount) {
		t.Errorf("Sync() = %v, want %v", err, syncer.ErrNoAccount)
	}
	h.wantLogins(0)
}

func TestStoppedDuringSync(t *testing.T) {
	h := newHarness(t)
	h.addHeartRate("2026-12-25T08:00", 70)
	h.cloud.Add("steps", "band", h.at("2026-12-25T08:00"), object{"steps": 5})
	ctx, stop := context.WithCancel(t.Context())
	h.cloud.SetIntercept(func(_, key string) (int, string) {
		if key == "steps" {
			stop()
		}
		return 0, ""
	})
	run, err := h.syncer.Sync(ctx, "test", 0)
	if err != nil || run.State != store.RunInterrupted {
		t.Fatalf("Sync() = %+v, %v, want %s", run, err, store.RunInterrupted)
	}
	h.wantCount(1, "SELECT count(*) FROM sample") // Finished streams stay.
	h.cloud.SetIntercept(nil)

	// A power cut: the run is still marked as running.
	h.later(time.Hour)
	_, err = h.store.BeginRun(t.Context(), "test", h.now, 0)
	h.must(err)
	h.restart()
	h.sync(store.RunOK)
	h.wantCount(0, "SELECT count(*) FROM sync_run WHERE state='running'")
	h.wantCount(2, "SELECT count(*) FROM sample")
}

func TestNeverTwoSyncs(t *testing.T) {
	h := newHarness(t)
	_, other := h.open() // like a second process
	entered, hold := make(chan struct{}), make(chan struct{})
	var once sync.Once
	h.cloud.SetIntercept(func(string, string) (int, string) {
		once.Do(func() { close(entered); <-hold })
		return 0, ""
	})
	done, err := h.syncer.Start(t.Context(), "test", 0)
	h.must(err)
	<-entered
	for _, s := range []*syncer.Syncer{h.syncer, other} {
		if _, err := s.Start(t.Context(), "test", 0); !errors.Is(err, syncer.ErrBusy) {
			t.Errorf("second Start() = %v, want %v", err, syncer.ErrBusy)
		}
	}
	close(hold)
	h.syncer.Wait()
	if run := <-done; run.State != store.RunOK {
		t.Errorf("run = %+v, want ok", run)
	}
	var soon *store.TooSoonError
	if _, err := other.Sync(t.Context(), "test", 0); !errors.As(err, &soon) {
		t.Errorf("Sync() = %v, want a TooSoonError", err)
	}
}

func TestDatabaseFailure(t *testing.T) {
	h := newHarness(t)
	h.addHeartRate("2026-12-25T08:00", 70)
	h.cloud.SetIntercept(func(_, key string) (int, string) {
		if key == "heart_rate" {
			h.must(h.store.Close())
		}
		return 0, ""
	})
	h.sync(store.RunFailed)
}

// The bubble has its own clock, which starts at 2000-01-01 00:00 UTC.
func TestRunSchedule(t *testing.T) {
	dir := t.TempDir()
	synctest.Test(t, func(t *testing.T) {
		schedule, err := localtime.ParseSchedule("07:30,22:30", time.UTC)
		if err != nil {
			t.Fatal(err)
		}
		st, err := store.Open(t.Context(), dir)
		if err != nil {
			t.Fatal(err)
		}
		defer st.Close()
		cloud := xiaomitest.New("http://cloud.test", token)
		s := syncer.New(config.Config{
			UserID: "42", PassToken: token, DataDir: dir, Location: time.UTC, Schedule: schedule,
			InitialDays: 1, OverlapDays: 1, DeepDays: 1, MinInterval: 15 * time.Minute,
		}, st, syncer.WithXiaomi(func(o *xiaomi.Options) {
			o.LoginURL, o.DataURL, o.HTTPClient = cloud.LoginURL(), cloud.URL(), &http.Client{Transport: cloud}
		}))
		ctx, cancel := context.WithCancel(t.Context())
		var wg sync.WaitGroup
		wg.Go(func() { s.RunSchedule(ctx) })
		time.Sleep(24 * time.Hour)
		cancel()
		wg.Wait()

		rows, err := st.Reader().QueryContext(t.Context(), "SELECT reason, started, state FROM sync_run ORDER BY id")
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		var got []string
		for rows.Next() {
			var reason, state string
			var started int64
			if err := rows.Scan(&reason, &started, &state); err != nil {
				t.Fatal(err)
			}
			at := time.Unix(started, 0).UTC()
			if late := at.Sub(at.Truncate(30 * time.Minute)); late > 3*time.Minute {
				t.Errorf("sync at %v, want at most 3 minutes after a scheduled time", at)
			}
			got = append(got, reason+" "+at.Truncate(30*time.Minute).Format("15:04")+" "+state)
		}
		if err := rows.Err(); err != nil {
			t.Fatal(err)
		}
		if want := "catch-up 00:00 ok, schedule 07:30 ok, schedule 22:30 ok"; strings.Join(got, ", ") != want {
			t.Errorf("syncs = %v, want %s", got, want)
		}
	})
}
