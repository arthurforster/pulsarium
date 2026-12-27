// Package web serves the web interface, which connects watches and accounts.
// Its source is in the directory web of the repository.
package web

import (
	"context"
	"embed"
	"encoding/json"
	"errors"
	"io/fs"
	"log/slog"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/arthurforster/pulsarium/internal/cloud"
	"github.com/arthurforster/pulsarium/internal/config"
	"github.com/arthurforster/pulsarium/internal/oauth"
	"github.com/arthurforster/pulsarium/internal/people"
	"github.com/arthurforster/pulsarium/internal/phone"
	"github.com/arthurforster/pulsarium/internal/query"
	"github.com/arthurforster/pulsarium/internal/store"
	"github.com/arthurforster/pulsarium/internal/syncer"
	"github.com/arthurforster/pulsarium/internal/xiaomi"
)

const (
	maxBody = 8 << 10

	policy = "default-src 'none'; script-src 'self'; style-src 'self'; img-src 'self' data:; connect-src 'self'; " +
		"form-action 'self'; frame-ancestors 'none'; base-uri 'none'"
)

// dist is filled by "make web". Without it only the API works.
//
//go:embed all:dist
var dist embed.FS

// Assets returns the built interface.
func Assets() fs.FS {
	sub, err := fs.Sub(dist, "dist")
	if err != nil {
		panic(err) // The name is valid.
	}
	return sub
}

// Server serves the interface and its API.
type Server struct {
	Version string
	People  *people.Registry
	Apps    *oauth.Server
	Assets  fs.FS

	logins guard

	mu      sync.Mutex
	signIns map[string]*signIn // by the ID of the person

	running sync.WaitGroup // logins
}

// signIn describes the login at Xiaomi that is going on in a browser.
type signIn struct {
	State string `json:"state,omitempty"` // "", waiting or failed
	URL   string `json:"url,omitempty"`
	Error string `json:"error,omitempty"` // see problem

	cancel context.CancelFunc
}

// Wait blocks until nothing runs in the background. The lifetime of the
// people must have ended.
func (s *Server) Wait() { s.running.Wait() }

// Register adds all pages to mux.
func (s *Server) Register(mux *http.ServeMux) {
	mux.HandleFunc("GET /{$}", s.page)
	mux.HandleFunc("GET /connect/{code}", s.page)
	mux.HandleFunc("GET "+oauth.AuthorizePath, s.page)
	mux.HandleFunc("GET /assets/", s.asset)
	mux.HandleFunc("GET /app.apk", s.app)

	// Browsers send the cookie, so other sites must not be able to use it.
	protect := http.NewCrossOriginProtection()
	open := func(pattern string, h handler) { mux.Handle(pattern, protect.Handler(h)) }
	closed := func(pattern string, h personHandler) { open(pattern, s.requireSession(h)) }
	owner := func(pattern string, h handler) { open(pattern, s.requireOwner(h)) }

	open("GET /api/session", s.firstLogin)
	open("POST /api/session", s.logIn)
	open("DELETE /api/session", s.logOut)
	open("GET /api/connect/{code}", s.guestSetup)
	open("GET /api/authorize", s.askedAccess)
	open("POST /api/authorize", s.decideAccess)
	closed("GET /api/state", s.state)
	closed("GET /api/phone", s.phoneSetup)
	closed("GET /api/access", s.access)
	closed("DELETE /api/apps/{id}", s.removeApp)
	closed("POST /api/xiaomi/signin", s.beginSignIn)
	closed("PUT /api/xiaomi", s.connectXiaomi)
	closed("DELETE /api/accounts", s.disconnect)
	closed("POST /api/sync", s.sync)
	owner("POST /api/people", s.addPerson)
	owner("PUT /api/people/{id}", s.renamePerson)
	owner("DELETE /api/people/{id}", s.removePerson)
	owner("POST /api/people/{id}/password", s.newStartPassword)
}

