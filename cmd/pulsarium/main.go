// Command pulsarium collects the data of health devices in SQLite and serves it
// to MCP clients.
package main

import (
	"cmp"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/arthurforster/pulsarium/internal/config"
	"github.com/arthurforster/pulsarium/internal/people"
	"github.com/arthurforster/pulsarium/internal/store"
	"github.com/arthurforster/pulsarium/internal/syncer"
)

const usage = `usage: pulsarium [command]

commands:
  serve           run the service (default)
  sync [-days N]  sync everybody once, optionally fetch N days again
  backup          write a copy of every database
  verify FILE     check a backup
  password        give the owner a new start password
  resume          allow syncs again after a refused login
  healthcheck     ask the running service whether it is healthy
  version         print the version`

const maxSyncDays = 365

// version is set by the build.
var version = "dev"

// syncerOptions is only filled by builds for measurements.
var syncerOptions []syncer.Option

func main() {
	syscall.Umask(0o077) // Health data is for the owner only.
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
	err := run(ctx, os.Args[1:], os.Getenv, os.Stdout)
	stop()
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string, getenv func(string) string, stdout io.Writer) error {
	command := "serve"
	if len(args) > 0 {
		command, args = args[0], args[1:]
	}
	switch command {
	case "version":
		_, err := fmt.Fprintln(stdout, version)
		return err
	case "help", "-h", "--help":
		_, err := fmt.Fprintln(stdout, usage)
		return err
	case "verify":
		if len(args) != 1 {
			return errors.New("verify needs one file")
		}
		return store.Verify(ctx, args[0])
	}

	cfg, err := config.Load(getenv)
	if err != nil {
		return err
	}
	switch command {
	case "serve":
		return serve(ctx, cfg)
	case "healthcheck":
		return healthcheck(ctx, cfg.Listen)
	case "sync":
		return withPeople(ctx, cfg, func(reg *people.Registry) error { return syncOnce(ctx, reg, args, stdout) })
	case "password":
		return withPeople(ctx, cfg, func(reg *people.Registry) error {
			owner := reg.Owner()
			password, err := owner.NewStartPassword(ctx)
			if err != nil {
				return err
			}
			_, err = fmt.Fprintf(stdout, "name: %s\npassword: %s\n", cmp.Or(owner.Name, people.StartName), password)
			return err
		})
	case "resume":
		return withPeople(ctx, cfg, func(reg *people.Registry) error {
			var errs []error
			for _, p := range reg.All() {
				errs = append(errs, p.Syncer.Resume(ctx))
			}
			return errors.Join(errs...)
		})
	case "backup":
		return withPeople(ctx, cfg, func(reg *people.Registry) error {
			for _, p := range reg.All() {
				path, err := p.Store.Backup(ctx, cfg.BackupKeep, time.Now().In(cfg.Location))
				if err != nil {
					return err
				}
				if _, err := fmt.Fprintln(stdout, path); err != nil {
					return err
				}
			}
			return nil
		})
	}
	return fmt.Errorf("unknown command %q\n%s", command, usage)
}

func withPeople(ctx context.Context, cfg config.Config, f func(*people.Registry) error) error {
	reg, err := people.Open(ctx, cfg, syncerOptions...)
	if err != nil {
		return err
	}
	return errors.Join(f(reg), reg.Close())
}

func syncOnce(ctx context.Context, reg *people.Registry, args []string, stdout io.Writer) error {
	flags := flag.NewFlagSet("sync", flag.ContinueOnError)
	days := flags.Int("days", 0, "fetch this many days again")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if *days < 0 || *days > maxSyncDays {
		return fmt.Errorf("-days must be between 1 and %d", maxSyncDays)
	}
	var errs []error
	synced := false
	for _, p := range reg.All() {
		run, err := p.Syncer.Sync(ctx, "cli", *days)
		if errors.Is(err, syncer.ErrNoAccount) {
			continue
		}
		synced = true
		if err == nil && !run.State.Complete() {
			err = fmt.Errorf("sync %s: %s", run.State, run.Error)
		}
		if err == nil {
			_, err = fmt.Fprintf(stdout, "%s, %d rows changed\n", run.State, run.Changed)
		}
		if err != nil && !p.Owner() {
			err = fmt.Errorf("person %s: %w", p.ID, err)
		}
		errs = append(errs, err)
	}
	if !synced {
		return syncer.ErrNoAccount
	}
	return errors.Join(errs...)
}
