package oauth_test

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/arthurforster/pulsarium/internal/config"
	"github.com/arthurforster/pulsarium/internal/oauth"
	"github.com/arthurforster/pulsarium/internal/people"
)

const (
	base     = "https://health.example.com"
	callback = "https://claude.ai/api/mcp/auth_callback"
	verifier = "a-verifier-that-only-the-app-knows-0123456789"
)

type harness struct {
	*testing.T
	now    time.Time
	people *people.Registry
	server *oauth.Server
	mux    *http.ServeMux
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	cfg := config.Config{MCPToken: strings.Repeat("x", config.MinTokenLength), DataDir: t.TempDir(), Location: time.UTC}
	reg, err := people.Open(t.Context(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = reg.Close() })
	h := &harness{T: t, now: time.Unix(1_800_000_000, 0), people: reg, mux: http.NewServeMux()}
	h.restart()
	return h
}

// restart forgets everything that is only in memory.
func (h *harness) restart() {
	h.server = oauth.New(h.people, func() time.Time { return h.now })
	h.mux = http.NewServeMux()
	h.server.Register(h.mux)
}

func (h *harness) request(method, path, contentType, body string) (status int, answer map[string]any) {
	h.Helper()
	r := httptest.NewRequestWithContext(h.Context(), method, base+path, strings.NewReader(body))
	r.Header.Set("Content-Type", contentType)
	w := httptest.NewRecorder()
	h.mux.ServeHTTP(w, r)
	if err := json.Unmarshal(w.Body.Bytes(), &answer); err != nil {
		h.Fatalf("%s %s: %v: %s", method, path, err, w.Body)
	}
	return w.Code, answer
}

func (h *harness) register(redirect string) (status int, client string) {
	h.Helper()
	body, _ := json.Marshal(map[string]any{"client_name": "Claude", "redirect_uris": []string{redirect}})
	status, answer := h.request(http.MethodPost, "/oauth/register", "application/json", string(body))
	client, _ = answer["client_id"].(string)
	return status, client
}

func ask(client, redirect string) url.Values {
	hash := sha256.Sum256([]byte(verifier))
	return url.Values{"response_type": {"code"}, "client_id": {client}, "redirect_uri": {redirect}, "state": {"a b&c"},
		"code_challenge": {base64.RawURLEncoding.EncodeToString(hash[:])}, "code_challenge_method": {"S256"}, "resource": {base + "/mcp"}}
}

func (h *harness) parse(q url.Values) (oauth.Request, error) {
	return h.server.Parse(httptest.NewRequestWithContext(h.Context(), http.MethodGet, base+"/api/authorize?"+q.Encode(), http.NoBody))
}

// allow returns the client and a code for the data of p.
func (h *harness) allow(p *people.Person) (client, code string) {
	h.Helper()
	_, client = h.register(callback)
	req, err := h.parse(ask(client, callback))
	if err != nil {
		h.Fatal(err)
	}
	u, err := url.Parse(h.server.Allow(req, p))
	if err != nil {
		h.Fatal(err)
	}
	return client, u.Query().Get("code")
}

func (h *harness) token(form url.Values) (status int, answer map[string]any) {
	h.Helper()
	return h.request(http.MethodPost, "/oauth/token", "application/x-www-form-urlencoded", form.Encode())
}

func exchange(client, code string) url.Values {
	return url.Values{"grant_type": {"authorization_code"}, "client_id": {client}, "code": {code}, "redirect_uri": {callback}, "code_verifier": {verifier}}
}

// connect returns the tokens for the data of p.
func (h *harness) connect(p *people.Person) (client, access, refresh string) {
	h.Helper()
	client, code := h.allow(p)
	status, answer := h.token(exchange(client, code))
	if status != http.StatusOK {
		h.Fatalf("token: %d %v", status, answer)
	}
	return client, answer["access_token"].(string), answer["refresh_token"].(string)
}

