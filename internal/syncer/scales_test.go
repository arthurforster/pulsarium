package syncer_test

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/arthurforster/pulsarium/internal/store"
	"github.com/arthurforster/pulsarium/internal/xiaomi"
	"github.com/arthurforster/pulsarium/internal/xiaomitest"
)

const ownWeights = "SELECT count(*) FROM sample JOIN metric ON metric.id=metric WHERE name='weight.weight'"

func (h *harness) weighing(account int, at string, weight any) xiaomitest.Weighing {
	h.Helper()
	return xiaomitest.Weighing{Account: account, At: h.at(at), Data: object{"weight": weight, "user": object{"accountId": account}}}
}

// problem returns why a stream does not work, or "".
func (h *harness) problem(stream string) (reason string) {
	h.Helper()
	h.must(h.store.Reader().QueryRowContext(h.Context(), "SELECT coalesce(max(error),'') FROM stream WHERE name=?", stream).Scan(&reason))
	return reason
}

func TestScales(t *testing.T) {
	for _, region := range []string{"de", "cn"} { // They have different interfaces.
		t.Run(region, func(t *testing.T) {
			h := newHarness(t)
			scale := xiaomitest.Scale{ID: "blt.3.a", Name: "Bathroom", Model: "yunmai.scales.ms104", Weighings: []xiaomitest.Weighing{
				{Account: 42, At: h.at("2026-12-24T23:30"), Data: object{"weight": "71.5", "heartRate": 64,
					"bodyResData": `{"bfp":"18.2","bmr":"1650","ma":"0"}`, "user": object{"accountId": 42}}},
				h.weighing(43, "2026-12-24T08:00", 60),
				h.weighing(0, "2026-12-24T09:00", 90),
			}}
			// More than one page.
			for day := h.at("2026-12-19T06:00"); day.Before(h.at("2026-12-24T00:00")); day = day.Add(4 * time.Hour) {
				scale.Weighings = append(scale.Weighings, h.weighing(42, day.Format("2006-01-02T15:04"), 72))
			}
			h.cloud.SetScale(region, scale)
			h.sync(store.RunOK)
			h.wantCount(30, ownWeights)
			h.wantCount(1, "SELECT count(*) FROM sample JOIN metric ON metric.id=metric WHERE name='body_fat.percentage' AND value=18.2")
			h.wantCount(1, "SELECT count(*) FROM sample JOIN metric ON metric.id=metric WHERE name='single_heart_rate.bpm' AND value=64")
			h.wantCount(0, "SELECT count(*) FROM metric WHERE name='body_age.years'") // 0 is not an age.
			h.wantCount(1, "SELECT count(*) FROM source WHERE sid='scale:"+region+":blt.3.a' AND name='Bathroom'")

			// A correction replaces the value, the overlap does not double any.
			scale.Weighings[0] = h.weighing(42, "2026-12-24T23:30", 71.9)
			h.cloud.SetScale(region, scale)
			h.sync(store.RunOK)
			h.wantCount(30, ownWeights)
			h.wantCount(1, "SELECT count(*) FROM sample WHERE value=71.9")
		})
	}
}

// A scale in the home of somebody else delivers the values of this account.
func TestSharedScale(t *testing.T) {
	h := newHarness(t)
	h.cloud.SetScale("de", xiaomitest.Scale{ID: "own", Model: "yunmai.scales.ms104", Weighings: []xiaomitest.Weighing{h.weighing(42, "2026-12-23T08:00", 71)}})
	h.cloud.SetScale("cn", xiaomitest.Scale{ID: "a", Name: "Bathroom", Model: "yunmai.scales.ms104", Shared: true, Weighings: []xiaomitest.Weighing{
		h.weighing(42, "2026-12-24T08:00", 70), h.weighing(43, "2026-12-24T09:00", 60),
	}})
	h.sync(store.RunOK)
	h.wantCount(2, ownWeights)
	h.wantCount(0, "SELECT count(*) FROM sample WHERE value=60")
	h.wantCount(1, "SELECT count(*) FROM source WHERE sid='scale:cn:a' AND name='Bathroom'")
}

