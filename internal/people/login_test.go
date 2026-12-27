package people_test

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/arthurforster/pulsarium/internal/auth"
	"github.com/arthurforster/pulsarium/internal/config"
	"github.com/arthurforster/pulsarium/internal/people"
	"github.com/arthurforster/pulsarium/internal/store"
)

func TestMain(m *testing.M) {
	auth.HashRounds = 1000
	os.Exit(m.Run())
}

func TestPrepare(t *testing.T) {
	cfg := config.Config{DataDir: t.TempDir()}
	first, err := people.Prepare(cfg)
	if err != nil || len(first.Secret) < config.MinTokenLength || first.MCPToken != "" {
		t.Fatalf("prepare = %v", err)
	}
	if again, err := people.Prepare(cfg); err != nil || again.Secret != first.Secret {
		t.Errorf("another secret after a restart, %v", err)
	}
	if info, err := os.Stat(filepath.Join(cfg.DataDir, "secret")); err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("secret: %v %v", info.Mode(), err)
	}

	existing := config.Config{DataDir: t.TempDir()}
	if err := os.WriteFile(filepath.Join(existing.DataDir, "pulsarium.db"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	for name, cfg := range map[string]config.Config{
		"data without its token": existing,
		"short token":            {DataDir: t.TempDir(), MCPToken: "short"},
		"account in the file":    {DataDir: t.TempDir(), PassToken: "x"},
	} {
		if _, err := people.Prepare(cfg); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
}

func TestRemovedToken(t *testing.T) {
	token := strings.Repeat("x", config.MinTokenLength)
	cfg := config.Config{DataDir: t.TempDir(), Location: time.UTC, MCPToken: token, PassToken: "x"}
	open := func() *people.Registry {
		t.Helper()
		prepared, err := people.Prepare(cfg)
		if err != nil {
			t.Fatal(err)
		}
		reg, err := people.Open(t.Context(), prepared)
		if err != nil {
			t.Fatal(err)
		}
		return reg
	}
	reg := open()
	key := reg.Owner().Keys.Key("upload")
	if reg.ByToken(token) == nil {
		t.Error("the configured token was refused")
	}
	if err := reg.Close(); err != nil {
		t.Fatal(err)
	}

	cfg.MCPToken = ""
	reg = open()
	defer reg.Close()
	if reg.Owner().Keys.Key("upload") != key {
		t.Error("the keys changed without the token")
	}
	if reg.ByToken(token) != nil {
		t.Error("the removed token still gives access")
	}
	// The cloud can deliver data at any time, so only the old token opens it.
	if _, _, err := reg.LogIn(t.Context(), people.Login{Name: "admin", Password: "changeme"}); !errors.Is(err, people.ErrLogin) {
		t.Errorf("default password: %v", err)
	}
	if _, incomplete, err := reg.LogIn(t.Context(), people.Login{Name: "admin", Password: token}); err != nil || !incomplete {
		t.Errorf("old token at the first login: %v %v", incomplete, err)
	}
}

func TestFirstLogin(t *testing.T) {
	cfg, err := people.Prepare(config.Config{DataDir: t.TempDir(), Location: time.UTC})
	if err != nil {
		t.Fatal(err)
	}
	reg, err := people.Open(t.Context(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer reg.Close()
	start := people.Login{Name: "admin", Password: "changeme"}
	if _, incomplete, err := reg.LogIn(t.Context(), start); err != nil || !incomplete {
		t.Fatalf("first login: %v %v", incomplete, err)
	}

	// Data from a backup must not be open to everybody.
	owner := reg.Owner()
	id, err := owner.Store.SaveNote(t.Context(), store.Note{Day: "2026-01-01", Until: "2026-01-01", Kind: store.NoteEvent, Text: "x"}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := reg.LogIn(t.Context(), start); !errors.Is(err, people.ErrLogin) {
		t.Errorf("the default password opens data: %v", err)
	}
	if err := owner.Store.DeleteNote(t.Context(), id); err != nil {
		t.Fatal(err)
	}

	account := start
	account.NewName, account.NewPassword = "Bert", "changeme"
	if _, _, err := reg.LogIn(t.Context(), account); !errors.Is(err, people.ErrPassword) {
		t.Errorf("the default password was kept: %v", err)
	}
	account.NewPassword = "own password"
	p, incomplete, err := reg.LogIn(t.Context(), account)
	if err != nil || incomplete || p.Name != "Bert" {
		t.Fatalf("new account: %v %v", incomplete, err)
	}
	if _, _, err := reg.LogIn(t.Context(), start); !errors.Is(err, people.ErrLogin) {
		t.Errorf("admin still works: %v", err)
	}

	// The command "password" helps an owner who has forgotten it.
	password, err := p.NewStartPassword(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if _, incomplete, err := reg.LogIn(t.Context(), people.Login{Name: "bert", Password: password}); err != nil || !incomplete {
		t.Errorf("start password: %v %v", incomplete, err)
	}
}
