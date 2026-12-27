package mcpserver_test

import (
	"context"
	"encoding/base64"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/auth"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/modelcontextprotocol/go-sdk/oauthex"

	"github.com/arthurforster/pulsarium/internal/config"
	"github.com/arthurforster/pulsarium/internal/mcpserver"
	"github.com/arthurforster/pulsarium/internal/oauth"
	"github.com/arthurforster/pulsarium/internal/people"
	"github.com/arthurforster/pulsarium/internal/syncer"
	"github.com/arthurforster/pulsarium/internal/xiaomi"
	"github.com/arthurforster/pulsarium/internal/xiaomitest"
)

var token = strings.Repeat("x", config.MinTokenLength)

type client struct {
	*testing.T
	url    string
	token  string
	people *people.Registry
	apps   *oauth.Server
}

func start(t *testing.T, passToken string) (*client, *xiaomitest.Cloud) {
	t.Helper()
	cloud := xiaomitest.Start(t, "pass")
	cfg := config.Config{UserID: "42", PassToken: passToken, DataDir: t.TempDir(), Location: time.UTC,
		InitialDays: 7, OverlapDays: 3, DeepDays: 30, MinInterval: 15 * time.Minute, MCPToken: token}
	reg, err := people.Open(t.Context(), cfg, syncer.WithXiaomi(func(o *xiaomi.Options) {
		o.LoginURL, o.DataURL, o.HTTPClient = cloud.LoginURL(), cloud.URL(), &http.Client{Timeout: 5 * time.Second}
	}))
	if err != nil {
		t.Fatal(err)
	}
	apps := oauth.New(reg, time.Now)
	web := httptest.NewServer(mcpserver.NewHandler("test", reg, apps, func(context.Context) error { return nil }, apps.Register))
	t.Cleanup(func() {
		web.Close()
		_ = reg.Close()
	})
	return &client{T: t, url: web.URL, token: token, people: reg, apps: apps}, cloud
}

