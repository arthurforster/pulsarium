package cloud

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"
)

// harness counts the calls of a server that fails some times.
type harness struct {
	*Caller
	url   string
	tries int
	waits []time.Duration
}

func newHarness(t *testing.T, status, failures int) *harness {
	t.Helper()
	h := &harness{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if h.tries++; h.tries <= failures {
			w.WriteHeader(status)
		}
	}))
	t.Cleanup(server.Close)
	h.url = server.URL
	h.Caller = NewCaller(Options{
		HTTPClient: server.Client(),
		Sleep:      func(ctx context.Context, d time.Duration) error { h.waits = append(h.waits, d); return ctx.Err() },
	}, nil)
	return h
}

func (h *harness) get(ctx context.Context) error {
	return h.Retry(ctx, func() error {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, h.url, http.NoBody)
		if err != nil {
			return err
		}
		reply, err := h.Send(req)
		return errors.Join(err, reply.Refusal())
	})
}

func TestRetry(t *testing.T) {
	var transient *TransientError
	var refused *RefusedError
	for _, tt := range []struct {
		name      string
		status    int
		failures  int
		wantTries int
		wantAs    any
	}{
		{"short outage", 503, 2, 3, nil},
		{"rate limit", 429, 1, 2, nil},
		{"long outage", 500, 99, maxAttempts, &transient},
		{"bad request", 400, 99, 1, &refused},
	} {
		t.Run(tt.name, func(t *testing.T) {
			h := newHarness(t, tt.status, tt.failures)
			err := h.get(t.Context())
			if tt.wantAs == nil && err != nil || tt.wantAs != nil && !errors.As(err, tt.wantAs) {
				t.Errorf("Retry() = %v", err)
			}
			if h.tries != tt.wantTries || h.Requests() != tt.wantTries {
				t.Errorf("tries, Requests() = %d, %d, want %d", h.tries, h.Requests(), tt.wantTries)
			}
			for i, got := range h.waits {
				if limit := 2 * time.Second << (2 * i); got < limit/2 || got > limit {
					t.Errorf("wait %d = %v, want %v to %v", i, got, limit/2, limit)
				}
			}
		})
	}
}

func TestRequestBudget(t *testing.T) {
	h := newHarness(t, 0, 0)
	h.requests = maxRequests
	if err := h.get(t.Context()); !errors.Is(err, errBudget) {
		t.Errorf("Retry() = %v, want %v", err, errBudget)
	}
	h.ResetBudget()
	if err := h.get(t.Context()); err != nil {
		t.Errorf("Retry() = %v after a reset", err)
	}
}

func TestCanceled(t *testing.T) {
	h := newHarness(t, 0, 0)
	ctx, cancel := context.WithCancel(t.Context())
	err := h.Retry(ctx, func() error { cancel(); return &TransientError{} })
	if !errors.Is(err, context.Canceled) || len(h.waits) != 0 {
		t.Errorf("Retry() = %v after %d waits, want %v", err, len(h.waits), context.Canceled)
	}
}

func TestSecure(t *testing.T) {
	for address, want := range map[string]bool{
		"https://example.com/a":     true,
		"https://example.com:443/a": true,
		"http://example.com":        false,
		"https://example.com:8443":  false,
		"https://user@example.com":  false,
	} {
		u, err := url.Parse(address)
		if err != nil {
			t.Fatal(err)
		}
		if got := secure(u); got != want {
			t.Errorf("secure(%s) = %v, want %v", address, got, want)
		}
	}
}

func TestRetryAfter(t *testing.T) {
	for value, want := range map[string]time.Duration{
		"": 0, "x": 0, "-5": 0, "30": 30 * time.Second, "99999999999": maxRetryAfter, "3600": maxRetryAfter,
	} {
		if got := retryAfter(http.Header{"Retry-After": {value}}); got != want {
			t.Errorf("retryAfter(%q) = %v, want %v", value, got, want)
		}
	}
}
