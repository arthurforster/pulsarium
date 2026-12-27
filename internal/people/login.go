package people

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/arthurforster/pulsarium/internal/auth"
	"github.com/arthurforster/pulsarium/internal/config"
	"github.com/arthurforster/pulsarium/internal/store"
)

const (
	// StartName is the name of the owner until the first login, which replaces it.
	StartName = "admin"

	defaultPassword   = "changeme"
	secretFile        = "secret"
	minPassword       = 10  // characters
	maxPassword       = 200 // characters
	startPasswordSize = 12  // 60 random bits
)

// Reasons why a login is refused.
var (
	ErrLogin    = errors.New("wrong name or password")
	ErrPassword = fmt.Errorf("a password needs %d to %d characters and must be new", minPassword, maxPassword)
)

// Prepare completes the configuration of the service with the secret from which
// all keys are derived. It is the configured token, or a random one for a new
// installation. A file keeps it, so that the token can be removed later.
func Prepare(cfg config.Config) (config.Config, error) {
	path := filepath.Join(cfg.DataDir, secretFile)
	stored, err := os.ReadFile(path) //nolint:gosec // The directory comes from the configuration.
	isNew := errors.Is(err, fs.ErrNotExist)
	if err != nil && !isNew {
		return cfg, err
	}
	switch {
	case cfg.MCPToken != "":
		if len(cfg.MCPToken) < config.MinTokenLength {
			return cfg, fmt.Errorf("MCP_TOKEN needs at least %d characters", config.MinTokenLength)
		}
		cfg.Secret = cfg.MCPToken
	case !isNew:
		if len(stored) < config.MinTokenLength {
			return cfg, fmt.Errorf("the file %s is damaged", path)
		}
		cfg.Secret = string(stored)
	case store.Exists(cfg.DataDir):
		return cfg, errors.New("start once with the MCP_TOKEN that belongs to the existing data. A new one works, too, but ends all connections")
	case cfg.PassToken != "":
		return cfg, errors.New("MI_PASS_TOKEN needs MCP_TOKEN at the first start. Without both, connect the account in the web interface")
	default:
		cfg.Secret = rand.Text() + rand.Text()
	}
	if cfg.Secret == string(stored) {
		return cfg, nil
	}
	if err := os.WriteFile(path+".tmp", []byte(cfg.Secret), 0o600); err != nil { //nolint:gosec // The directory comes from the configuration.
		return cfg, err
	}
	return cfg, store.ReplaceFile(path+".tmp", path)
}

// Login is what a user enters. The new values are needed if the password is a
// temporary one, and optional otherwise.
type Login struct {
	Name        string `json:"name"`
	Password    string `json:"password"`
	NewName     string `json:"new_name"` // only for the first login of the owner
	NewPassword string `json:"new_password"`
}

// LogIn checks a login and stores a new password. With incomplete the user has
// to choose a new password first and is not logged in.
func (r *Registry) LogIn(ctx context.Context, in Login) (p *Person, incomplete bool, err error) {
	p, start, err := r.check(ctx, strings.TrimSpace(in.Name), in.Password)
	if err != nil {
		return nil, false, err
	}
	if in.NewPassword == "" {
		return p, start, nil
	}
	if n := utf8.RuneCountInString(in.NewPassword); n < minPassword || n > maxPassword || in.NewPassword == in.Password {
		return nil, false, ErrPassword
	}
	hash, err := auth.HashPassword(in.NewPassword)
	if err != nil {
		return nil, false, err
	}
	if start && p.Owner() {
		if err := r.Rename(p.ID, in.NewName); err != nil {
			return nil, false, err
		}
	}
	if err := p.Store.SetPassword(ctx, hash, false); err != nil {
		return nil, false, err
	}
	return r.ByID(p.ID), false, nil
}

// check returns the person with this name and password. start means that the
// password has to be changed.
func (r *Registry) check(ctx context.Context, name, password string) (_ *Person, start bool, err error) {
	hash := ""
	p := r.Find(func(p *Person) bool { return p.Name != "" && strings.EqualFold(p.Name, name) })
	if owner := r.Owner(); strings.EqualFold(name, StartName) {
		first, err := r.FirstLogin(ctx)
		if err != nil {
			return nil, false, err
		}
		if first == FirstDefault && password == defaultPassword || first == FirstToken && r.keys.Matches(strings.TrimSpace(password)) {
			return owner, true, nil
		}
		_, temporary, err := owner.Store.Password(ctx)
		if err != nil {
			return nil, false, err
		}
		if temporary {
			p = owner
		}
	}
	if p != nil {
		if hash, start, err = p.Store.Password(ctx); err != nil {
			return nil, false, err
		}
	}
	if !auth.CheckPassword(hash, password) {
		return nil, false, ErrLogin
	}
	return p, start, nil
}

// Passwords for the first login of the owner.
const (
	FirstDefault = "default" // the one that everybody knows
	FirstToken   = "token"   // the configured token
)

// FirstLogin tells how the owner logs in for the first time. It is empty after
// that, and if there is already data that the default password must not open.
func (r *Registry) FirstLogin(ctx context.Context) (string, error) {
	hash, _, err := r.Owner().Store.Password(ctx)
	switch {
	case err != nil || hash != "":
		return "", err
	case r.cfg.MCPToken != "" || r.cfg.PassToken != "": // Data can arrive before the login.
		return FirstToken, nil
	}
	if empty, err := r.Owner().Store.Empty(ctx); err != nil || !empty {
		return "", err
	}
	return FirstDefault, nil
}

// NewStartPassword replaces the password of the person by a random one, which
// has to be changed at the next login. It ends all sessions.
func (p *Person) NewStartPassword(ctx context.Context) (string, error) {
	password := rand.Text()[:startPasswordSize]
	hash, err := auth.HashPassword(password)
	if err != nil {
		return "", err
	}
	return password, p.Store.SetPassword(ctx, hash, true)
}
