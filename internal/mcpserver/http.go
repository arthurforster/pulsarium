package mcpserver

import (
	"context"
	"net/http"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/arthurforster/pulsarium/internal/oauth"
	"github.com/arthurforster/pulsarium/internal/people"
	"github.com/arthurforster/pulsarium/internal/phone"
)

const maxRequestBody = 64 << 10

// Tools only see the headers of a request, so these carry what they need. They
// are always set, whatever a client sent.
const (
	baseURLHeader = "X-Pulsarium-Base-Url"
	personHeader  = "X-Pulsarium-Person"
)

// NewHandler serves MCP at /mcp for clients that send a token as bearer token or
// have logged in through apps, a health check at /healthz that calls healthy, and what the parts register.
// The token tells whose data the client gets.
func NewHandler(version string, reg *people.Registry, apps *oauth.Server, healthy func(context.Context) error, parts ...func(*http.ServeMux)) http.Handler {
	single, family := newServer(version, reg, false), newServer(version, reg, true)
	streamable := mcp.NewStreamableHTTPHandler(func(r *http.Request) *mcp.Server {
		if r.Header.Get(personHeader) == people.OwnerID && len(reg.All()) > 1 {
			return family
		}
		return single
	},
		// Without sessions there is nothing that could pile up in memory.
		&mcp.StreamableHTTPOptions{Stateless: true, JSONResponse: true, MaxRequestBodyBytes: maxRequestBody})

	mux := http.NewServeMux()
	mux.HandleFunc("/mcp", func(w http.ResponseWriter, r *http.Request) {
		p := authorized(reg, apps, r)
		if p == nil {
			w.Header().Set("WWW-Authenticate", oauth.Challenge(r))
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		r.Header.Set(personHeader, p.ID)
		r.Header.Set(baseURLHeader, phone.BaseURL(r))
		streamable.ServeHTTP(w, r)
	})
	for _, register := range parts {
		register(mux)
	}
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		if healthy(r.Context()) != nil {
			http.Error(w, "database unavailable", http.StatusServiceUnavailable)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
	return mux
}

// authorized returns the person that the token belongs to, or nil. The token is
// only accepted in the Authorization header. In a URL it would end up in the logs
// of proxies.
func authorized(reg *people.Registry, apps *oauth.Server, r *http.Request) *people.Person {
	scheme, given, _ := strings.Cut(r.Header.Get("Authorization"), " ")
	if !strings.EqualFold(scheme, "Bearer") {
		return nil
	}
	given = strings.TrimSpace(given)
	if p := reg.ByToken(given); p != nil {
		return p
	}
	return apps.Person(r.Context(), given)
}
