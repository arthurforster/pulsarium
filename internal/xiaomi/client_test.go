package xiaomi

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/arthurforster/pulsarium/internal/cloud"

	"github.com/arthurforster/pulsarium/internal/xiaomitest"
)

const token = "secret-token"

type harness struct {
	cloud  *xiaomitest.Cloud
	client *Client
	cred   Credentials
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	h := &harness{cloud: xiaomitest.Start(t, token), cred: Credentials{UserID: "42", PassToken: token}}
	h.client = New(Options{
		Load:     func() (Credentials, error) { return h.cred, nil },
		Save:     func(c Credentials) error { h.cred = c; return nil },
		LoginURL: h.cloud.LoginURL(), DataURL: h.cloud.URL(),
		HTTPClient: &http.Client{Timeout: 5 * time.Second},
		Sleep:      func(ctx context.Context, _ time.Duration) error { return ctx.Err() },
	})
	return h
}

func (h *harness) fetch(ctx context.Context) ([]Item, error) {
	return h.client.FitnessData(ctx, "heart_rate", time.Unix(0, 0), time.Unix(2e9, 0))
}

func TestIsHost(t *testing.T) {
	for host, want := range map[string]bool{
		"account.xiaomi.com":              true,
		"de.hlth.io.mi.com":               true,
		"sts-hlth.io.mi.com":              true,
		"account.xiaomi.com.evil.example": false,
		"evilaccount.xiaomi.com":          false,
		"evilio.mi.com":                   false,
		"127.0.0.1":                       false,
	} {
		if got := isHost(host); got != want {
			t.Errorf("isHost(%s) = %v, want %v", host, got, want)
		}
	}
}

func TestDefaultClientBlocksOtherHosts(t *testing.T) {
	c := New(Options{
		Load:     func() (Credentials, error) { return Credentials{"42", token, "de"}, nil },
		LoginURL: "https://example.com/?ticket=" + token,
		Sleep:    func(context.Context, time.Duration) error { return nil },
	})
	err := c.Login(t.Context())
	if err == nil || !strings.Contains(err.Error(), "does not belong to the vendor") {
		t.Errorf("Login() = %v, want a blocked host", err)
	}
	if err != nil && strings.Contains(err.Error(), token) {
		t.Errorf("Login() = %q, shows a secret", err)
	}
}

func TestDataHost(t *testing.T) {
	for region, want := range map[string]string{"de": "de.hlth.io.mi.com", "cn": "hlth.io.mi.com"} {
		if got := dataHost(region); got != want {
			t.Errorf("dataHost(%q) = %q, want %q", region, got, want)
		}
	}
}

func TestPaging(t *testing.T) {
	h := newHarness(t)
	h.cloud.SetPageSize(7)
	for i := range 50 {
		h.cloud.Add("heart_rate", "band", time.Unix(1.7e9+int64(i), 0), map[string]int{"bpm": 60})
	}
	items, err := h.fetch(t.Context())
	if err != nil || len(items) != 50 {
		t.Errorf("FitnessData() = %d items, %v, want 50, nil", len(items), err)
	}
	if logins, requests := h.cloud.Counts(); logins != 1 || requests != 8 {
		t.Errorf("logins, requests = %d, %d, want 1, 8", logins, requests)
	}
}

func TestBrokenCursor(t *testing.T) {
	h := newHarness(t)
	h.cloud.SetIntercept(func(string, string) (int, string) {
		return 0, `{"code":0,"result":{"data_list":[],"has_more":true,"next_key":"same"}}`
	})
	_, err := h.fetch(t.Context())
	if _, ok := errors.AsType[*cloud.RefusedError](err); !ok {
		t.Errorf("FitnessData() = %v, want a RefusedError", err)
	}
}

func TestDevices(t *testing.T) {
	devices, err := newHarness(t).client.Devices(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if want := (Device{ID: "band", Name: "Test Band", Model: "test.band"}); len(devices) != 2 || devices[0] != want {
		t.Errorf("Devices() = %v, want %v first of 2", devices, want)
	}
}

func TestLogin(t *testing.T) {
	t.Run("refused", func(t *testing.T) {
		h := newHarness(t)
		h.cloud.SetToken("other")
		if err := h.client.Login(t.Context()); !errors.Is(err, cloud.ErrLogin) {
			t.Errorf("Login() = %v, want %v", err, cloud.ErrLogin)
		}
		if logins, _ := h.cloud.Counts(); logins != 1 {
			t.Errorf("logins = %d, want 1", logins)
		}
	})
	t.Run("renewed token", func(t *testing.T) {
		h := newHarness(t)
		h.cloud.RenewToken("renewed")
		if err := h.client.Login(t.Context()); err != nil {
			t.Fatal(err)
		}
		if h.cred.PassToken != "renewed" || h.cred.UserID != "42" {
			t.Errorf("saved credentials = %+v", h.cred)
		}
	})
	t.Run("expired session", func(t *testing.T) {
		h := newHarness(t)
		if err := h.client.Login(t.Context()); err != nil {
			t.Fatal(err)
		}
		h.cloud.ExpireSessions()
		if _, err := h.fetch(t.Context()); !errors.Is(err, cloud.ErrSession) {
			t.Errorf("FitnessData() = %v, want %v", err, cloud.ErrSession)
		}
	})
}
