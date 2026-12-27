package auth

import (
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"fmt"
	"strconv"
	"strings"
)

// HashRounds makes guessing expensive if somebody gets the database. The number
// follows the recommendation of OWASP for PBKDF2 with SHA-256. Only tests change
// it, to save time.
var HashRounds = 600_000

const saltLength = 16

// HashPassword returns what may be stored instead of the password.
func HashPassword(password string) (string, error) {
	salt := make([]byte, saltLength)
	_, _ = rand.Read(salt) // Never fails.
	key, err := pbkdf2.Key(sha256.New, password, salt, HashRounds, sha256.Size)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%d$%s$%s", HashRounds, hex.EncodeToString(salt), hex.EncodeToString(key)), nil
}

// CheckPassword reports whether hash was made of password. It takes as long for
// an invalid hash, so that nobody can find out which users exist.
func CheckPassword(hash, password string) bool {
	parts := strings.Split(hash, "$")
	if len(parts) != 3 {
		parts = []string{"", "", ""}
	}
	rounds, err := strconv.Atoi(parts[0])
	valid := err == nil && rounds > 0
	if !valid {
		rounds = HashRounds
	}
	salt, saltErr := hex.DecodeString(parts[1])
	want, wantErr := hex.DecodeString(parts[2])
	key, err := pbkdf2.Key(sha256.New, password, salt, rounds, sha256.Size)
	return valid && saltErr == nil && wantErr == nil && err == nil && subtle.ConstantTimeCompare(key, want) == 1
}
