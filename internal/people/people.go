// Package people keeps the members of a family apart. Each person has an own
// directory with a database, own accounts and own keys, so that no query can mix
// up their data.
package people

import (
	"cmp"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/arthurforster/pulsarium/internal/auth"
	"github.com/arthurforster/pulsarium/internal/config"
	"github.com/arthurforster/pulsarium/internal/phone"
	"github.com/arthurforster/pulsarium/internal/query"
	"github.com/arthurforster/pulsarium/internal/store"
	"github.com/arthurforster/pulsarium/internal/syncer"
)

// OwnerID is the ID of the person who logged in first. This person can see
// and manage all others, and their data is directly in the data directory.
const OwnerID = "owner"

const (
	fileName  = "people.json"
	directory = "people" // has a directory for everybody but the owner

	maxPeople     = 10
	maxNameLength = 40 // characters
)

// Reasons why a change is refused.
var (
	ErrName    = fmt.Errorf("a name needs 1 to %d characters, must be unique and not %q", maxNameLength, StartName)
	ErrTooMany = fmt.Errorf("no more than %d people are possible", maxPeople)
	ErrUnknown = errors.New("there is no such person")
)

// Person has everything that belongs to one person. It does not change: after a
// new name the Registry has a new one.
type Person struct {
	ID       string
	Name     string // for the login, empty for the owner before the first one
	Keys     auth.Keys
	Lifetime context.Context //nolint:containedctx // Work in the background ends with it.
	Store    *store.Store
	Query    *query.Querier
	Syncer   *syncer.Syncer
	Phone    *phone.Service

	secret   string
	cancel   context.CancelFunc
	schedule *sync.WaitGroup
}

// Owner reports whether the person can manage the others.
func (p *Person) Owner() bool { return p.ID == OwnerID }

// entry is a person in the file.
type entry struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Secret string `json:"secret,omitempty"` // part of all keys. Without the configured token it is worthless.
}

// Registry knows all people. It is safe for concurrent use.
type Registry struct {
	lifetime context.Context //nolint:containedctx // Lifetime of the service.
	cfg      config.Config
	options  []syncer.Option
	keys     auth.Keys
	uploads  sync.Mutex // One upload at a time limits the memory.

	change    sync.Mutex // held during a change of the people
	mu        sync.RWMutex
	people    []*Person // the owner first
	scheduled bool
}

// Open opens the data of all people. All work in the background ends with ctx.
func Open(ctx context.Context, cfg config.Config, options ...syncer.Option) (*Registry, error) {
	r := &Registry{lifetime: ctx, cfg: cfg, keys: auth.New(cmp.Or(cfg.Secret, cfg.MCPToken)), options: append(slices.Clone(options), syncer.WithTurn(syncer.NewTurn()))}
	entries, err := r.load()
	if err != nil {
		return nil, err
	}
	for _, e := range entries {
		p, err := r.open(ctx, e)
		if err != nil {
			return nil, errors.Join(fmt.Errorf("data of %s: %w", e.ID, err), r.Close())
		}
		r.people = append(r.people, p)
	}
	return r, nil
}

func (r *Registry) load() ([]entry, error) {
	data, err := os.ReadFile(filepath.Join(r.cfg.DataDir, fileName))
	if errors.Is(err, fs.ErrNotExist) {
		return []entry{{ID: OwnerID}}, nil
	}
	if err != nil {
		return nil, err
	}
	var entries []entry
	if err := json.Unmarshal(data, &entries); err != nil {
		return nil, fmt.Errorf("%s: %w", fileName, err)
	}
	for i, e := range entries {
		// The ID becomes a path, and without a secret the keys could be guessed.
		if (i == 0) != (e.ID == OwnerID) || i > 0 && (!isRandom(e.ID) || !isRandom(e.Secret)) {
			return nil, fmt.Errorf("%s: invalid entry %d", fileName, i+1)
		}
	}
	if len(entries) == 0 {
		return nil, fmt.Errorf("%s: no entries", fileName)
	}
	return entries, nil
}

