package web

import (
	"net/http"

	"github.com/arthurforster/pulsarium/internal/people"
)

// app is an application that may read the data of a person.
type app struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Connected int64  `json:"connected"`
}

type accessRequest struct {
	App      string `json:"app"`       // host that gets the access
	Local    bool   `json:"local"`     // whether it runs on the computer of the user
	SignedIn bool   `json:"signed_in"` // whether the user need not log in
	Name     string `json:"name"`      // of the user
	Everyone bool   `json:"everyone"`  // whether the data of other people is included
}

// askedAccess describes the app that opened the page. The page passes on the
// parameters of its own address.
func (s *Server) askedAccess(_ http.ResponseWriter, r *http.Request) (any, error) {
	req, err := s.Apps.Parse(r)
	if err != nil {
		return nil, err
	}
	out := accessRequest{App: req.App(), Local: req.Local()}
	if p, err := s.user(r); err == nil {
		out.SignedIn, out.Name = true, p.Name
		out.Everyone = p.Owner() && len(s.People.All()) > 1
	}
	return out, nil
}

// decideAccess returns the address of the app with the decision of the user.
func (s *Server) decideAccess(_ http.ResponseWriter, r *http.Request) (any, error) {
	p, err := s.user(r)
	if err != nil {
		return nil, err
	}
	req, err := s.Apps.Parse(r)
	if err != nil {
		return nil, err
	}
	var in struct {
		Allow bool `json:"allow"`
	}
	if err := decode(r, &in); err != nil {
		return nil, err
	}
	address := req.Deny()
	if in.Allow {
		address = s.Apps.Allow(req, p)
	}
	return map[string]string{"url": address}, nil
}

func (s *Server) removeApp(_ http.ResponseWriter, r *http.Request, p *people.Person) (any, error) {
	return struct{}{}, p.Store.RemoveApp(r.Context(), r.PathValue("id"))
}
