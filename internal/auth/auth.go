// Package auth derives all keys of the service from the one token that the user
// sets. Nothing has to be stored, and a new token invalidates everything.
package auth

import (
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"strconv"
	"strings"
	"time"
)

// Keys is safe for concurrent use.
type Keys struct{ token string }

// New returns the keys that belong to token.
func New(token string) Keys { return Keys{token} }

// Matches reports whether given is the token.
func (k Keys) Matches(given string) bool { return equal(given, k.token) }

// Token returns the token itself. Only derived ones may be shown.
func (k Keys) Token() string { return k.token }

// Key returns a permanent key. It does not reveal the token.
func (k Keys) Key(purpose string) string {
	mac := hmac.New(sha256.New, []byte(k.token))
	// The former name of the project stays, another one would invalidate all keys.
	mac.Write([]byte("mi-fitness " + purpose)) // Never fails.
	return hex.EncodeToString(mac.Sum(nil))
}

// MatchesKey reports whether given is the key for purpose.
func (k Keys) MatchesKey(given, purpose string) bool { return equal(given, k.Key(purpose)) }

// Ticket returns a key that expires.
func (k Keys) Ticket(purpose string, until time.Time) string {
	expiry := strconv.FormatInt(until.Unix(), 36)
	return expiry + "-" + k.Key(purpose+" "+expiry)
}

// ValidTicket reports whether Ticket made the ticket for purpose and it has not
// expired yet.
func (k Keys) ValidTicket(ticket, purpose string, now time.Time) bool {
	expiry, key, _ := strings.Cut(ticket, "-")
	until, err := strconv.ParseInt(expiry, 36, 64)
	return err == nil && now.Unix() < until && k.MatchesKey(key, purpose+" "+expiry)
}

// equal takes the same time for all inputs, because the hashes have one length.
func equal(a, b string) bool {
	x, y := sha256.Sum256([]byte(a)), sha256.Sum256([]byte(b))
	return subtle.ConstantTimeCompare(x[:], y[:]) == 1
}