// refresh returns the new tokens, or empty ones if the access was refused.
func (h *harness) refresh(client, token string) (access, next string) {
	h.Helper()
	status, answer := h.token(url.Values{"grant_type": {"refresh_token"}, "client_id": {client}, "refresh_token": {token}})
	if status != http.StatusOK {
		if status != http.StatusBadRequest || answer["error"] != "invalid_grant" {
			h.Errorf("refresh: %d %v, want invalid_grant", status, answer)
		}
		return "", ""
	}
	return answer["access_token"].(string), answer["refresh_token"].(string)
}

func (h *harness) opens(access string, want *people.Person) {
	h.Helper()
	if got := h.server.Person(context.Background(), access); got != want {
		h.Errorf("token opens %v, want %v", got, want)
	}
}

func TestMetadata(t *testing.T) {
	h := newHarness(t)
	for _, path := range []string{"/.well-known/oauth-protected-resource", "/.well-known/oauth-protected-resource/mcp"} {
		if _, a := h.request(http.MethodGet, path, "", ""); a["resource"] != base+"/mcp" {
			t.Errorf("%s = %v", path, a)
		}
	}
	_, a := h.request(http.MethodGet, "/.well-known/oauth-authorization-server", "", "")
	if a["issuer"] != base || a["authorization_endpoint"] != base+"/authorize" || a["token_endpoint"] != base+"/oauth/token" {
		t.Errorf("metadata = %v", a)
	}
}

func TestRegister(t *testing.T) {
	h := newHarness(t)
	for redirect, want := range map[string]int{
		callback:                             http.StatusCreated,
		"http://localhost:3118/callback":     http.StatusCreated,
		"http://[::1]:3118/callback":         http.StatusCreated,
		"http://claude.ai/callback":          http.StatusBadRequest,
		"javascript:alert(1)":                http.StatusBadRequest,
		"https://claude.ai@evil.example/":    http.StatusBadRequest,
		"https://evil.example/#x":            http.StatusBadRequest,
		"https://evil.example/ x":            http.StatusBadRequest,
		"https://clаude.ai/":                 http.StatusBadRequest, // a Cyrillic letter
		"https:///callback":                  http.StatusBadRequest,
		"/callback":                          http.StatusBadRequest,
		"":                                   http.StatusBadRequest,
		callback + strings.Repeat("x", 1000): http.StatusBadRequest,
	} {
		if got, _ := h.register(redirect); got != want {
			t.Errorf("register %q: %d, want %d", redirect, got, want)
		}
	}
	for _, body := range []string{"x", "{}", `{"redirect_uris":"` + callback + `"}`} {
		if got, _ := h.request(http.MethodPost, "/oauth/register", "application/json", body); got != http.StatusBadRequest {
			t.Errorf("register %s: %d", body, got)
		}
	}
}

