package syncer

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io/fs"
	"os"

	"github.com/arthurforster/pulsarium/internal/xiaomi"
)

// credentialStore provides the passToken. Xiaomi can renew it at a login, and the
// user can connect or remove an account in the web interface. The result is kept
// in a file next to the database, because the service must not change the
// configuration. The file only counts as long as the configuration stays the
// same: a new token there wins.
type credentialStore struct {
	configured xiaomi.Credentials
	path       string
}

type credentialFile struct {
	Origin    string `json:"origin"` // fingerprint of the configured credentials
	UserID    string `json:"user_id"`
	PassToken string `json:"pass_token"`
	Region    string `json:"region,omitempty"`
}

// fingerprint identifies the configured credentials without revealing them.
func (c *credentialStore) fingerprint() string {
	// The former name of the project stays, so that stored logins remain valid.
	sum := sha256.Sum256([]byte("mi-fitness\x00" + c.configured.UserID + "\x00" + c.configured.PassToken))
	return hex.EncodeToString(sum[:])
}

// load returns empty credentials if there is no account.
func (c *credentialStore) load() (xiaomi.Credentials, error) {
	data, err := os.ReadFile(c.path)
	if errors.Is(err, fs.ErrNotExist) {
		return c.configured, nil
	}
	if err != nil {
		return xiaomi.Credentials{}, err
	}
	var f credentialFile
	usable := json.Unmarshal(data, &f) == nil && f.Origin == c.fingerprint()
	if !usable {
		return c.configured, nil
	}
	return xiaomi.Credentials{UserID: f.UserID, PassToken: f.PassToken, Region: cmp.Or(f.Region, c.configured.Region)}, nil
}

func (c *credentialStore) save(cred xiaomi.Credentials) error {
	return writeSecret(c.path, credentialFile{Origin: c.fingerprint(), UserID: cred.UserID, PassToken: cred.PassToken, Region: cred.Region})
}
