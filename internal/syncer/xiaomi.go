package syncer

import (
	"context"
	"errors"
	"path/filepath"
	"time"

	"github.com/arthurforster/pulsarium/internal/cloud"
	"github.com/arthurforster/pulsarium/internal/xiaomi"
)

const xiaomiPrefix = "account-"

// xiaomiLogin keeps its sessions between two syncs.
type xiaomiLogin struct {
	id     string
	cred   *credentialStore
	client *xiaomi.Client
	home   xiaomi.Home
	pull   *xiaomiPull // the current sync
}

// findXiaomi returns the configured account and those with a file.
func (s *Syncer) findXiaomi() []*account {
	accounts := []*account{s.newXiaomi("")}
	for _, id := range s.findIDs(xiaomiPrefix) {
		accounts = append(accounts, s.newXiaomi(id))
	}
	return accounts
}

func (s *Syncer) newXiaomi(id string) *account {
	l := &xiaomiLogin{id: id, cred: &credentialStore{path: s.accountPath(xiaomiPrefix, id)}}
	if id == "" {
		l.cred = &credentialStore{configured: s.configured(), path: filepath.Join(s.store.Dir(), "token.json")}
	}
	options := s.xiaomi
	options.Load, options.Save = l.cred.load, l.cred.save
	l.client, l.home = xiaomi.New(options), xiaomi.NewHome(options)
	return &account{id: id, login: l}
}

func (s *Syncer) configured() xiaomi.Credentials {
	return xiaomi.Credentials{UserID: s.cfg.UserID, PassToken: s.cfg.PassToken, Region: s.cfg.Region}
}

// BeginSignIn starts a login at Xiaomi that the user completes in a browser.
func (s *Syncer) BeginSignIn(ctx context.Context) (*xiaomi.SignIn, error) {
	return xiaomi.New(s.xiaomi).BeginSignIn(ctx)
}

// ConnectXiaomi adds an account, or renews the login of one that is already
// there. Nothing changes if Xiaomi refuses the credentials.
func (s *Syncer) ConnectXiaomi(ctx context.Context, cred xiaomi.Credentials) error {
	unlock, err := s.lock()
	if err != nil {
		return err
	}
	defer unlock()
	try := s.xiaomi
	try.Load = func() (xiaomi.Credentials, error) { return cred, nil }
	try.Save = func(renewed xiaomi.Credentials) error { cred = renewed; return nil }
	if err := xiaomi.New(try).Login(ctx); err != nil {
		return err
	}
	id := hash(cred.UserID + "\x00" + cred.Region)
	if c := s.configured(); c.UserID == cred.UserID && c.Region == cred.Region {
		id = ""
	}
	a := s.newXiaomi(id)
	if err := a.login.(*xiaomiLogin).cred.save(cred); err != nil {
		return err
	}
	return s.connect(ctx, a)
}

func (*xiaomiLogin) vendor() Vendor { return Xiaomi }

func (l *xiaomiLogin) owner() (user, region string, err error) {
	cred, err := l.cred.load()
	if cred.PassToken == "" {
		return "", "", err
	}
	return cred.UserID, cred.Region, err
}

func (l *xiaomiLogin) fingerprint() string { return l.cred.fingerprint() }

func (l *xiaomiLogin) requests() int { return l.client.Requests() + l.home.Requests() }

func (l *xiaomiLogin) forget() error {
	if l.id != "" {
		return removeFile(l.cred.path)
	}
	return l.cred.save(xiaomi.Credentials{}) // The file overrides the configuration.
}

// session is the state of a login during a sync.
type session struct {
	client   *xiaomi.Client
	worked   bool // a request succeeded with the current login
	relogged bool // a new session was already tried
}

// ask sends a request. If the session was refused, it logs in once per sync
// and tries again. A refusal after that concerns the request, not the login,
// provided that another request worked.
func (s *session) ask(ctx context.Context, request func() error) error {
	err := request()
	if errors.Is(err, cloud.ErrSession) && !s.relogged {
		s.relogged = true
		if err := s.client.Login(ctx); err != nil {
			return err
		}
		err = request()
	}
	if err == nil {
		s.worked = true
	}
	if errors.Is(err, cloud.ErrSession) && s.worked {
		return &cloud.RefusedError{Reason: "not allowed for this account"}
	}
	return err
}

// xiaomiPull is the sync of an account at Xiaomi.
type xiaomiPull struct {
	*pull
	login         *xiaomiLogin
	fitness, home session
}

func (l *xiaomiLogin) connect(ctx context.Context, common *pull) (parts []*part, err error) {
	l.client.ResetBudget()
	l.home.ResetBudget()
	p := &xiaomiPull{pull: common, login: l, fitness: session{client: l.client}, home: session{client: l.home.Client}}
	l.pull = p
	if err := p.devices(ctx); err != nil {
		return nil, err
	}
	for _, st := range streams {
		parts = append(parts, &part{name: st.name, core: st.core, lead: st.name == "steps", wide: true,
			fetch: func(ctx context.Context, from, to time.Time) (found, unreadable int, err error) {
				var items []xiaomi.Item
				if err := p.fitness.ask(ctx, func() (err error) {
					items, err = st.fetch(ctx, l.client, from, to)
					return err
				}); err != nil {
					return 0, 0, err
				}
				if unreadable, err = st.save(ctx, p.batch, items, p.cfg.Location); err != nil {
					return 0, 0, &storeError{err}
				}
				return len(items), unreadable, nil
			}})
	}
	return parts, nil
}

func (l *xiaomiLogin) finish(ctx context.Context, common *pull) error {
	if !common.first {
		return nil
	}
	return l.pull.weighings(ctx)
}

// devices stores the names of the data sources. They are not essential: if the
// request is refused, the first stream shows whether the login works.
func (p *xiaomiPull) devices(ctx context.Context) error {
	var devices []xiaomi.Device
	err := p.fitness.ask(ctx, func() (err error) {
		devices, err = p.login.client.Devices(ctx)
		return err
	})
	if err != nil {
		if isRefusal(err) || errors.Is(err, cloud.ErrSession) {
			return nil
		}
		return err
	}
	for _, d := range devices {
		if err := p.batch.PutSource(ctx, d.ID, d.Name, d.Model); err != nil {
			return &storeError{err}
		}
	}
	return nil
}
