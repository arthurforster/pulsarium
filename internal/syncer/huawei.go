package syncer

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"time"

	"github.com/arthurforster/pulsarium/internal/huawei"
)

const huaweiPrefix = "huawei-"

// huaweiLogin has a file with the tokens, which change several times a day.
type huaweiLogin struct {
	path    string
	options huawei.Options
	client  *huawei.Client // of the last sync
}

func (s *Syncer) findHuawei() (accounts []*account) {
	for _, id := range s.findIDs(huaweiPrefix) {
		accounts = append(accounts, s.newHuawei(id))
	}
	return accounts
}

func (s *Syncer) newHuawei(id string) *account {
	l := &huaweiLogin{path: s.accountPath(huaweiPrefix, id), options: s.huawei}
	l.options.Load, l.options.Save = l.load, l.save
	return &account{id: id, login: l}
}

// ConnectHuawei adds an account, or renews its login. code is the result of a
// login on the page of Huawei. It works once, so this waits for a running sync
// before it uses it.
func (s *Syncer) ConnectHuawei(ctx context.Context, site, code string) error {
	return WhenIdle(ctx, func() error {
		unlock, err := s.lock()
		if err != nil {
			return err
		}
		defer unlock()
		tokens, err := huawei.New(s.huawei).SignIn(ctx, site, code)
		if err != nil {
			return err
		}
		a := s.newHuawei(hash(string(Huawei) + "\x00" + tokens.UserID))
		if err := writeSecret(s.accountPath(huaweiPrefix, a.id), tokens); err != nil {
			return err
		}
		s.huaweiConnected.Store(s.now().Unix())
		return s.connect(ctx, a)
	})
}

// HuaweiConnected returns the Unix time of the last ConnectHuawei since the
// start of the service, or 0.
func (s *Syncer) HuaweiConnected() int64 { return s.huaweiConnected.Load() }

// WhenIdle calls f again as long as it returns ErrBusy.
func WhenIdle(ctx context.Context, f func() error) error {
	for {
		err := f()
		if !errors.Is(err, ErrBusy) {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(time.Second):
		}
	}
}

func (*huaweiLogin) vendor() Vendor { return Huawei }

func (l *huaweiLogin) load() (huawei.Tokens, error) {
	var tokens huawei.Tokens
	data, err := os.ReadFile(l.path)
	if errors.Is(err, fs.ErrNotExist) { // removed by another process
		return tokens, nil
	}
	if err != nil {
		return tokens, err
	}
	if json.Unmarshal(data, &tokens) == nil && huawei.ValidSite(tokens.Site) {
		return tokens, nil
	}
	return huawei.Tokens{}, nil // A damaged login is like none, the user can connect it again.
}

func (l *huaweiLogin) save(tokens huawei.Tokens) error { return writeSecret(l.path, tokens) }

func (l *huaweiLogin) owner() (user, region string, err error) {
	tokens, err := l.load()
	return tokens.UserID, "", err // The account decides the region.
}

func (l *huaweiLogin) fingerprint() string {
	tokens, _ := l.load() // Without tokens the login cannot have been refused.
	sum := sha256.Sum256([]byte(string(Huawei) + "\x00" + tokens.Refresh))
	return hex.EncodeToString(sum[:])
}

func (l *huaweiLogin) forget() error { return removeFile(l.path) }

func (l *huaweiLogin) requests() int {
	if l.client != nil {
		return l.client.Requests()
	}
	return 0
}

func (l *huaweiLogin) connect(ctx context.Context, p *pull) (parts []*part, err error) {
	client := huawei.New(l.options)
	l.client = client
	if err := p.batch.PutSource(ctx, huawei.SourceID, "Huawei Health", ""); err != nil {
		return nil, &storeError{err}
	}
	for i, st := range huawei.Streams {
		parts = append(parts, &part{name: st.Name, core: st.Core, lead: i == 0,
			fetch: func(ctx context.Context, from, to time.Time) (found, unreadable int, err error) {
				records, err := client.Fetch(ctx, st, from, to)
				if err != nil {
					return 0, 0, err
				}
				found = len(records.Samples) + len(records.Nights) + len(records.Workouts)
				return found, records.Unreadable, p.put(ctx, records)
			}})
	}
	return parts, nil
}

func (*huaweiLogin) finish(context.Context, *pull) error { return nil }

func (p *pull) put(ctx context.Context, records huawei.Records) error {
	for _, s := range records.Samples {
		if err := p.batch.PutSample(ctx, s); err != nil {
			return &storeError{err}
		}
	}
	for _, n := range records.Nights {
		if err := p.batch.PutSleep(ctx, n); err != nil {
			return &storeError{err}
		}
	}
	for _, w := range records.Workouts {
		if err := p.batch.PutWorkout(ctx, w); err != nil {
			return &storeError{err}
		}
	}
	return nil
}