func (c *client) post(auth, body string) (status int, answer string) {
	c.Helper()
	req, err := http.NewRequestWithContext(c.Context(), http.MethodPost, c.url+"/mcp", strings.NewReader(body))
	if err != nil {
		c.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	if auth != "" {
		req.Header.Set("Authorization", auth)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		c.Fatal(err)
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(resp.Body)
	if err != nil {
		c.Fatal(err)
	}
	return resp.StatusCode, string(b)
}

func (c *client) call(tool, args string) (answer string, isError bool) {
	c.Helper()
	status, body := c.post("Bearer "+c.token,
		`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"`+tool+`","arguments":`+args+`}}`)
	if status != http.StatusOK {
		c.Fatalf("%s: status %d: %s", tool, status, body)
	}
	return body, strings.Contains(body, `"isError":true`)
}

func TestAuthorization(t *testing.T) {
	c, _ := start(t, "pass")
	const list = `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`
	for auth, want := range map[string]int{
		"":                      http.StatusUnauthorized,
		"Bearer":                http.StatusUnauthorized,
		"Bearer wrong":          http.StatusUnauthorized,
		"Basic " + token:        http.StatusUnauthorized,
		"Bearer " + token + "x": http.StatusUnauthorized,
		"Bearer " + token[1:]:   http.StatusUnauthorized,
		token:                   http.StatusUnauthorized,
		"Bearer " + token:       http.StatusOK,
		"bearer " + token:       http.StatusOK,
		base64.StdEncoding.EncodeToString([]byte(token)): http.StatusUnauthorized,
	} {
		if got, _ := c.post(auth, list); got != want {
			t.Errorf("Authorization %q: status %d, want %d", auth, got, want)
		}
	}
}

// TestSDKClient connects with the client of the SDK, which follows the same
// specification as Claude.
func TestSDKClient(t *testing.T) {
	c, _ := start(t, "pass")
	login := func(ctx context.Context, args *auth.AuthorizationArgs) (*auth.AuthorizationResult, error) {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, args.URL, http.NoBody)
		if err != nil {
			return nil, err
		}
		asked, err := c.apps.Parse(req)
		if err != nil {
			return nil, err
		}
		back, err := url.Parse(c.apps.Allow(asked, c.people.Owner()))
		if err != nil {
			return nil, err
		}
		q := back.Query()
		return &auth.AuthorizationResult{Code: q.Get("code"), State: q.Get("state"), Iss: q.Get("iss")}, nil
	}
	const redirect = "http://localhost:3118/callback"
	handler, err := auth.NewAuthorizationCodeHandler(&auth.AuthorizationCodeHandlerConfig{
		RedirectURL: redirect, AuthorizationCodeFetcher: login,
		DynamicClientRegistrationConfig: &auth.DynamicClientRegistrationConfig{
			Metadata: &oauthex.ClientRegistrationMetadata{ClientName: "test", RedirectURIs: []string{redirect}},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	session, err := mcp.NewClient(&mcp.Implementation{Name: "test"}, nil).Connect(t.Context(),
		&mcp.StreamableClientTransport{Endpoint: c.url + "/mcp", OAuthHandler: handler, DisableStandaloneSSE: true}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	if tools, err := session.ListTools(t.Context(), nil); err != nil || len(tools.Tools) == 0 {
		t.Errorf("tools = %v, %v", tools, err)
	}
}

func TestLargeBody(t *testing.T) {
	c, _ := start(t, "pass")
	if status, _ := c.post("Bearer "+token, `{"x":"`+strings.Repeat("x", 100<<10)+`"}`); status < 400 {
		t.Errorf("status = %d, want an error", status)
	}
}

func TestReadingNeverContactsTheCloud(t *testing.T) {
	c, cloud := start(t, "pass")
	for tool, args := range map[string]string{
		"status": `{}`, "summary": `{}`, "daily_overview": `{}`, "sleep": `{}`, "workouts": `{}`, "timeseries": `{"metric":"heart_rate"}`,
	} {
		if answer, isError := c.call(tool, args); isError || !strings.Contains(answer, "data_status") {
			t.Errorf("%s: %s", tool, answer)
		}
	}
	if logins, requests := cloud.Counts(); logins+requests != 0 {
		t.Errorf("logins, requests = %d, %d, want none", logins, requests)
	}
	if answer, isError := c.call("timeseries", `{"metric":"nonsense"}`); !isError {
		t.Errorf("unknown metric: %s", answer)
	}
}

func TestSyncNow(t *testing.T) {
	c, cloud := start(t, "pass")
	at := time.Now().Add(-time.Hour).UTC().Truncate(time.Minute)
	cloud.Add("heart_rate", "band", at, map[string]int{"bpm": 70})
	if answer, isError := c.call("sync_now", `{"days":91}`); !isError {
		t.Errorf("91 days: %s", answer)
	}
	if answer, isError := c.call("sync_now", `{}`); isError || !strings.Contains(answer, `\"state\":\"ok\"`) {
		t.Errorf("first sync: %s", answer)
	}
	if answer, isError := c.call("sync_now", `{}`); !isError || !strings.Contains(answer, "too soon") {
		t.Errorf("second sync: %s", answer)
	}
	answer, _ := c.call("timeseries", `{"metric":"heart_rate","resolution":"raw"}`)
	if want := at.Format("2006-01-02T15:04Z") + `\",70`; !strings.Contains(answer, want) {
		t.Errorf("timeseries: %s, want %s", answer, want)
	}
}

func TestConnectDevice(t *testing.T) {
	c, _ := start(t, "pass")
	answer, isError := c.call("connect_device", `{}`)
	_, link, _ := strings.Cut(answer, `\"url\":\"`)
	link, _, _ = strings.Cut(link, `\"`)
	if isError || !strings.HasPrefix(link, c.url+"/connect/") || strings.Contains(answer, token) {
		t.Fatalf("connect_device: %s", answer)
	}
}

func TestRefusedLogin(t *testing.T) {
	c, _ := start(t, "wrong")
	if answer, isError := c.call("sync_now", `{}`); !isError {
		t.Errorf("sync_now: %s", answer)
	}
	if answer, _ := c.call("status", `{}`); !strings.Contains(answer, "connect the account again") {
		t.Errorf("status: %s, want a hint", answer)
	}
}

func TestHealth(t *testing.T) {
	for _, tt := range []struct {
		err  error
		want int
	}{{nil, http.StatusNoContent}, {errors.New("broken"), http.StatusServiceUnavailable}} {
		w := httptest.NewRecorder()
		handler := mcpserver.NewHandler("test", nil, nil, func(context.Context) error { return tt.err })
		handler.ServeHTTP(w, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/healthz", http.NoBody))
		if w.Code != tt.want {
			t.Errorf("healthy = %v: status %d, want %d", tt.err, w.Code, tt.want)
		}
	}
}

func (c *client) want(tool, args string, wantError bool, part string) {
	c.Helper()
	if answer, isError := c.call(tool, args); isError != wantError || !strings.Contains(answer, part) {
		c.Errorf("%s %s = %s, want %s", tool, args, answer, part)
	}
}

func TestNotes(t *testing.T) {
	c, _ := start(t, "pass")
	today := time.Now().UTC().Format(time.DateOnly)
	c.want("save_note", `{"day":"`+today+`","time":"14:30","kind":"event","text":"Fever"}`, false, `{\"id\":1}`)
	c.want("save_note", `{"day":"2026-01-01","until":"`+today+`","kind":"analysis","text":"Resting heart rate fell"}`, false, `{\"id\":2}`)
	c.want("save_note", `{"day":"`+today+`","kind":"other","text":"x"}`, true, "kind must be")
	c.want("save_note", `{"id":9,"day":"`+today+`","kind":"event","text":"x"}`, true, "no note")
	c.want("notes", `{"search":"fever"}`, false, `\"time\":\"14:30\"`)
	c.want("daily_overview", `{}`, false, "Fever")
	c.want("summary", `{}`, false, `\"incomplete\":true`)
	c.want("delete_note", `{"id":1}`, false, "1")
	c.want("delete_note", `{"id":1}`, true, "no note")
	c.want("notes", `{"search":"fever"}`, false, `{\"items\":[]}`)
}

func TestFamily(t *testing.T) {
	c, _ := start(t, "pass")
	c.want("status", `{"person":"Anna"}`, true, "person") // unknown parameter without a family
	anna, err := c.people.Add(t.Context(), "Anna")
	if err != nil {
		t.Fatal(err)
	}
	c.want("save_note", `{"person":"anna","day":"2026-12-24","kind":"event","text":"Note about Anna"}`, false, "id")
	c.want("notes", `{}`, false, `{\"items\":[]}`)
	c.want("notes", `{"person":"Anna"}`, false, "Note about Anna")
	c.want("notes", `{"person":"Bert"}`, true, "known are: Anna")
	c.want("status", `{}`, false, `\"people\":[\"Anna\"]`)

	// Anna only has access to her own data.
	member := *c
	member.token = anna.Keys.Token()
	member.want("notes", `{}`, false, "Note about Anna")
	member.want("notes", `{"person":"Anna"}`, true, "person")
	if status, _ := member.post("Bearer "+member.token, `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`); status != http.StatusOK {
		t.Errorf("tools/list: status %d", status)
	}
	if err := c.people.Remove(anna.ID); err != nil {
		t.Fatal(err)
	}
	if status, _ := member.post("Bearer "+member.token, `{}`); status != http.StatusUnauthorized {
		t.Errorf("status = %d after the removal", status)
	}
}