// Without the list of shared homes, the own scales still work.
func TestSharedHomesRefused(t *testing.T) {
	h := newHarness(t)
	h.cloud.SetScale("de", xiaomitest.Scale{ID: "a", Model: "yunmai.scales.ms104", Weighings: []xiaomitest.Weighing{h.weighing(42, "2026-12-24T08:00", 70)}})
	h.cloud.SetIntercept(func(path, _ string) (int, string) {
		if strings.HasSuffix(path, "/gethome") {
			return 0, `{"code":-3,"message":"denied"}`
		}
		return 0, ""
	})
	h.sync(store.RunOK)
	h.wantCount(1, ownWeights)
	if got := h.problem("scales"); got != "" {
		t.Errorf("problem = %q, want none", got)
	}
}

// Problems in Xiaomi Home must not affect the data of Mi Fitness.
func TestScalesDoNotStopTheSync(t *testing.T) {
	h := newHarness(t)
	h.addHeartRate("2026-12-25T08:00", 70)
	h.cloud.RefuseHome()
	h.sync(store.RunOK)
	h.must(h.syncer.Ready(t.Context()))
	h.wantCount(1, "SELECT count(*) FROM sample")
	if got := h.problem("scales"); !strings.Contains(got, "login was refused") {
		t.Errorf("problem = %q", got)
	}
}

func TestScaleErrors(t *testing.T) {
	h := newHarness(t)
	h.cloud.SetScale("de", xiaomitest.Scale{ID: "a", Model: "yunmai.scales.ms104", Weighings: []xiaomitest.Weighing{h.weighing(42, "2026-12-24T08:00", 70)}})
	h.cloud.SetIntercept(func(path, _ string) (int, string) {
		switch {
		case strings.HasPrefix(path, "/cn/"): // no account in this region
			return 0, `{"code":-3,"message":"denied"}`
		case strings.HasSuffix(path, "/getUserDataByPage"):
			return http.StatusBadGateway, ""
		}
		return 0, ""
	})
	h.sync(store.RunOK)
	if got := h.problem("scale:de:a"); !strings.Contains(got, "502") {
		t.Errorf("problem = %q", got)
	}
	h.cloud.SetIntercept(nil)
	h.cloud.ExpireSessions()
	h.sync(store.RunOK)
	h.wantCount(1, ownWeights)
	if got := h.problem("scale:de:a"); got != "" {
		t.Errorf("problem = %q, want none", got)
	}
}

// Only other people used the scale. Their values stay out, and the user learns why.
func TestScaleOfOthers(t *testing.T) {
	h := newHarness(t)
	h.cloud.SetScale("de", xiaomitest.Scale{ID: "a", Model: "yunmai.scales.ms104", Weighings: []xiaomitest.Weighing{h.weighing(43, "2026-12-24T08:00", 60)}})
	h.sync(store.RunOK)
	h.wantCount(0, "SELECT count(*) FROM sample")
	if got := h.problem("scale:de:a"); !strings.Contains(got, "other people") {
		t.Errorf("problem = %q", got)
	}
}

// Two regions of one user lead to the same scale.
func TestScaleOnlyOncePerUser(t *testing.T) {
	h := newHarness(t)
	h.cloud.SetScale("cn", xiaomitest.Scale{ID: "a", Model: "yunmai.scales.ms103", Weighings: []xiaomitest.Weighing{h.weighing(42, "2026-12-24T08:00", 70)}})
	h.must(h.syncer.ConnectXiaomi(t.Context(), xiaomi.Credentials{UserID: "42", PassToken: token, Region: "cn"}))
	h.sync(store.RunOK)
	h.wantCount(1, ownWeights)
}

// Scheduled syncs ask every region only once a week, but known scales always.
func TestScaleSearchIsRare(t *testing.T) {
	h := newHarness(t)
	searches, weighings := 0, 0
	h.cloud.SetIntercept(func(path, _ string) (int, string) {
		if strings.HasSuffix(path, "/home/device_list") {
			searches++
		}
		if strings.HasSuffix(path, "/getUserDataByPage") {
			weighings++
		}
		return 0, ""
	})
	h.cloud.SetScale("de", xiaomitest.Scale{ID: "a", Model: "yunmai.scales.ms104"})
	for range 2 {
		h.later(time.Hour)
		_, err := h.syncer.Sync(t.Context(), "schedule", 0)
		h.must(err)
	}
	if searches != 6 || weighings != 2 {
		t.Errorf("%d searches and %d requests for weighings, want 6 and 2", searches, weighings)
	}
}
