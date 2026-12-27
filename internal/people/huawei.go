package people

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/arthurforster/pulsarium/internal/cloud"
	"github.com/arthurforster/pulsarium/internal/huawei"
)

const (
	maxLogin     = 16 << 10         // A code has about 400 characters.
	loginTimeout = 45 * time.Second // The app and the server wait for a minute.
)

// connectHuawei takes the login that the app on the phone has done. Its answer
// has a status for each kind of problem, see Upload.kt.
func (r *Registry) connectHuawei(w http.ResponseWriter, req *http.Request) {
	p := r.Find(func(p *Person) bool { return p.Phone.Accepts(req) })
	if p == nil {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	var in struct {
		Code string `json:"code"`
		Site string `json:"site"` // empty if the login did not show it
	}
	if json.NewDecoder(http.MaxBytesReader(w, req.Body, maxLogin)).Decode(&in) != nil || in.Code == "" {
		http.Error(w, "not a login", http.StatusBadRequest)
		return
	}
	ctx, cancel := context.WithTimeout(req.Context(), loginTimeout)
	defer cancel()
	err := p.Syncer.ConnectHuawei(ctx, cmp.Or(in.Site, huawei.Europe), in.Code)
	if err == nil {
		p.FirstSync()
		w.WriteHeader(http.StatusNoContent)
		return
	}
	slog.Warn("cannot connect the account at Huawei", "cause", err)
	_, refused := errors.AsType[*cloud.RefusedError](err)
	if refused || errors.Is(err, cloud.ErrLogin) {
		http.Error(w, err.Error(), http.StatusUnprocessableEntity)
		return
	}
	http.Error(w, "failed, try again later", http.StatusServiceUnavailable)
}
