package web

import (
	"errors"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"sync"
	"time"

	"github.com/arthurforster/pulsarium/internal/people"
	"github.com/arthurforster/pulsarium/internal/phone"
)

const (
	sessionCookie = "pulsarium_session"
	sessionTime   = 24 * time.Hour      // or until the browser closes
	stayTime      = 90 * 24 * time.Hour // for users who want to stay logged in

	maxFailures        = 5  // for one user from one address in failureTime
	maxAddressFailures = 20 // for all users from one address
	failureTime        = 15 * time.Minute
	maxAttempts        = 5000 // to remember
	maxNameBytes       = 200  // to remember of a name, more than any user has
	ipv6Network        = 64   // bits that one connection to the internet has in common
)

// guard slows down people who guess passwords. A forgotten password locks out
// only its user, not the others at home, who share an address. Its zero value is
// ready to use.
type guard struct {
	mu       sync.Mutex // also limits the work to one password at a time
	failures map[attempt]failures
}

// attempt says what failures are counted for. Without a name these are all of
// the address, so that nobody can try many names.
type attempt struct{ address, name string }

type failures struct {
	count int
	until time.Time
}

// try calls check unless the user or the address has failed too often.
func (g *guard) try(address, name string, now time.Time, check func() error) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	name = strings.ToLower(strings.TrimSpace(name))
	user, all := attempt{address, strings.Clone(name[:min(len(name), maxNameBytes)])}, attempt{address: address}
	if g.count(user, now) >= maxFailures || g.count(all, now) >= maxAddressFailures {
		return &problem{http.StatusTooManyRequests, "attempts", ""}
	}
	err := check()
	switch {
	case err == nil:
		delete(g.failures, user)
	case errors.Is(err, people.ErrLogin):
		g.add(user, now)
		g.add(all, now)
	}
	return err
}

func (g *guard) count(a attempt, now time.Time) int {
	if f := g.failures[a]; now.Before(f.until) {
		return f.count
	}
	return 0
}

func (g *guard) add(a attempt, now time.Time) {
	f := failures{g.count(a, now) + 1, now.Add(failureTime)}
	if f.count > 1 {
		f.until = g.failures[a].until
	}
	if g.failures == nil {
		g.failures = map[attempt]failures{}
	}
	for old, o := range g.failures {
		if !now.Before(o.until) || len(g.failures) >= maxAttempts {
			delete(g.failures, old)
		}
	}
	g.failures[a] = f
}

// clientAddress returns where a request comes from. Only a proxy in the own
// network may say that it passes on the request of somebody else.
func clientAddress(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	address, err := netip.ParseAddr(host)
	if err != nil {
		return host
	}
	if address = address.Unmap(); address.IsPrivate() || address.IsLoopback() {
		forwarded := r.Header.Values("X-Forwarded-For")
		if len(forwarded) > 0 {
			last := forwarded[len(forwarded)-1] // The proxy appends, everything before can be forged.
			last = last[strings.LastIndex(last, ",")+1:]
			if client, err := netip.ParseAddr(strings.TrimSpace(last)); err == nil {
				address = client.Unmap()
			}
		}
	}
	if address.Is6() {
		if network, err := address.WithZone("").Prefix(ipv6Network); err == nil {
			return network.String()
		}
	}
	return address.String()
}

// firstLogin tells a new owner how to log in.
func (s *Server) firstLogin(_ http.ResponseWriter, r *http.Request) (any, error) {
	first, err := s.People.FirstLogin(r.Context())
	return map[string]string{"first": first}, err
}

// logIn starts a session. A temporary password only leads to the question for a
// new one.
func (s *Server) logIn(w http.ResponseWriter, r *http.Request) (any, error) {
	var in struct {
		people.Login
		Stay bool `json:"stay"`
	}
	if err := decode(r, &in); err != nil {
		return nil, err
	}
	var p *people.Person
	var incomplete bool
	ctx := r.Context()
	err := s.logins.try(clientAddress(r), in.Name, time.Now(), func() (err error) {
		p, incomplete, err = s.People.LogIn(ctx, in.Login)
		return err
	})
	if err != nil {
		return nil, err
	}
	if incomplete {
		choose := "password"
		if p.Owner() {
			choose = "account"
		}
		return map[string]string{"choose": choose, "name": p.Name}, nil
	}
	hash, _, err := p.Store.Password(ctx)
	if err != nil {
		return nil, err
	}
	validity, maxAge := sessionTime, 0 // Browsers drop a cookie without an age when they close.
	if in.Stay {
		validity, maxAge = stayTime, int(stayTime.Seconds())
	}
	ticket := p.Keys.Ticket(sessionPurpose(hash), time.Now().Add(validity))
	setSession(w, r, p.ID+"."+ticket, maxAge)
	return struct{}{}, nil
}

// sessionPurpose contains the hash, so that a new password ends all sessions.
func sessionPurpose(hash string) string { return "session " + hash }

func (s *Server) logOut(w http.ResponseWriter, r *http.Request) (any, error) {
	setSession(w, r, "", -1)
	return struct{}{}, nil
}

func setSession(w http.ResponseWriter, r *http.Request, value string, maxAge int) {
	//nolint:gosec // Secure depends on the connection: without TLS browsers would drop the cookie.
	http.SetCookie(w, &http.Cookie{Name: sessionCookie, Value: value, Path: "/api/", MaxAge: maxAge, HttpOnly: true,
		Secure: strings.HasPrefix(phone.BaseURL(r), "https:"), SameSite: http.SameSiteStrictMode})
}

// user returns the person who has logged in.
func (s *Server) user(r *http.Request) (*people.Person, error) {
	refused := &problem{http.StatusUnauthorized, "session", ""}
	c, err := r.Cookie(sessionCookie)
	if err != nil {
		return nil, refused
	}
	id, ticket, _ := strings.Cut(c.Value, ".")
	p := s.People.ByID(id)
	if p == nil {
		return nil, refused
	}
	hash, _, err := p.Store.Password(r.Context())
	if err != nil {
		return nil, err
	}
	if hash == "" || !p.Keys.ValidTicket(ticket, sessionPurpose(hash), time.Now()) {
		return nil, refused
	}
	return p, nil
}