// save writes the file. The caller holds r.change.
func (r *Registry) save(people []*Person) error {
	entries := make([]entry, len(people))
	for i, p := range people {
		entries[i] = entry{p.ID, p.Name, p.secret}
	}
	data, err := json.Marshal(entries) //nolint:gosec // The file is only readable for the service.
	if err != nil {
		return err
	}
	path := filepath.Join(r.cfg.DataDir, fileName)
	if err := os.WriteFile(path+".tmp", data, 0o600); err != nil {
		return err
	}
	if err := store.ReplaceFile(path+".tmp", path); err != nil {
		return err
	}
	r.mu.Lock()
	r.people = people
	r.mu.Unlock()
	return nil
}

func (r *Registry) dir(id string) string { return filepath.Join(r.cfg.DataDir, directory, id) }

func (r *Registry) open(ctx context.Context, e entry) (*Person, error) {
	cfg, keys := r.cfg, r.keys
	if e.ID != OwnerID {
		cfg.DataDir, cfg.UserID, cfg.PassToken = r.dir(e.ID), "", ""
		keys = auth.New(r.keys.Key("person " + e.ID + " " + e.Secret))
		if err := os.MkdirAll(cfg.DataDir, 0o700); err != nil {
			return nil, err
		}
	}
	st, err := store.Open(ctx, cfg.DataDir)
	if err != nil {
		return nil, err
	}
	lifetime, cancel := context.WithCancel(r.lifetime)
	return &Person{
		ID: e.ID, Name: e.Name, Keys: keys, Lifetime: lifetime, Store: st,
		Query:  query.New(st.Reader(), cfg.Location, time.Now),
		Syncer: syncer.New(cfg, st, r.options...),
		Phone:  phone.New(st, cfg.Location, keys, cfg.BackupKeep, time.Now),
		secret: e.Secret, cancel: cancel, schedule: &sync.WaitGroup{},
	}, nil
}

// close ends all work for the person and closes the database.
func (p *Person) close() error {
	p.cancel()
	p.schedule.Wait()
	p.Syncer.Wait()
	return p.Store.Close()
}

// Close waits for the end of all work. The lifetime of the Registry must have
// ended, or nothing may run in the background.
func (r *Registry) Close() error {
	var errs []error
	for _, p := range r.All() {
		errs = append(errs, p.close())
	}
	return errors.Join(errs...)
}

// RunSchedules starts the scheduled syncs of all people, also of later ones.
func (r *Registry) RunSchedules() {
	r.change.Lock()
	defer r.change.Unlock()
	r.scheduled = true
	for _, p := range r.All() {
		p.runSchedule()
	}
}

// FirstSync fetches the data of a new account at once.
func (p *Person) FirstSync() {
	if _, err := p.Syncer.Start(p.Lifetime, syncer.ReasonConnect, 0); err != nil {
		slog.Info("the first sync has to wait", "cause", err)
	}
}

func (p *Person) runSchedule() {
	p.schedule.Go(func() { p.Syncer.RunSchedule(p.Lifetime) }) // Ends with Lifetime.
}

// All returns all people, the owner first.
func (r *Registry) All() []*Person {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return slices.Clone(r.people)
}

// Owner returns the person with the configured token.
func (r *Registry) Owner() *Person { return r.All()[0] }

// Find returns the first person that matches, or nil.
func (r *Registry) Find(match func(*Person) bool) *Person {
	people := r.All()
	if i := slices.IndexFunc(people, match); i >= 0 {
		return people[i]
	}
	return nil
}

// ByID returns nil for an unknown ID.
func (r *Registry) ByID(id string) *Person {
	return r.Find(func(p *Person) bool { return p.ID == id })
}

// ByToken returns the person that the token belongs to, or nil. That of the owner
// only works while it is configured.
func (r *Registry) ByToken(token string) *Person {
	return r.Find(func(p *Person) bool { return p.Keys.Matches(token) && (!p.Owner() || r.cfg.MCPToken != "") })
}

