package syncer

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"slices"
	"sync/atomic"
)

// Vendor names the cloud of an account.
type Vendor string

// Vendors whose clouds the service can read.
const (
	Xiaomi Vendor = "xiaomi"
	Huawei Vendor = "huawei"
)

// account is one login at a vendor. The Xiaomi account of the configuration has
// the ID "", all others have a file with their ID.
type account struct {
	id string
	login
	lastError atomic.Pointer[string] // of the last sync since the start, "" after a success
}

// login is what differs between the vendors.
type login interface {
	vendor() Vendor
	// owner returns an empty user if there is no account.
	owner() (user, region string, err error)
	// fingerprint identifies the login, to remember that it was refused.
	fingerprint() string
	// connect prepares a sync and returns what it can fetch, the most important
	// first. An error ends the sync of this account.
	connect(ctx context.Context, p *pull) ([]*part, error)
	// finish fetches what does not fit into parts.
	finish(ctx context.Context, p *pull) error
	// requests returns the number of requests of the last sync.
	requests() int
	forget() error
}

// Account describes a connected account.
type Account struct {
	ID        string
	Vendor    Vendor
	UserID    string
	Region    string
	Refused   bool   // the vendor refused the login, so there are no more syncs
	LastError string // of the last sync since the start of the service
}

// hash shortens an account to an ID. It is the same whenever the account is
// connected again, so that its data continues.
func hash(account string) string {
	sum := sha256.Sum256([]byte(account))
	return hex.EncodeToString(sum[:4])
}

func (s *Syncer) findAccounts() []*account {
	return append(s.findXiaomi(), s.findHuawei()...)
}

func (s *Syncer) list() []*account {
	s.accountsMu.Lock()
	defer s.accountsMu.Unlock()
	return slices.Clone(s.accounts)
}

// Accounts returns all connected accounts.
func (s *Syncer) Accounts(ctx context.Context) ([]Account, error) {
	out := []Account{}
	for _, a := range s.list() {
		user, region, err := a.owner()
		if err != nil {
			return nil, err
		}
		if user == "" {
			continue
		}
		refused, err := s.store.RefusedLogin(ctx, a.id)
		if err != nil {
			return nil, err
		}
		state := Account{ID: a.id, Vendor: a.vendor(), UserID: user, Region: region, Refused: refused == a.fingerprint()}
		if message := a.lastError.Load(); message != nil {
			state.LastError = *message
		}
		out = append(out, state)
	}
	return out, nil
}

// ready returns the accounts that can sync, ErrNoAccount or ErrHalted.
func (s *Syncer) ready(ctx context.Context) ([]*account, error) {
	states, err := s.Accounts(ctx)
	if err != nil {
		return nil, err
	}
	if len(states) == 0 {
		return nil, ErrNoAccount
	}
	var ready []*account
	for _, a := range s.list() {
		if slices.ContainsFunc(states, func(st Account) bool { return st.ID == a.id && !st.Refused }) {
			ready = append(ready, a)
		}
	}
	if len(ready) == 0 {
		return nil, ErrHalted
	}
	return ready, nil
}

// connect adds an account or replaces the one with the same ID. The caller holds
// the lock.
func (s *Syncer) connect(ctx context.Context, a *account) error {
	accounts := s.list()
	if i := indexOf(accounts, a.id); i >= 0 {
		accounts[i] = a
	} else {
		accounts = append(accounts, a)
	}
	s.setAccounts(accounts)
	return s.store.SetRefusedLogin(ctx, a.id, "")
}

// Disconnect forgets the login of an account. Its health data stays.
func (s *Syncer) Disconnect(ctx context.Context, id string) error {
	unlock, err := s.lock()
	if err != nil {
		return err
	}
	defer unlock()
	accounts := s.list()
	i := indexOf(accounts, id)
	if i < 0 {
		return nil
	}
	if err := accounts[i].forget(); err != nil {
		return err
	}
	if id != "" { // That of the configuration keeps its place.
		s.setAccounts(slices.Delete(accounts, i, i+1))
	}
	return s.store.SetRefusedLogin(ctx, id, "")
}

func indexOf(accounts []*account, id string) int {
	return slices.IndexFunc(accounts, func(a *account) bool { return a.id == id })
}

func (s *Syncer) setAccounts(accounts []*account) {
	s.accountsMu.Lock()
	defer s.accountsMu.Unlock()
	s.accounts = accounts
}
