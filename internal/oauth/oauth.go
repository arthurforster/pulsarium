// Package oauth lets apps like Claude connect through a login in the browser
// instead of a copied token. It implements the part of OAuth 2.1 that the
// specification of MCP needs: public clients with PKCE that register themselves.
package oauth

import (
	"cmp"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/arthurforster/pulsarium/internal/people"
	"github.com/arthurforster/pulsarium/internal/phone"
	"github.com/arthurforster/pulsarium/internal/store"
)

const (
	// AuthorizePath is the page on which the user allows the access.
	AuthorizePath = "/authorize"

	resourcePath = "/mcp"
	metadataPath = "/.well-known/oauth-protected-resource"
	serverPath   = "/.well-known/oauth-authorization-server"
	registerPath = "/oauth/register"
	tokenPath    = "/oauth/token" //nolint:gosec // An address, not a token.

	codeValidity   = time.Minute
	accessValidity = time.Hour
	maxBody        = 8 << 10
	maxCodes       = 100

	authorizationCode = "authorization_code"
	refreshToken      = "refresh_token"
)

// Server is safe for concurrent use.
type Server struct {
	people *people.Registry
	now    func() time.Time

	mu    sync.Mutex
	codes map[string]grant // A restart only interrupts logins of the last minute.
}

// grant is what the user has allowed, until the app fetches its tokens.
type grant struct {
	Request
	person string // ID
	until  time.Time
}

// New returns a server for the data of people.
func New(reg *people.Registry, now func() time.Time) *Server {
	return &Server{people: reg, now: now, codes: map[string]grant{}}
}

// Register adds the endpoints for apps to mux. The page for the user is not
// among them.
func (s *Server) Register(mux *http.ServeMux) {
	mux.HandleFunc("GET "+metadataPath, s.resource)
	mux.HandleFunc("GET "+metadataPath+resourcePath, s.resource)
	mux.HandleFunc("GET "+serverPath, s.server)
	mux.HandleFunc("POST "+registerPath, s.register)
	mux.HandleFunc("POST "+tokenPath, s.token)
}

// Challenge is the WWW-Authenticate header that tells an app where to log in.
func Challenge(r *http.Request) string {
	return `Bearer resource_metadata="` + phone.BaseURL(r) + metadataPath + resourcePath + `"`
}

func (s *Server) resource(w http.ResponseWriter, r *http.Request) {
	base := phone.BaseURL(r)
	answer(w, http.StatusOK, map[string]any{
		"resource": base + resourcePath, "authorization_servers": []string{base}, "bearer_methods_supported": []string{"header"},
	})
}

func (s *Server) server(w http.ResponseWriter, r *http.Request) {
	base := phone.BaseURL(r)
	answer(w, http.StatusOK, map[string]any{
		"issuer":                                         base,
		"authorization_endpoint":                         base + AuthorizePath,
		"token_endpoint":                                 base + tokenPath,
		"registration_endpoint":                          base + registerPath,
		"response_types_supported":                       []string{"code"},
		"grant_types_supported":                          []string{authorizationCode, refreshToken},
		"code_challenge_methods_supported":               []string{"S256"},
		"token_endpoint_auth_methods_supported":          []string{"none"},
		"authorization_response_iss_parameter_supported": true,
	})
}

// token answers apps that have a code or want to renew their access.
func (s *Server) token(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxBody)
	if r.ParseForm() != nil {
		fail(w, "invalid_request")
		return
	}
	switch r.PostForm.Get("grant_type") {
	case authorizationCode:
		s.exchange(w, r)
	case refreshToken:
		s.refresh(w, r)
	default:
		fail(w, "unsupported_grant_type")
	}
}

func (s *Server) exchange(w http.ResponseWriter, r *http.Request) {
	form := r.PostForm
	g, ok := s.take(form.Get("code"))
	hash := sha256.Sum256([]byte(form.Get("code_verifier")))
	verifier := base64.RawURLEncoding.EncodeToString(hash[:])
	if !ok || form.Get("client_id") != g.client || form.Get("redirect_uri") != g.redirect ||
		subtle.ConstantTimeCompare([]byte(verifier), []byte(g.challenge)) != 1 {
		fail(w, "invalid_grant")
		return
	}
	p := s.people.ByID(g.person)
	if p == nil { // removed within the last minute
		fail(w, "invalid_grant")
		return
	}
	id := rand.Text()
	if err := p.Store.AddApp(r.Context(), id, clientHash(g.client), g.App(), s.now()); err != nil {
		unavailable(w, err)
		return
	}
	s.issue(w, p, id, 0)
}

// take returns what belongs to a code. Each code works once.
func (s *Server) take(code string) (grant, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	g, ok := s.codes[code]
	delete(s.codes, code)
	return g, ok && s.now().Before(g.until)
}

