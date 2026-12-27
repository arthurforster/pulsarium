package web

import (
	"net/http"

	"github.com/arthurforster/pulsarium/internal/people"
)

func (s *Server) addPerson(_ http.ResponseWriter, r *http.Request) (any, error) {
	var in person
	if err := decode(r, &in); err != nil {
		return nil, err
	}
	p, err := s.People.Add(r.Context(), in.Name)
	if err != nil {
		return nil, err
	}
	return person{p.ID, p.Name}, nil
}

func (s *Server) renamePerson(_ http.ResponseWriter, r *http.Request) (any, error) {
	var in person
	if err := decode(r, &in); err != nil {
		return nil, err
	}
	return struct{}{}, s.People.Rename(r.PathValue("id"), in.Name)
}

func (s *Server) removePerson(_ http.ResponseWriter, r *http.Request) (any, error) {
	return struct{}{}, s.People.Remove(r.PathValue("id"))
}

// newStartPassword returns a password with which the person has to choose an own
// one. The owner cannot lock themselves out with it.
func (s *Server) newStartPassword(_ http.ResponseWriter, r *http.Request) (any, error) {
	p := s.People.ByID(r.PathValue("id"))
	if p == nil || p.Owner() {
		return nil, people.ErrUnknown
	}
	password, err := p.NewStartPassword(r.Context())
	if err != nil {
		return nil, err
	}
	return map[string]string{"password": password}, nil
}