func (s *Server) page(w http.ResponseWriter, _ *http.Request) {
	html, err := fs.ReadFile(s.Assets, "index.html")
	if err != nil {
		http.Error(w, `The web interface is missing in this build. Run "make web" before the build.`, http.StatusNotFound)
		return
	}
	h := w.Header()
	h.Set("Content-Type", "text/html; charset=utf-8")
	h.Set("Content-Security-Policy", policy)
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("X-Robots-Tag", "noindex")
	h.Set("Cache-Control", "no-cache")
	_, _ = w.Write(html) // The client can be gone.
}

func (s *Server) asset(w http.ResponseWriter, r *http.Request) {
	if strings.HasSuffix(r.URL.Path, "/") { // no lists of files
		http.NotFound(w, r)
		return
	}
	// The names contain a hash of the content.
	w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	http.FileServerFS(s.Assets).ServeHTTP(w, r)
}

// app offers the app for Android, which has the same version as the service.
func (s *Server) app(w http.ResponseWriter, _ *http.Request) {
	apk, err := fs.ReadFile(s.Assets, "app.apk")
	if err != nil {
		http.Error(w, `The app is missing in this build. Run "make android" before the build.`, http.StatusNotFound)
		return
	}
	h := w.Header()
	h.Set("Content-Type", "application/vnd.android.package-archive")
	h.Set("Content-Disposition", `attachment; filename="pulsarium.apk"`)
	h.Set("Content-Length", strconv.Itoa(len(apk)))
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Cache-Control", "no-cache")
	_, _ = w.Write(apk) // The client can be gone.
}

// handler returns the answer as JSON, or an error.
type handler func(w http.ResponseWriter, r *http.Request) (any, error)

// problem is an error that the interface can explain to the user.
type problem struct {
	status int
	Code   string `json:"error"`
	Next   string `json:"next,omitempty"` // time of the next possible try
}

func (p *problem) Error() string { return p.Code }

func (h handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxBody)
	out, err := h(w, r)
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "application/json")
	if err != nil {
		p := explain(err)
		w.WriteHeader(p.status)
		out = p
	}
	_ = json.NewEncoder(w).Encode(out) // The client can be gone.
}

func explain(err error) *problem {
	if p, ok := errors.AsType[*problem](err); ok {
		return p
	}
	if soon, ok := errors.AsType[*store.TooSoonError](err); ok {
		return &problem{http.StatusConflict, "too_soon", soon.Next.Format("15:04")}
	}
	switch {
	case errors.Is(err, oauth.ErrRequest):
		return &problem{http.StatusBadRequest, "request", ""}
	case errors.Is(err, people.ErrLogin):
		return &problem{http.StatusUnauthorized, "login", ""}
	case errors.Is(err, people.ErrPassword):
		return &problem{http.StatusBadRequest, "password", ""}
	case errors.Is(err, people.ErrName):
		return &problem{http.StatusBadRequest, "name", ""}
	case errors.Is(err, people.ErrTooMany):
		return &problem{http.StatusConflict, "too_many", ""}
	case errors.Is(err, people.ErrUnknown):
		return &problem{http.StatusNotFound, "unknown", ""}
	case errors.Is(err, syncer.ErrBusy):
		return &problem{http.StatusConflict, "busy", ""}
	case errors.Is(err, syncer.ErrHalted), errors.Is(err, cloud.ErrLogin):
		return &problem{http.StatusConflict, "refused", ""}
	case errors.Is(err, context.DeadlineExceeded):
		return &problem{http.StatusGatewayTimeout, "expired", ""}
	}
	if !errors.Is(err, context.Canceled) { // The browser has left the page.
		slog.Error("web interface", "error", err)
	}
	return &problem{http.StatusBadGateway, "failed", ""}
}

func decode(r *http.Request, in any) error {
	if json.NewDecoder(r.Body).Decode(in) != nil {
		return &problem{http.StatusBadRequest, "invalid", ""}
	}
	return nil
}

// personHandler is a handler for the data of p.
type personHandler func(w http.ResponseWriter, r *http.Request, p *people.Person) (any, error)

