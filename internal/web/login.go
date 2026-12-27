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

	maxFailures  = 5 // of one address in failureWindow
	failureTime  = 15 * time.Minute
	maxAddresses = 1000 // to remember
	ipv6Network  = 64   // bits that one connection to the internet has in common
)

// guard slows down people who guess passwords. Its zero value is ready to use.
type guard struct {
	mu       sync.Mutex // also limits the work to one password at a time
	failures map[string]failures
}

type failures struct {
	count int
	until time.Time
}

// try calls check unless the address has failed too often.
func (g *guard) try(address string, now time.Time, check func() error) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	f := g.failures[address]
	if !now.Before(f.until) {
		f = failures{until: now.Add(failureTime)}
	}
	if f.count >= maxFailures {
		return &problem{http.StatusTooManyRequests, "attempts", ""}
	}
	err := check()
	if !errors.Is(err, people.ErrLogin) {
		if err == nil {
			delete(g.failures, address)
		}
		return err
	}
	f.count++
	if g.failures == nil {
		g.failures = map[string]failures{}
	}
	for old, o := range g.failures {
		if !now.Before(o.until) || len(g.failures) >= maxAddresses {
			delete(g.failures, old)
		}
	}
	g.failures[address] = f
	return err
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
	err := s.logins.try(clientAddress(r), time.Now(), func() (err error) {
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
