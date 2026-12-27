// Package store keeps the health data and the state of the syncs in SQLite.
package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"path/filepath"
	"time"

	_ "modernc.org/sqlite" // SQLite driver without cgo
)

const (
	fileName = "pulsarium.db"
	idleTime = 5 * time.Minute
)

// Settings that all connections share. Temporary data stays in RAM, so that
// SQLite writes no temporary files.
var commonPragmas = []string{"busy_timeout(5000)", "temp_store(MEMORY)"}

// The caches in KiB. Every person has own connections, so readers get a small
// one. It costs them no measurable time.
const (
	writerCache = "cache_size(-4096)"
	readerCache = "cache_size(-1024)"
)

// Store has one connection for writing and a small read-only pool.
type Store struct {
	writer, reader *sql.DB
	dir            string
}

// Open opens the database in dir and creates it if necessary.
func Open(ctx context.Context, dir string) (_ *Store, err error) {
	if err := adoptFormer(dir); err != nil {
		return nil, err
	}
	s := &Store{dir: dir}
	defer func() {
		if err != nil {
			_ = s.Close() // The first error matters.
		}
	}()

	// WAL lets clients read while a sync writes. With synchronous=NORMAL a power
	// cut can undo the last sync, which the overlap repeats, but it cannot
	// damage the file. FULL would cost one fsync per commit.
	if s.writer, err = open(s.path(), url.Values{"_txlock": {"immediate"}}, "journal_mode(WAL)", "synchronous(NORMAL)", writerCache); err != nil {
		return nil, err
	}
	s.writer.SetMaxOpenConns(1)
	s.writer.SetConnMaxIdleTime(idleTime) // Idle connections keep their cache.
	if err := s.migrate(ctx); err != nil {
		return nil, fmt.Errorf("open database: %w", err)
	}
	if s.reader, err = open(s.path(), url.Values{"mode": {"ro"}}, "query_only(1)", readerCache); err != nil {
		return nil, err
	}
	s.reader.SetMaxOpenConns(2)
	s.reader.SetMaxIdleConns(1)
	s.reader.SetConnMaxIdleTime(idleTime)
	return s, nil
}

func open(path string, query url.Values, pragmas ...string) (*sql.DB, error) {
	query["_pragma"] = append(pragmas, commonPragmas...)
	dsn := url.URL{Scheme: "file", Path: path, RawQuery: query.Encode()}
	return sql.Open("sqlite", dsn.String())
}

func (s *Store) path() string { return filepath.Join(s.dir, fileName) }

func (s *Store) migrate(ctx context.Context) error {
	var version int
	if err := s.writer.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil {
		return err
	}
	switch version {
	case 0:
		if err := s.write(ctx, func(tx *sql.Tx) error {
			_, err := tx.ExecContext(ctx, schema)
			return err
		}); err != nil {
			return err
		}
	case schemaVersion:
	default:
		return fmt.Errorf("unknown schema version %d", version)
	}
	_, err := s.writer.ExecContext(ctx, schemaNotes+";"+schemaApps+";"+schemaPassword+";"+schemaHistory)
	return err
}

// Close closes all connections.
func (s *Store) Close() error {
	var errs []error
	for _, db := range []*sql.DB{s.reader, s.writer} {
		if db != nil {
			errs = append(errs, db.Close())
		}
	}
	return errors.Join(errs...)
}

// Reader returns the read-only pool.
func (s *Store) Reader() *sql.DB { return s.reader }

// Dir returns the data directory.
func (s *Store) Dir() string { return s.dir }

// write runs f in one transaction.
func (s *Store) write(ctx context.Context, f func(*sql.Tx) error) error {
	tx, err := s.writer.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	if err := f(tx); err != nil {
		return errors.Join(err, tx.Rollback())
	}
	return tx.Commit()
}

// Checkpoint moves the write-ahead log into the database file and empties it.
func (s *Store) Checkpoint(ctx context.Context) error {
	_, err := s.writer.ExecContext(ctx, "PRAGMA wal_checkpoint(TRUNCATE)")
	return err
}
