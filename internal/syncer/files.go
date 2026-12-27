package syncer

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/arthurforster/pulsarium/internal/store"
)

const accountSuffix = ".json"

// findIDs returns the IDs of all accounts whose files start with prefix.
func (s *Syncer) findIDs(prefix string) (ids []string) {
	files, _ := filepath.Glob(filepath.Join(s.store.Dir(), prefix+"*"+accountSuffix)) // The pattern is valid.
	for _, f := range files {
		ids = append(ids, strings.TrimSuffix(strings.TrimPrefix(filepath.Base(f), prefix), accountSuffix))
	}
	return ids
}

func (s *Syncer) accountPath(prefix, id string) string {
	return filepath.Join(s.store.Dir(), prefix+id+accountSuffix)
}

// writeSecret replaces a file that only the service can read.
func writeSecret(path string, value any) error {
	data, err := json.Marshal(value)
	if err != nil {
		return fmt.Errorf("encode login: %w", err)
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return store.ReplaceFile(tmp, path)
}

func removeFile(path string) error {
	if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}
