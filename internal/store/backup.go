package store

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"time"
)

const (
	backupDir    = "backup"
	backupPrefix = "pulsarium-"
	backupTime   = "20060102-150405"
)

// Backup writes a consistent copy of the database and returns its path. The
// service keeps running meanwhile. Only the newest keep copies remain, but at
// least the new one.
func (s *Store) Backup(ctx context.Context, keep int, now time.Time) (_ string, err error) {
	dir := filepath.Join(s.dir, backupDir)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	target := filepath.Join(dir, backupPrefix+now.Format(backupTime)+".db")
	tmp := target + ".tmp"
	if err := remove(tmp); err != nil {
		return "", err
	}
	defer func() { err = errors.Join(err, remove(tmp)) }()

	if err := s.copyTo(ctx, tmp); err != nil {
		return "", fmt.Errorf("copy database: %w", err)
	}
	if err := Verify(ctx, tmp); err != nil {
		return "", err
	}
	if err := ReplaceFile(tmp, target); err != nil {
		return "", err
	}
	return target, prune(dir, max(keep, 1))
}

// copyTo uses its own connection, so that a sync does not wait for the copy.
func (s *Store) copyTo(ctx context.Context, path string) error {
	db, err := open(s.path(), url.Values{})
	if err != nil {
		return err
	}
	defer db.Close()
	_, err = db.ExecContext(ctx, "VACUUM INTO ?", path)
	return err
}

// LastBackup returns the time of the newest backup, or the zero time. loc is the
// zone of the times that Backup got.
func (s *Store) LastBackup(loc *time.Location) (time.Time, error) {
	files, err := backups(filepath.Join(s.dir, backupDir))
	if err != nil || len(files) == 0 {
		return time.Time{}, err
	}
	name := filepath.Base(files[len(files)-1])
	return time.ParseInLocation(backupPrefix+backupTime+".db", name, loc)
}

// backups returns the paths of all backups, oldest first.
func backups(dir string) ([]string, error) {
	files, err := filepath.Glob(filepath.Join(dir, backupPrefix+"*.db"))
	slices.Sort(files) // The names contain the time.
	return files, err
}

func prune(dir string, keep int) error {
	files, err := backups(dir)
	if err != nil {
		return err
	}
	var errs []error
	for _, f := range files[:max(0, len(files)-keep)] {
		errs = append(errs, os.Remove(f))
	}
	return errors.Join(errs...)
}

// Verify checks that a file is an undamaged database of this service.
func Verify(ctx context.Context, path string) error {
	db, err := open(path, url.Values{"mode": {"ro"}, "immutable": {"1"}})
	if err != nil {
		return err
	}
	defer db.Close()
	var result string
	if err := db.QueryRowContext(ctx, "PRAGMA quick_check(1)").Scan(&result); err != nil {
		return fmt.Errorf("verify %s: %w", filepath.Base(path), err)
	}
	if result != "ok" {
		return fmt.Errorf("verify %s: %s", filepath.Base(path), result)
	}
	var version int
	if err := db.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil {
		return fmt.Errorf("verify %s: %w", filepath.Base(path), err)
	}
	if version != schemaVersion {
		return fmt.Errorf("verify %s: not a database of this version", filepath.Base(path))
	}
	return nil
}

// ReplaceFile moves the finished file tmp to target. After a power cut target
// is either the old or the new file, never a part.
func ReplaceFile(tmp, target string) error {
	if err := os.Chmod(tmp, 0o600); err != nil {
		return err
	}
	for _, step := range []func() error{
		func() error { return syncPath(tmp) },
		func() error { return os.Rename(tmp, target) },
		func() error { return syncPath(filepath.Dir(target)) },
	} {
		if err := step(); err != nil {
			return err
		}
	}
	return nil
}

func syncPath(path string) error {
	f, err := os.Open(path) //nolint:gosec // Only called with paths in the data directory.
	if err != nil {
		return err
	}
	return errors.Join(f.Sync(), f.Close())
}

func remove(path string) error {
	if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}
