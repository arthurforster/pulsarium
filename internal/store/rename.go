package store

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// Names of the files before version 0.5.0.
const (
	formerName   = "mi-fitness.db"
	formerPrefix = "mi-fitness-"
)

// adoptFormer gives the files of an older version their present names. The
// database comes last, so that a start after an interruption continues. An
// existing database with the present name is never replaced.
func adoptFormer(dir string) error {
	if _, err := os.Stat(filepath.Join(dir, fileName)); !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	old := filepath.Join(dir, formerName)
	if _, err := os.Stat(old); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		return err
	}
	copies, err := filepath.Glob(filepath.Join(dir, backupDir, formerPrefix+"*.db"))
	if err != nil {
		return err
	}
	for _, path := range copies {
		name := backupPrefix + strings.TrimPrefix(filepath.Base(path), formerPrefix)
		if err := os.Rename(path, filepath.Join(dir, backupDir, name)); err != nil {
			return err
		}
	}
	// After a crash, the write-ahead log has data that the database does not have yet.
	for _, suffix := range []string{"-wal", "-shm", ""} {
		err := os.Rename(old+suffix, filepath.Join(dir, fileName+suffix))
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	return syncPath(dir)
}
