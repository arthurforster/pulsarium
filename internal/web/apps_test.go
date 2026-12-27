package web_test

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestAccessOfApps(t *testing.T) {
	h := newHarness(t)
	const redirect = "https://claude.ai/api/mcp/auth_callback"
	answer := h.want(http.MethodPost, "/oauth/register", `{"redirect_uris":["`+redirect+`"]}`, http.StatusCreated, "client_id")
	var client struct {
		ID string `json:"client_id"`
	}
	if err := json.Unmarshal([]byte(answer), &client); err != nil {
		t.Fatal(err)
	}
	query := "?" + url.Values{"response_type": {"code"}, "client_id": {client.ID}, "redirect_uri": {redirect},
		"code_challenge": {strings.Repeat("x", 43)}, "code_challenge_method": {"S256"}}.Encode()

	h.want(http.MethodGet, "/authorize"+query, "", http.StatusOK, "<title>page")
	h.want(http.MethodGet, "/api/authorize", "", http.StatusBadRequest, `"request"`)
	h.want(http.MethodGet, "/api/authorize"+query, "", http.StatusOK, `"app":"claude.ai","local":false,"signed_in":false`)
	h.want(http.MethodPost, "/api/authorize"+query, `{"allow":true}`, http.StatusUnauthorized, `"session"`)
	h.logIn()
	h.want(http.MethodGet, "/api/authorize"+query, "", http.StatusOK, `"signed_in":true,"name":"Bert","everyone":false`)
	if _, err := h.people.Add(t.Context(), "Anna"); err != nil {
		t.Fatal(err)
	}
	h.want(http.MethodGet, "/api/authorize"+query, "", http.StatusOK, `"everyone":true`)
	h.want(http.MethodPost, "/api/authorize", `{"allow":true}`, http.StatusBadRequest, `"request"`)
	h.want(http.MethodPost, "/api/authorize"+query, `{"allow":false}`, http.StatusOK, "error=access_denied")
	h.want(http.MethodPost, "/api/authorize"+query, `{"allow":true}`, http.StatusOK, redirect+"?code=")
	h.origin = "https://evil.example"
	h.want(http.MethodPost, "/api/authorize"+query, `{"allow":true}`, http.StatusForbidden, "")
	h.origin = ""

	if err := h.people.Owner().Store.AddApp(t.Context(), "id", "client", "claude.ai", time.Now()); err != nil {
		t.Fatal(err)
	}
	h.want(http.MethodGet, "/api/state", "", http.StatusOK, `"apps":[{"id":"id","name":"claude.ai"`)
	h.want(http.MethodDelete, "/api/apps/id", "", http.StatusOK, "{}")
	h.want(http.MethodGet, "/api/state", "", http.StatusOK, `"apps":[]`)
}
