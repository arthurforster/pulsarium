// Package cloud has what the clients of all vendors share: requests that only
// reach the hosts of the vendor, retries with limits, and errors that show no
// secrets.
package cloud

import (
	"context"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const (
	maxAttempts   = 4    // per request, including the first try
	maxRequests   = 5000 // per sync
	maxBody       = 32 << 20
	maxRetryAfter = 2 * time.Minute
)

// Options configure a Caller. Zero values select the real cloud, others are
// for tests.
type Options struct {
	HTTPClient *http.Client
	Sleep      func(context.Context, time.Duration) error
}

// Caller sends requests and counts them. It must not be used by several
// goroutines at the same time.
type Caller struct {
	http     *http.Client
	pause    func(context.Context, time.Duration) error
	requests int
}

// NewCaller returns a Caller that only reaches the hosts that isHost accepts.
func NewCaller(opts Options, isHost func(host string) bool) *Caller {
	c := &Caller{http: opts.HTTPClient, pause: opts.Sleep}
	if c.http == nil {
		c.http = newHTTPClient(isHost)
	}
	if c.pause == nil {
		c.pause = sleep
	}
	return c
}

func newHTTPClient(isHost func(string) bool) *http.Client {
	return &http.Client{
		Timeout: 30 * time.Second,
		Transport: allowlist{isHost, &http.Transport{
			DialContext:         (&net.Dialer{Timeout: 10 * time.Second}).DialContext,
			TLSHandshakeTimeout: 10 * time.Second,
			IdleConnTimeout:     20 * time.Second,
			MaxIdleConns:        2,
			ForceAttemptHTTP2:   true,
		}},
		// Cookies and keys must not follow a redirect to another host.
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

// allowlist refuses every request that does not go to the vendor over HTTPS.
type allowlist struct {
	isHost func(string) bool
	next   http.RoundTripper
}

func (a allowlist) RoundTrip(r *http.Request) (*http.Response, error) {
	if !secure(r.URL) || !a.isHost(strings.ToLower(r.URL.Hostname())) {
		return nil, errors.New("host does not belong to the vendor")
	}
	return a.next.RoundTrip(r)
}

func secure(u *url.URL) bool {
	return u.Scheme == "https" && u.User == nil && (u.Port() == "" || u.Port() == "443")
}

// ResetBudget starts a new count of requests, Requests returns the count.
func (c *Caller) ResetBudget() { c.requests = 0 }

// Requests returns the number of requests since the last ResetBudget.
func (c *Caller) Requests() int { return c.requests }

// Reply is an answer without a temporary problem.
type Reply struct {
	Status int
	Header http.Header
	Body   []byte
}

// Send sends a request once. An outage of the network or the server is a
// TransientError.
func (c *Caller) Send(req *http.Request) (Reply, error) {
	resp, err := c.http.Do(req)
	if err != nil {
		// url.Error prints the URL, which can contain a ticket.
		if urlErr, ok := errors.AsType[*url.Error](err); ok {
			err = urlErr.Err
		}
		return Reply{}, &TransientError{Reason: "network error: " + err.Error()}
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= http.StatusInternalServerError {
		return Reply{}, &TransientError{statusText(resp.StatusCode), retryAfter(resp.Header)}
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBody+1))
	if err != nil {
		return Reply{}, &TransientError{Reason: "response was cut off"}
	}
	if len(body) > maxBody {
		return Reply{}, &RefusedError{"response is too large"}
	}
	return Reply{resp.StatusCode, resp.Header, body}, nil
}

// Refusal returns the error for a status of 400 or more, or nil.
func (r Reply) Refusal() error {
	switch {
	case r.Status == http.StatusUnauthorized || r.Status == http.StatusForbidden:
		return ErrSession
	case r.Status >= http.StatusBadRequest:
		return &RefusedError{statusText(r.Status)}
	}
	return nil
}

func statusText(code int) string { return fmt.Sprintf("HTTP status %d", code) }

// retryAfter reads the wait that a server asks for, within limits.
func retryAfter(h http.Header) time.Duration {
	seconds, err := strconv.Atoi(h.Get("Retry-After"))
	if err != nil || seconds < 0 {
		return 0
	}
	return min(time.Duration(min(seconds, 3600))*time.Second, maxRetryAfter)
}

// Retry calls f until it succeeds, fails for good or used up its attempts. Each
// call counts as a request.
func (c *Caller) Retry(ctx context.Context, f func() error) error {
	for attempt := 1; ; attempt++ {
		if c.requests >= maxRequests {
			return errBudget
		}
		c.requests++
		err := f()
		if ctx.Err() != nil {
			return ctx.Err()
		}
		var transient *TransientError
		if !errors.As(err, &transient) || attempt == maxAttempts {
			return err
		}
		if err := c.pause(ctx, max(backoff(attempt), transient.RetryAfter)); err != nil {
			return err
		}
	}
}

// Pause waits until d is over or ctx ends.
func (c *Caller) Pause(ctx context.Context, d time.Duration) error { return c.pause(ctx, d) }

// backoff returns up to 2, 8 and 32 seconds after the first, second and third
// attempt. The random half keeps clients from retrying in step.
func backoff(attempt int) time.Duration {
	limit := 2 * time.Second << (2 * (attempt - 1))
	return limit/2 + rand.N(limit/2) //nolint:gosec // Jitter needs no secure randomness.
}

func sleep(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}