func TestParse(t *testing.T) {
	h := newHarness(t)
	_, client := h.register(callback)
	for name, change := range map[string]func(url.Values){
		"other address":   func(q url.Values) { q.Set("redirect_uri", "https://evil.example/") },
		"other port":      func(q url.Values) { q.Set("redirect_uri", "https://claude.ai:444/api/mcp/auth_callback") },
		"no address":      func(q url.Values) { q.Del("redirect_uri") },
		"forged client":   func(q url.Values) { q.Set("client_id", "x"+client) },
		"no client":       func(q url.Values) { q.Del("client_id") },
		"other response":  func(q url.Values) { q.Set("response_type", "token") },
		"no challenge":    func(q url.Values) { q.Del("code_challenge") },
		"plain challenge": func(q url.Values) { q.Set("code_challenge_method", "plain") },
		"other resource":  func(q url.Values) { q.Set("resource", "https://evil.example/mcp") },
	} {
		q := ask(client, callback)
		change(q)
		if _, err := h.parse(q); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
	req, err := h.parse(ask(client, callback))
	if err != nil || req.App() != "claude.ai" || req.Local() {
		t.Fatalf("parse = %v %v", req, err)
	}
	u, _ := url.Parse(req.Deny())
	if q := u.Query(); u.Host != "claude.ai" || q.Get("error") != "access_denied" || q.Get("state") != "a b&c" || q.Get("iss") != base {
		t.Errorf("deny = %s", u)
	}

	// Programs on the same computer use another port each time.
	_, client = h.register("http://localhost/callback")
	if req, err = h.parse(ask(client, "http://localhost:3118/callback")); err != nil || !req.Local() {
		t.Errorf("loopback = %v %v", req, err)
	}
	if _, err = h.parse(ask(client, "http://localhost:3118/other")); err == nil {
		t.Error("another path was accepted")
	}
}

func TestExchange(t *testing.T) {
	h := newHarness(t)
	for name, change := range map[string]func(url.Values){
		"wrong verifier": func(f url.Values) { f.Set("code_verifier", "x") },
		"other client":   func(f url.Values) { f.Set("client_id", "x") },
		"other address":  func(f url.Values) { f.Set("redirect_uri", "https://evil.example/") },
		"wrong code":     func(f url.Values) { f.Set("code", "x") },
		"too late":       func(url.Values) { h.now = h.now.Add(time.Minute) },
	} {
		form := exchange(h.allow(h.people.Owner()))
		change(form)
		if status, a := h.token(form); status != http.StatusBadRequest || a["error"] != "invalid_grant" {
			t.Errorf("%s: %d %v", name, status, a)
		}
	}
	form := exchange(h.allow(h.people.Owner()))
	if status, _ := h.token(form); status != http.StatusOK {
		t.Errorf("exchange: %d", status)
	}
	if status, _ := h.token(form); status != http.StatusBadRequest {
		t.Errorf("a code worked twice: %d", status)
	}
	if _, a := h.token(url.Values{"grant_type": {"password"}}); a["error"] != "unsupported_grant_type" {
		t.Errorf("password: %v", a)
	}
}

func TestAccess(t *testing.T) {
	h := newHarness(t)
	owner := h.people.Owner()
	anna, err := h.people.Add(t.Context(), "Anna")
	if err != nil {
		t.Fatal(err)
	}
	client, access, refresh := h.connect(owner)
	_, annas, _ := h.connect(anna)
	h.opens(access, owner)
	h.opens(annas, anna)
	h.opens(refresh, nil)
	h.opens("", nil)
	h.opens("x"+access, nil)
	h.restart()
	h.opens(access, owner)
	if err := h.people.Remove(anna.ID); err != nil {
		t.Fatal(err)
	}
	h.opens(annas, nil)

	h.now = h.now.Add(time.Hour)
	h.opens(access, nil)
	access, refresh = h.refresh(client, refresh)
	h.opens(access, owner)

	apps, err := owner.Store.Apps(t.Context(), h.now)
	if err != nil || len(apps) != 1 || apps[0].Name != "claude.ai" {
		t.Fatalf("apps = %v %v", apps, err)
	}
	if err := owner.Store.RemoveApp(t.Context(), apps[0].ID); err != nil {
		t.Fatal(err)
	}
	h.opens(access, nil)
	if access, _ = h.refresh(client, refresh); access != "" {
		t.Error("a removed app got new access")
	}
}

func TestRefresh(t *testing.T) {
	h := newHarness(t)
	client, _, first := h.connect(h.people.Owner())
	if access, _ := h.refresh("other", first); access != "" {
		t.Error("another client could use the token")
	}
	_, second := h.refresh(client, first)
	if _, again := h.refresh(client, first); again == "" || again != second {
		t.Error("a repeated request must give the same token")
	}
	h.now = h.now.Add(2 * time.Minute)
	_, third := h.refresh(client, second)
	if third == "" {
		t.Fatal("the second token was refused")
	}
	// Somebody else has the first token, so nobody may go on.
	if _, next := h.refresh(client, first); next != "" {
		t.Error("an old token was accepted")
	}
	if _, next := h.refresh(client, third); next != "" {
		t.Error("the access goes on after an old token was used")
	}

	client, _, token := h.connect(h.people.Owner())
	h.now = h.now.Add(91 * 24 * time.Hour)
	if _, next := h.refresh(client, token); next != "" {
		t.Error("an app without use for 91 days was accepted")
	}
}
