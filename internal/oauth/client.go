package oauth

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
)

const (
	maxRedirects      = 5
	maxRedirectLength = 500 // characters
)

// Only plain names, so that the page cannot show a different host than the one
// that the browser opens.
var plainHost = regexp.MustCompile(`^([A-Za-z0-9.-]+|\[::1\])(:[0-9]+)?$`)

// register gives an app its ID. Everybody can do that, so nothing is stored: the
// ID consists of the signed addresses to which logins may return.
func (s *Server) register(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name      string   `json:"client_name"`
		Redirects []string `json:"redirect_uris"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBody)).Decode(&in) != nil {
		fail(w, "invalid_client_metadata")
		return
	}
	if len(in.Redirects) == 0 || len(in.Redirects) > maxRedirects || slices.ContainsFunc(in.Redirects, isInvalid) {
		fail(w, "invalid_redirect_uri")
		return
	}
	payload := base64.RawURLEncoding.EncodeToString([]byte(strings.Join(in.Redirects, " ")))
	answer(w, http.StatusCreated, map[string]any{
		"client_id":                  payload + "." + s.people.Owner().Keys.Key(clientPurpose(payload)),
		"client_id_issued_at":        s.now().Unix(),
		"client_name":                in.Name,
		"redirect_uris":              in.Redirects,
		"grant_types":                []string{authorizationCode, refreshToken},
		"response_types":             []string{"code"},
		"token_endpoint_auth_method": "none",
	})
}

func clientPurpose(payload string) string { return "client " + payload }

// registered reports whether client is one of our IDs and may use redirect.
func (s *Server) registered(client, redirect string) bool {
	payload, key, _ := strings.Cut(client, ".")
	addresses, err := base64.RawURLEncoding.DecodeString(payload)
	return err == nil && s.people.Owner().Keys.MatchesKey(key, clientPurpose(payload)) && !isInvalid(redirect) &&
		slices.ContainsFunc(strings.Split(string(addresses), " "), func(known string) bool {
			return known == redirect || withoutPort(known) == withoutPort(redirect)
		})
}

// isInvalid refuses everything but HTTPS and programs on the same computer.
func isInvalid(redirect string) bool {
	u, err := url.Parse(redirect)
	return err != nil || len(redirect) > maxRedirectLength || strings.ContainsAny(redirect, " #\\") || u.User != nil ||
		!plainHost.MatchString(u.Host) || u.Scheme != "https" && (u.Scheme != "http" || !isLoopback(u.Hostname()))
}

func isLoopback(host string) bool {
	return host == "localhost" || host == "127.0.0.1" || host == "::1"
}

// withoutPort removes the port of a program on the same computer, which gets
// another one at every start. Other addresses stay as they are.
func withoutPort(redirect string) string {
	u, err := url.Parse(redirect)
	if err != nil || u.Scheme != "http" || !isLoopback(u.Hostname()) {
		return redirect
	}
	u.Host = strings.TrimSuffix(u.Host, ":"+u.Port())
	return u.String()
}

// clientHash is short, unlike the ID.
func clientHash(client string) string {
	hash := sha256.Sum256([]byte(client))
	return hex.EncodeToString(hash[:])
}
