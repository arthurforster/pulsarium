package store

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"slices"
)

// It has at most one row, because each person has an own database. Like the
// notes it came after version 1 of the schema.
const schemaPassword = `
CREATE TABLE IF NOT EXISTS password(
  id INTEGER PRIMARY KEY CHECK(id=1), hash TEXT NOT NULL, temporary INTEGER NOT NULL)`

// Password returns the hash of the password, or "" without one. A temporary
// password has to be changed at the login.
func (s *Store) Password(ctx context.Context) (hash string, temporary bool, err error) {
	err = s.reader.QueryRowContext(ctx, "SELECT hash, temporary FROM password").Scan(&hash, &temporary)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	return hash, temporary, err
}

// SetPassword replaces the password.
func (s *Store) SetPassword(ctx context.Context, hash string, temporary bool) error {
	_, err := s.writer.ExecContext(ctx, "INSERT OR REPLACE INTO password(id,hash,temporary) VALUES(1,?,?)", hash, temporary)
	return err
}

// Empty reports whether nothing about the person is stored yet.
func (s *Store) Empty(ctx context.Context) (empty bool, err error) {
	err = s.reader.QueryRowContext(ctx, "SELECT NOT EXISTS(SELECT 1 FROM source) AND NOT EXISTS(SELECT 1 FROM note)").Scan(&empty)
	return empty, err
}

// Exists reports whether dir contains a database.
func Exists(dir string) bool {
	return slices.ContainsFunc([]string{fileName, formerName}, func(name string) bool {
		_, err := os.Stat(filepath.Join(dir, name))
		return err == nil
	})
}