// ByName ignores the case. The error lists the known names.
func (r *Registry) ByName(name string) (*Person, error) {
	name = strings.TrimSpace(name)
	if p := r.Find(func(p *Person) bool { return p.Name != "" && strings.EqualFold(p.Name, name) }); p != nil {
		return p, nil
	}
	var names []string
	for _, p := range r.All() {
		if p.Name != "" {
			names = append(names, p.Name)
		}
	}
	return nil, fmt.Errorf("unknown person %q, known are: %s", name, strings.Join(names, ", "))
}

// Add creates a person.
func (r *Registry) Add(ctx context.Context, name string) (*Person, error) {
	r.change.Lock()
	defer r.change.Unlock()
	name, err := r.checkName(name, "")
	if err != nil {
		return nil, err
	}
	people := r.All()
	if len(people) >= maxPeople {
		return nil, ErrTooMany
	}
	e := entry{ID: random(), Name: name, Secret: random()}
	p, err := r.open(ctx, e)
	if err != nil {
		return nil, errors.Join(err, os.RemoveAll(r.dir(e.ID)))
	}
	if err := r.save(append(people, p)); err != nil {
		return nil, errors.Join(err, p.close(), os.RemoveAll(r.dir(e.ID)))
	}
	if r.scheduled {
		p.runSchedule()
	}
	return p, nil
}

// Rename changes the name of a person.
func (r *Registry) Rename(id, name string) error {
	r.change.Lock()
	defer r.change.Unlock()
	name, err := r.checkName(name, id)
	if err != nil {
		return err
	}
	people := r.All()
	i := slices.IndexFunc(people, func(p *Person) bool { return p.ID == id })
	if i < 0 {
		return ErrUnknown
	}
	renamed := *people[i]
	renamed.Name = name
	people[i] = &renamed
	return r.save(people)
}

// Remove deletes a person with all data. It is not possible for the owner.
func (r *Registry) Remove(id string) error {
	r.change.Lock()
	defer r.change.Unlock()
	people := r.All()
	i := slices.IndexFunc(people, func(p *Person) bool { return p.ID == id && !p.Owner() })
	if i < 0 {
		return ErrUnknown
	}
	p := people[i]
	if err := r.save(slices.Delete(people, i, i+1)); err != nil {
		return err
	}
	r.uploads.Lock() // A running upload would write to the directory.
	defer r.uploads.Unlock()
	return errors.Join(p.close(), os.RemoveAll(r.dir(id)))
}

// checkName returns the name without surrounding spaces. except is the ID of the
// person who may already have it.
func (r *Registry) checkName(name, except string) (string, error) {
	name = strings.TrimSpace(name)
	length := utf8.RuneCountInString(name)
	taken := r.Find(func(p *Person) bool { return p.ID != except && strings.EqualFold(p.Name, name) })
	if length == 0 || length > maxNameLength || !utf8.ValidString(name) || strings.ContainsFunc(name, unicode.IsControl) ||
		strings.EqualFold(name, StartName) || taken != nil {
		return "", ErrName
	}
	return name, nil
}

// Register adds the endpoints for phones to mux. The key tells whose phone it is.
func (r *Registry) Register(mux *http.ServeMux) {
	mux.HandleFunc("GET /upload", r.listSources)
	mux.HandleFunc("POST /upload/huawei", r.connectHuawei)
	mux.HandleFunc("POST /upload", func(w http.ResponseWriter, req *http.Request) {
		accepts := func(p *Person) bool { return p.Phone.Accepts(req) }
		if r.Find(accepts) == nil {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		r.uploads.Lock()
		defer r.uploads.Unlock()
		p := r.Find(accepts) // The person can be gone after the wait.
		if p == nil {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		p.Phone.Upload(w, req)
	})
}

const randomBytes = 16

func random() string {
	b := make([]byte, randomBytes)
	_, _ = rand.Read(b) // Never fails.
	return hex.EncodeToString(b)
}

func isRandom(s string) bool {
	b, err := hex.DecodeString(s)
	return err == nil && len(b) == randomBytes
}