// requireSession lets everybody see their own data. The owner can choose another
// person with the parameter person.
func (s *Server) requireSession(next personHandler) handler {
	return func(w http.ResponseWriter, r *http.Request) (any, error) {
		p, err := s.user(r)
		if err != nil {
			return nil, err
		}
		if id := r.URL.Query().Get("person"); id != "" && id != p.ID {
			if !p.Owner() {
				return nil, people.ErrUnknown
			}
			if p = s.People.ByID(id); p == nil {
				return nil, people.ErrUnknown
			}
		}
		return next(w, r, p)
	}
}

func (s *Server) requireOwner(next handler) handler {
	return func(w http.ResponseWriter, r *http.Request) (any, error) {
		p, err := s.user(r)
		if err != nil {
			return nil, err
		}
		if !p.Owner() {
			return nil, &problem{http.StatusForbidden, "session", ""}
		}
		return next(w, r)
	}
}

type setup struct {
	phone.Setup
	LastContact int64 `json:"last_contact"`
}

func (s *Server) phoneSetup(_ http.ResponseWriter, r *http.Request, p *people.Person) (any, error) {
	brand := r.URL.Query().Get("brand")
	out, err := p.Phone.Setup(phone.BaseURL(r), brand)
	contact := p.Phone.LastContact()
	if brand == phone.Huawei { // The phone only helps with the login.
		contact = p.Syncer.HuaweiConnected()
	}
	return setup{out, contact}, err
}

// guestSetup is the same for people with a link from an assistant.
func (s *Server) guestSetup(w http.ResponseWriter, r *http.Request) (any, error) {
	p := s.People.Find(func(p *people.Person) bool { return p.Phone.ValidCode(r.PathValue("code")) })
	if p == nil {
		return nil, &problem{http.StatusNotFound, "expired", ""}
	}
	return s.phoneSetup(w, r, p)
}

type state struct {
	Version  string    `json:"version"`
	MCP      string    `json:"mcp"`
	Regions  []string  `json:"regions"`
	Owner    bool      `json:"owner"`  // whether the user manages the others
	Person   string    `json:"person"` // whose data this is
	People   []person  `json:"people"` // everybody that the user can see
	Phone    phoneData `json:"phone"`
	Accounts []account `json:"accounts"`
	Apps     []app     `json:"apps"` // that may read the data
	Syncing  bool      `json:"syncing"`
	SignIn   signIn    `json:"sign_in"`
}

type person struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type phoneData struct {
	Devices     []string `json:"devices"`
	LastUpload  int64    `json:"last_upload,omitempty"`
	LastContact int64    `json:"last_contact"`
}

// account is an account at a vendor.
type account struct {
	ID        string   `json:"id"`
	Vendor    string   `json:"vendor"`
	User      string   `json:"user"`
	Region    string   `json:"region"`
	Refused   bool     `json:"refused"`
	Devices   []string `json:"devices"`
	LastSync  int64    `json:"last_sync,omitempty"`
	LastError string   `json:"last_error,omitempty"`
}

func (s *Server) state(_ http.ResponseWriter, r *http.Request, p *people.Person) (any, error) {
	user, err := s.user(r)
	if err != nil {
		return nil, err
	}
	connections, err := p.Query.Connections(r.Context())
	if err != nil {
		return nil, err
	}
	accounts, err := p.Syncer.Accounts(r.Context())
	if err != nil {
		return nil, err
	}
	apps, err := p.Store.Apps(r.Context(), time.Now())
	if err != nil {
		return nil, err
	}
	phoneConnection := connections[query.PhoneConnection]
	out := state{
		Version: s.Version, MCP: phone.BaseURL(r) + "/mcp", Regions: config.Regions,
		Owner: user.Owner(), Person: p.ID, Syncing: p.Syncer.Running(), Accounts: []account{}, Apps: []app{},
		Phone: phoneData{phoneConnection.Devices, phoneConnection.Last, p.Phone.LastContact()},
	}
	for _, a := range accounts {
		c := connections[a.ID]
		out.Accounts = append(out.Accounts, account{a.ID, string(a.Vendor), a.UserID, a.Region, a.Refused, c.Devices, c.Last, a.LastError})
	}
	for _, a := range apps {
		out.Apps = append(out.Apps, app(a))
	}
	for _, other := range s.People.All() {
		if user.Owner() || other.ID == user.ID {
			out.People = append(out.People, person{other.ID, other.Name})
		}
	}
	s.mu.Lock()
	if current := s.signIns[p.ID]; current != nil {
		out.SignIn = *current
	}
	s.mu.Unlock()
	return out, nil
}

