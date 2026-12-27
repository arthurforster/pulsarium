package main

import (
	"bytes"
	"context"
	"maps"
	"net"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/arthurforster/pulsarium/internal/syncer"
	"github.com/arthurforster/pulsarium/internal/xiaomi"
	"github.com/arthurforster/pulsarium/internal/xiaomitest"
)

func environment(t *testing.T, vars map[string]string) func(string) string {
	t.Helper()
	all := map[string]string{"DATA_DIR": t.TempDir(), "SYNC_TIMES": "off", "MI_USER_ID": "42", "MI_PASS_TOKEN": "pass"}
	maps.Copy(all, vars)
	return func(name string) string { return all[name] }
}

func useCloud(t *testing.T) {
	t.Helper()
	cloud := xiaomitest.Start(t, "pass")
	syncerOptions = []syncer.Option{syncer.WithXiaomi(func(o *xiaomi.Options) {
		o.LoginURL, o.DataURL, o.HTTPClient = cloud.LoginURL(), cloud.URL(), &http.Client{Timeout: 5 * time.Second}
	})}
	t.Cleanup(func() { syncerOptions = nil })
}

func TestCommands(t *testing.T) {
	useCloud(t)
	getenv := environment(t, nil)
	command := func(args ...string) (string, error) {
		var out bytes.Buffer
		err := run(t.Context(), args, getenv, &out)
		return strings.TrimSpace(out.String()), err
	}
	for _, tt := range []struct{ args, want string }{
		{"version", version},
		{"help", usage},
		{"sync -days 2", "ok, 0 rows changed"},
		{"resume", ""},
	} {
		if got, err := command(strings.Fields(tt.args)...); err != nil || got != tt.want {
			t.Errorf("%s = %q, %v, want %q", tt.args, got, err, tt.want)
		}
	}
	path, err := command("backup")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := command("verify", path); err != nil {
		t.Errorf("verify = %v", err)
	}
	if err := os.WriteFile(path, []byte("damaged"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, args := range []string{"verify " + path, "verify", "sync", "sync -days 400", "sync -x", "nonsense"} {
		if _, err := command(strings.Fields(args)...); err == nil {
			t.Errorf("%s = nil, want an error", args)
		}
	}
}

func TestServe(t *testing.T) {
	listener, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	address := listener.Addr().String()
	if err := listener.Close(); err != nil {
		t.Fatal(err)
	}
	getenv := environment(t, map[string]string{"LISTEN": address, "MCP_TOKEN": strings.Repeat("x", 32), "SYNC_TIMES": "07:30"})
	useCloud(t)

	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	done := make(chan error, 1)
	go func() { done <- run(ctx, nil, getenv, os.Stdout) }()
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		err := run(t.Context(), []string{"healthcheck"}, getenv, os.Stdout)
		if err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("healthcheck = %v", err)
		}
	}
	if err := run(t.Context(), nil, getenv, os.Stdout); err == nil {
		t.Error("a second service on the same port started")
	}
	stop()
	if err := <-done; err != nil {
		t.Errorf("serve = %v, want nil after a stop", err)
	}
	if err := run(t.Context(), []string{"healthcheck"}, getenv, os.Stdout); err == nil {
		t.Error("healthcheck = nil without a service")
	}
}

func TestServeNeedsLongToken(t *testing.T) {
	err := run(t.Context(), []string{"serve"}, environment(t, map[string]string{"MCP_TOKEN": "short"}), os.Stdout)
	if err == nil || !strings.Contains(err.Error(), "MCP_TOKEN") {
		t.Errorf("serve = %v, want an error about MCP_TOKEN", err)
	}
}