func (s *Server) refresh(w http.ResponseWriter, r *http.Request) {
	id, rest, _ := strings.Cut(r.PostForm.Get("refresh_token"), ".")
	number, key, _ := strings.Cut(rest, ".")
	generation, err := strconv.ParseInt(number, 10, 64)
	p := s.people.Find(func(p *people.Person) bool { return p.Keys.MatchesKey(key, refreshPurpose(id, generation)) })
	if err != nil || p == nil {
		fail(w, "invalid_grant")
		return
	}
	next, err := p.Store.RenewApp(r.Context(), id, clientHash(r.PostForm.Get("client_id")), generation, s.now())
	switch {
	case errors.Is(err, store.ErrNoApp):
		fail(w, "invalid_grant")
	case err != nil:
		unavailable(w, err)
	default:
		s.issue(w, p, id, next)
	}
}

func (s *Server) issue(w http.ResponseWriter, p *people.Person, id string, generation int64) {
	answer(w, http.StatusOK, map[string]any{
		"access_token":  id + "." + p.Keys.Ticket(accessPurpose(id), s.now().Add(accessValidity)),
		"token_type":    "Bearer",
		"expires_in":    int(accessValidity.Seconds()),
		"refresh_token": id + "." + strconv.FormatInt(generation, 10) + "." + p.Keys.Key(refreshPurpose(id, generation)),
	})
}

// Person returns whose data the access token opens, or nil.
func (s *Server) Person(ctx context.Context, token string) *people.Person {
	id, ticket, _ := strings.Cut(token, ".")
	p := s.people.Find(func(p *people.Person) bool { return p.Keys.ValidTicket(ticket, accessPurpose(id), s.now()) })
	if p == nil {
		return nil
	}
	found, err := p.Store.HasApp(ctx, id)
	if err != nil {
		slog.Error("check the access of an app", "error", err)
	}
	if !found {
		return nil
	}
	return p
}

func accessPurpose(id string) string { return "access " + id }

func refreshPurpose(id string, generation int64) string {
	return "refresh " + id + " " + strconv.FormatInt(generation, 10)
}

func answer(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body) // The client can be gone.
}

func fail(w http.ResponseWriter, code string) {
	answer(w, http.StatusBadRequest, map[string]string{"error": code})
}

func unavailable(w http.ResponseWriter, err error) {
	slog.Error("access of an app", "error", err)
	answer(w, http.StatusServiceUnavailable, map[string]string{"error": "temporarily_unavailable"})
}

// Request is the valid wish of an app for access.
type Request struct {
	client, redirect, state, challenge, issuer string
}

// ErrRequest means that an app asked in a wrong way. The user must not be sent
// back to it, because it can be an attacker.
var ErrRequest = errors.New("invalid request for access")

// Parse checks the parameters with which an app opened the page.
func (s *Server) Parse(r *http.Request) (Request, error) {
	q, base := r.URL.Query(), phone.BaseURL(r)
	req := Request{q.Get("client_id"), q.Get("redirect_uri"), q.Get("state"), q.Get("code_challenge"), base}
	if !s.registered(req.client, req.redirect) || q.Get("response_type") != "code" ||
		q.Get("code_challenge_method") != "S256" || len(req.challenge) != base64.RawURLEncoding.EncodedLen(sha256.Size) ||
		cmp.Or(q.Get("resource"), base+resourcePath) != base+resourcePath {
		return Request{}, ErrRequest
	}
	return req, nil
}

// App returns the host that gets the access. An app can lie about its name, but
// not about this.
func (r Request) App() string {
	u, err := url.Parse(r.redirect)
	if err != nil {
		return ""
	}
	return u.Hostname()
}

// Local reports whether the app runs on the computer of the user.
func (r Request) Local() bool { return isLoopback(r.App()) }

// Allow gives the app access to the data of p. The result is the address to
// which the browser has to go.
func (s *Server) Allow(req Request, p *people.Person) string {
	now, code := s.now(), rand.Text()
	s.mu.Lock()
	defer s.mu.Unlock()
	for old, g := range s.codes {
		if !now.Before(g.until) || len(s.codes) >= maxCodes {
			delete(s.codes, old)
		}
	}
	s.codes[code] = grant{req, p.ID, now.Add(codeValidity)}
	return req.back("code", code)
}

// Deny returns the address that tells the app about the refusal.
func (r Request) Deny() string { return r.back("error", "access_denied") }

func (r Request) back(key, value string) string {
	u, err := url.Parse(r.redirect)
	if err != nil {
		return "/" // Not possible, Parse has checked it.
	}
	q := u.Query()
	q.Set(key, value)
	q.Set("iss", r.issuer)
	if r.state != "" {
		q.Set("state", r.state)
	}
	u.RawQuery = q.Encode()
	return u.String()
}
