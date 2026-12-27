package people

import (
	"encoding/json"
	"log/slog"
	"net/http"

	"github.com/arthurforster/pulsarium/internal/query"
)

// source tells the app about a connection. It must not contain anything about
// the health or the account, because the key for uploads cannot read data.
type source struct {
	Vendor string `json:"vendor"` // or query.PhoneConnection
	State  string `json:"state"`  // ok, syncing, refused or failed
	Last   int64  `json:"last"`   // Unix time of the last transfer, 0 means never
}

// listSources answers the app on the phone, which shows what is connected.
func (r *Registry) listSources(w http.ResponseWriter, req *http.Request) {
	p := r.Find(func(p *Person) bool { return p.Phone.Accepts(req) })
	if p == nil {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	sources, err := p.sources(req)
	if err != nil {
		slog.Error("cannot list the sources for the app", "error", err)
		http.Error(w, "database error", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(map[string]any{"sources": sources}) // Only the phone could be gone.
}

func (p *Person) sources(req *http.Request) ([]source, error) {
	accounts, err := p.Syncer.Accounts(req.Context())
	if err != nil {
		return nil, err
	}
	connections, err := p.Query.Connections(req.Context())
	if err != nil {
		return nil, err
	}
	out := []source{}
	for _, a := range accounts {
		state := "ok"
		switch {
		case a.Refused:
			state = "refused"
		case p.Syncer.Running():
			state = "syncing"
		case a.LastError != "":
			state = "failed"
		}
		out = append(out, source{string(a.Vendor), state, connections[a.ID].Last})
	}
	if last := connections[query.PhoneConnection].Last; last > 0 {
		out = append(out, source{query.PhoneConnection, "ok", last})
	}
	return out, nil
}