// access returns the token for an assistant of this person. The configured token
// is never shown, its owner has it.
func (s *Server) access(_ http.ResponseWriter, _ *http.Request, p *people.Person) (any, error) {
	if p.Owner() {
		return struct{}{}, nil
	}
	return map[string]string{"token": p.Keys.Token()}, nil
}

type credentials struct {
	UserID    string `json:"user_id"`
	PassToken string `json:"pass_token"`
	Region    string `json:"region"`
}

func (c credentials) check(needToken bool) error {
	if !slices.Contains(config.Regions, c.Region) || strings.ContainsAny(c.UserID+c.PassToken, "; \t\r\n") ||
		needToken && (c.UserID == "" || c.PassToken == "") {
		return &problem{http.StatusBadRequest, "invalid", ""}
	}
	return nil
}

func (s *Server) connectXiaomi(_ http.ResponseWriter, r *http.Request, p *people.Person) (any, error) {
	var in credentials
	if err := decode(r, &in); err != nil {
		return nil, err
	}
	in.UserID, in.PassToken = strings.TrimSpace(in.UserID), strings.TrimSpace(in.PassToken)
	if err := in.check(true); err != nil {
		return nil, err
	}
	if err := p.Syncer.ConnectXiaomi(r.Context(), xiaomi.Credentials(in)); err != nil {
		return nil, err
	}
	p.FirstSync()
	return struct{}{}, nil
}

func (s *Server) disconnect(_ http.ResponseWriter, r *http.Request, p *people.Person) (any, error) {
	return struct{}{}, p.Syncer.Disconnect(r.Context(), r.URL.Query().Get("id"))
}

func (s *Server) sync(_ http.ResponseWriter, _ *http.Request, p *people.Person) (any, error) {
	_, err := p.Syncer.Start(p.Lifetime, "web", 0)
	return struct{}{}, err
}

// beginSignIn returns the page of Xiaomi and waits in the background until the
// user has logged in there. The state tells the result.
func (s *Server) beginSignIn(_ http.ResponseWriter, r *http.Request, p *people.Person) (any, error) { //nolint:contextcheck // A login must outlive its request.
	var in credentials
	if err := decode(r, &in); err != nil {
		return nil, err
	}
	if err := in.check(false); err != nil {
		return nil, err
	}
	login, err := p.Syncer.BeginSignIn(r.Context())
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithCancel(p.Lifetime)
	current := &signIn{State: "waiting", URL: login.URL, cancel: cancel}
	s.mu.Lock()
	if old := s.signIns[p.ID]; old != nil {
		old.cancel()
	}
	if s.signIns == nil {
		s.signIns = map[string]*signIn{}
	}
	s.signIns[p.ID] = current
	s.mu.Unlock()
	s.running.Go(func() { s.finishSignIn(ctx, p, current, login, in.Region) })
	return signIn{State: current.State, URL: current.URL}, nil
}

func (s *Server) finishSignIn(ctx context.Context, p *people.Person, current *signIn, login *xiaomi.SignIn, region string) {
	defer current.cancel()
	cred, err := login.Wait(ctx)
	if err == nil {
		cred.Region = region
		err = syncer.WhenIdle(ctx, func() error { return p.Syncer.ConnectXiaomi(ctx, cred) })
	}
	if err == nil {
		p.FirstSync() // before the state says that the login is complete
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.signIns[p.ID] != current { // replaced by a new login
		return
	}
	delete(s.signIns, p.ID)
	if err != nil && ctx.Err() == nil {
		s.signIns[p.ID] = &signIn{State: "failed", Error: explain(err).Code, cancel: current.cancel}
	}
}
