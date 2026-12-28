package web_test

import (
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/arthurforster/pulsarium/internal/auth"
	"github.com/arthurforster/pulsarium/internal/config"
	"github.com/arthurforster/pulsarium/internal/huawei"
	"github.com/arthurforster/pulsarium/internal/huaweitest"
	"github.com/arthurforster/pulsarium/internal/oauth"
	"github.com/arthurforster/pulsarium/internal/people"
	"github.com/arthurforster/pulsarium/internal/phone"
	"github.com/arthurforster/pulsarium/internal/syncer"
	"github.com/arthurforster/pulsarium/internal/web"
	"github.com/arthurforster/pulsarium/internal/xiaomi"
	"github.com/arthurforster/pulsarium/internal/xiaomitest"
)

const (
	token     = "0123456789abcdef0123456789abcdef"
	passToken = "secret-pass-token"
	password  = "own password"
)

func TestMain(m *testing.M) {
	auth.HashRounds = 1000
	os.Exit(m.Run())
}

// harness is a browser in front of a service without a configured account.
type harness struct {
	*testing.T
	http.Client
	url    string
	cloud  *xiaomitest.Cloud
	huawei *huaweitest.Cloud
	people *people.Registry
	origin string
	header http.Header // of the next requests
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	cloud := xiaomitest.Start(t, passToken)
	other := huaweitest.Start(t, time.UTC, time.Now, "code")
	cfg := config.Config{MCPToken: token, DataDir: t.TempDir(), Region: "de", Location: time.UTC,
		InitialDays: 1, OverlapDays: 1, DeepDays: 1, MinInterval: time.Hour}
	reg, err := people.Open(t.Context(), cfg, syncer.WithHuawei(func(o *huawei.Options) {
		o.URL, o.HTTPClient = other.URL, &http.Client{Timeout: 5 * time.Second}
	}), syncer.WithXiaomi(func(o *xiaomi.Options) {
		o.LoginURL, o.SignInURL, o.DataURL = cloud.LoginURL(), cloud.SignInURL(), cloud.URL()
		o.HTTPClient = &http.Client{Timeout: 5 * time.Second}
	}))
	if err != nil {
		t.Fatal(err)
	}
	pages := &web.Server{
		Version: "test", People: reg, Apps: oauth.New(reg, time.Now),
		Assets: fstest.MapFS{"index.html": {Data: []byte("<title>page</title>")}, "assets/a.js": {Data: []byte("1")}, "app.apk": {Data: []byte("apk")}},
	}
	mux := http.NewServeMux()
	pages.Register(mux)
	reg.Register(mux)
	pages.Apps.Register(mux)
	server := httptest.NewServer(mux)
	t.Cleanup(func() { // The context of the test has ended by now.
		server.Close()
		pages.Wait()
		_ = reg.Close()
	})
	jar, _ := cookiejar.New(nil)
	h := &harness{T: t, url: server.URL, cloud: cloud, huawei: other, people: reg}
	h.Jar, h.Timeout = jar, 10*time.Second
	return h
}

func (h *harness) request(method, path, body string) (int, http.Header, string) {
	h.Helper()
	req, err := http.NewRequestWithContext(h.Context(), method, h.url+path, strings.NewReader(body))
	if err != nil {
		h.Fatal(err)
	}
	maps.Copy(req.Header, h.header)
	if h.origin != "" {
		req.Header.Set("Origin", h.origin)
	}
	resp, err := h.Do(req)
	if err != nil {
		h.Fatal(err)
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(resp.Body)
	if err != nil {
		h.Fatal(err)
	}
	return resp.StatusCode, resp.Header, string(b)
}

func (h *harness) want(method, path, body string, status int, part string) string {
	h.Helper()
	got, _, answer := h.request(method, path, body)
	if got != status || !strings.Contains(answer, part) {
		h.Errorf("%s %s = %d %s, want %d and %s", method, path, got, answer, status, part)
	}
	return answer
}

func (h *harness) logIn() {
	h.Helper()
	h.want(http.MethodPost, "/api/session", `{"name":"admin","password":"`+token+`","new_name":"Bert","new_password":"`+password+`"}`, http.StatusOK, "{}")
}

// waitFor asks for the state until it contains part.
func (h *harness) waitFor(part string) string {
	h.Helper()
	var answer string
	for range 100 {
		if _, _, answer = h.request(http.MethodGet, "/api/state", ""); strings.Contains(answer, part) {
			return answer
		}
		time.Sleep(50 * time.Millisecond)
	}
	h.Fatalf("state = %s, want %s", answer, part)
	return ""
}

func TestSession(t *testing.T) {
	h := newHarness(t)
	for _, r := range []struct{ method, path string }{
		{http.MethodGet, "/api/state"}, {http.MethodGet, "/api/phone"}, {http.MethodPost, "/api/xiaomi/signin"},
		{http.MethodPut, "/api/xiaomi"}, {http.MethodDelete, "/api/accounts"}, {http.MethodPost, "/api/sync"},
		{http.MethodGet, "/api/access"}, {http.MethodPost, "/api/people"}, {http.MethodPut, "/api/people/owner"},
		{http.MethodDelete, "/api/people/x"}, {http.MethodPost, "/api/people/x/password"},
		{http.MethodPost, "/api/authorize"}, {http.MethodDelete, "/api/apps/x"},
	} {
		h.want(r.method, r.path, "{}", http.StatusUnauthorized, `"session"`)
	}
	h.want(http.MethodGet, "/api/session", "", http.StatusOK, `"token"`)
	h.want(http.MethodPost, "/api/session", `{"name":"admin","password":"wrong"}`, http.StatusUnauthorized, `"login"`)
	h.want(http.MethodPost, "/api/session", `{"name":"admin","password":"`+token+`"}`, http.StatusOK, `"choose":"account"`)
	h.want(http.MethodPost, "/api/session", `{"name":"admin","password":"`+token+`","new_name":"Admin","new_password":"`+password+`"}`, http.StatusBadRequest, `"name"`)
	h.want(http.MethodPost, "/api/session", `{"name":"admin","password":"`+token+`","new_name":"Bert","new_password":"short"}`, http.StatusBadRequest, `"password"`)
	h.want(http.MethodGet, "/api/state", "", http.StatusUnauthorized, `"session"`)
	h.want(http.MethodPost, "/api/session", `x`, http.StatusBadRequest, `"invalid"`)
	h.logIn()
	h.want(http.MethodGet, "/api/session", "", http.StatusOK, `"first":""`)
	h.want(http.MethodPost, "/api/session", `{"name":"admin","password":"`+token+`"}`, http.StatusUnauthorized, `"login"`)
	_, header, _ := h.request(http.MethodPost, "/api/session", `{"name":"bert","password":"`+password+`"}`)
	for _, part := range []string{"HttpOnly", "SameSite=Strict"} {
		if !strings.Contains(header.Get("Set-Cookie"), part) {
			t.Errorf("cookie %q lacks %s", header.Get("Set-Cookie"), part)
		}
	}
	h.want(http.MethodGet, "/api/state", "", http.StatusOK, `"accounts":[]`)

	for stay, want := range map[bool]struct {
		age   int
		valid time.Duration
	}{false: {0, 24 * time.Hour}, true: {90 * 24 * 60 * 60, 90 * 24 * time.Hour}} {
		_, header, _ := h.request(http.MethodPost, "/api/session", fmt.Sprintf(`{"name":"bert","password":"%s","stay":%t}`, password, stay))
		cookie, err := http.ParseSetCookie(header.Get("Set-Cookie"))
		if err != nil {
			t.Fatal(err)
		}
		_, ticket, _ := strings.Cut(cookie.Value, ".")
		expiry, _, _ := strings.Cut(ticket, "-")
		until, _ := strconv.ParseInt(expiry, 36, 64)
		if left := time.Until(time.Unix(until, 0)); cookie.MaxAge != want.age || left > want.valid || left < want.valid-time.Minute {
			t.Errorf("stay %t: age %d, valid for %s, want %+v", stay, cookie.MaxAge, left, want)
		}
	}

	h.origin = "https://evil.example"
	if status, _, _ := h.request(http.MethodDelete, "/api/accounts", ""); status != http.StatusForbidden {
		t.Errorf("request of another site: status %d", status)
	}
	h.origin = ""
	h.want(http.MethodDelete, "/api/session", "", http.StatusOK, "{}")
	h.want(http.MethodGet, "/api/state", "", http.StatusUnauthorized, `"session"`)
}

func TestSignIn(t *testing.T) {
	h := newHarness(t)
	h.cloud.Fill(time.Now().Add(-24*time.Hour), time.Now(), time.UTC)
	h.logIn()
	h.want(http.MethodPost, "/api/xiaomi/signin", `{"region":"xx"}`, http.StatusBadRequest, `"invalid"`)
	h.want(http.MethodPost, "/api/xiaomi/signin", `{"region":"sg"}`, http.StatusOK, h.cloud.URL()+"/page")
	h.want(http.MethodGet, "/api/state", "", http.StatusOK, `"state":"waiting"`)
	h.cloud.SignIn()
	answer := h.waitFor(`"last_sync":`)
	if !strings.Contains(answer, `"user":"42","region":"sg","refused":false`) || strings.Contains(answer, passToken) {
		t.Errorf("state = %s", answer)
	}
	h.people.Owner().Syncer.Wait() // Accounts cannot be removed during a sync.
	accounts, err := h.people.Owner().Syncer.Accounts(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	h.want(http.MethodDelete, "/api/accounts?id="+accounts[0].ID, "", http.StatusOK, "{}")
	h.want(http.MethodGet, "/api/state", "", http.StatusOK, `"accounts":[]`)
}

func TestManualAccount(t *testing.T) {
	h := newHarness(t)
	h.logIn()
	h.want(http.MethodPost, "/api/sync", "", http.StatusBadGateway, `"failed"`)
	h.want(http.MethodPut, "/api/xiaomi", `{"user_id":"42","pass_token":"","region":"de"}`, http.StatusBadRequest, `"invalid"`)
	h.want(http.MethodPut, "/api/xiaomi", `{"user_id":"42","pass_token":"wrong","region":"de"}`, http.StatusConflict, `"refused"`)
	h.want(http.MethodGet, "/api/state", "", http.StatusOK, `"accounts":[]`)
	h.want(http.MethodPut, "/api/xiaomi", `{"user_id":" 42 ","pass_token":"`+passToken+`","region":"de"}`, http.StatusOK, "{}")
	h.waitFor(`"user":"42","region":"de"`)
}

func TestPhoneSetup(t *testing.T) {
	h := newHarness(t)
	h.logIn()
	var setup phone.Setup
	if err := json.Unmarshal([]byte(h.want(http.MethodGet, "/api/phone", "", http.StatusOK, h.url+"/upload")), &setup); err != nil {
		t.Fatal(err)
	}
	h.Jar = nil // A guest with a link sees the same, but nothing else.
	link := strings.TrimPrefix(h.people.Owner().Phone.NewLink("").URL, "/connect/")
	h.want(http.MethodGet, "/api/connect/"+link, "", http.StatusOK, setup.Key)
	h.want(http.MethodGet, "/api/connect/x", "", http.StatusNotFound, `"expired"`)
	h.want(http.MethodGet, "/api/state", "", http.StatusUnauthorized, `"session"`)
}

func TestHuawei(t *testing.T) {
	h := newHarness(t)
	h.huawei.AddDay(time.Now(), 0, map[string]any{"steps": 100})
	h.logIn()
	var setup phone.Setup
	if err := json.Unmarshal([]byte(h.want(http.MethodGet, "/api/phone?brand=huawei", "", http.StatusOK, `"last_contact":0`)), &setup); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(setup.App, "brand=huawei") {
		t.Errorf("link for the app = %s, want the brand", setup.App)
	}

	// This is what the app does.
	send := func(key, body string, status int) {
		t.Helper()
		h.header = http.Header{setup.Header: {key}}
		h.want(http.MethodPost, "/upload/huawei", body, status, "")
		h.header = nil
	}
	send("wrong", `{"code":"code"}`, http.StatusUnauthorized)
	send(setup.Key, `{"code":""}`, http.StatusBadRequest)
	send(setup.Key, `{"code":"`+strings.Repeat("x", 20_000)+`"}`, http.StatusBadRequest)
	send(setup.Key, `{"code":"code","site":"99"}`, http.StatusUnprocessableEntity)
	send(setup.Key, `{"code":"other","site":"7"}`, http.StatusUnprocessableEntity)
	h.huawei.Fail("obtain", "503")
	send(setup.Key, `{"code":"code","site":"7"}`, http.StatusServiceUnavailable)
	h.huawei.Fail("obtain", "")
	send(setup.Key, `{"code":"code"}`, http.StatusNoContent)

	answer := h.waitFor(`"last_sync":`)
	h.header = http.Header{setup.Header: {"wrong"}}
	h.want(http.MethodGet, "/upload", "", http.StatusUnauthorized, "")
	h.header = http.Header{setup.Header: {setup.Key}}
	if got := h.want(http.MethodGet, "/upload", "", http.StatusOK, `{"sources":[{"vendor":"huawei","state":`); strings.Contains(got, "user") {
		t.Errorf("sources = %s, want nothing about the account", got)
	}
	h.header = nil
	if !strings.Contains(answer, `"vendor":"huawei"`) || !strings.Contains(answer, `"devices":["Huawei Health"]`) || strings.Contains(answer, "secret") {
		t.Errorf("state = %s", answer)
	}
	if !strings.Contains(answer, `"last_contact":0`) {
		t.Errorf("state = %s, want no connected phone", answer)
	}
	if answer := h.want(http.MethodGet, "/api/phone?brand=huawei", "", http.StatusOK, "last_contact"); strings.Contains(answer, `"last_contact":0`) {
		t.Error("the page does not notice the connection")
	}
}

func TestPages(t *testing.T) {
	h := newHarness(t)
	h.want(http.MethodGet, "/", "", http.StatusOK, "page")
	h.want(http.MethodGet, "/connect/x", "", http.StatusOK, "page")
	h.want(http.MethodGet, "/app.apk", "", http.StatusOK, "apk")
	h.want(http.MethodGet, "/assets/a.js", "", http.StatusOK, "1")
	h.want(http.MethodGet, "/assets/", "", http.StatusNotFound, "")
	h.want(http.MethodGet, "/assets/missing.js", "", http.StatusNotFound, "")
	if _, header, _ := h.request(http.MethodGet, "/", ""); !strings.Contains(header.Get("Content-Security-Policy"), "script-src 'self'") {
		t.Error("the page has no policy")
	}
}

func TestFamily(t *testing.T) {
	h := newHarness(t)
	h.logIn()
	var anna struct {
		ID, Password string
	}
	read := func(answer string) {
		if err := json.Unmarshal([]byte(answer), &anna); err != nil {
			t.Fatal(err)
		}
	}
	read(h.want(http.MethodPost, "/api/people", `{"name":"Anna"}`, http.StatusOK, "Anna"))
	h.want(http.MethodPost, "/api/people", `{"name":"Anna"}`, http.StatusBadRequest, `"name"`)
	h.want(http.MethodPut, "/api/people/owner", `{"name":"Bert"}`, http.StatusOK, "{}")
	h.want(http.MethodGet, "/api/state?person="+anna.ID, "", http.StatusOK, `"person":"`+anna.ID+`"`)
	h.want(http.MethodGet, "/api/state?person=x", "", http.StatusNotFound, `"unknown"`)
	h.want(http.MethodGet, "/api/access", "", http.StatusOK, "{}") // The configured token stays secret.
	own := h.want(http.MethodGet, "/api/phone", "", http.StatusOK, "key")
	if own == h.want(http.MethodGet, "/api/phone?person="+anna.ID, "", http.StatusOK, "key") {
		t.Error("two people have the same key")
	}
	h.want(http.MethodPost, "/api/people/owner/password", "", http.StatusNotFound, `"unknown"`)
	read(h.want(http.MethodPost, "/api/people/"+anna.ID+"/password", "", http.StatusOK, "password"))

	// Anna logs in on her own device and has to choose a password.
	h.Jar, _ = cookiejar.New(nil)
	login := `{"name":"anna","password":"` + anna.Password + `"`
	h.want(http.MethodPost, "/api/session", login+"}", http.StatusOK, `"choose":"password","name":"Anna"`)
	h.want(http.MethodGet, "/api/state", "", http.StatusUnauthorized, `"session"`)
	h.want(http.MethodPost, "/api/session", login+`,"new_password":"`+anna.Password+`"}`, http.StatusBadRequest, `"password"`)
	h.want(http.MethodPost, "/api/session", login+`,"new_password":"annas password"}`, http.StatusOK, "{}")
	h.want(http.MethodPost, "/api/session", login+"}", http.StatusUnauthorized, `"login"`)
	if answer := h.want(http.MethodGet, "/api/state", "", http.StatusOK, `"owner":false`); strings.Contains(answer, "Bert") {
		t.Errorf("Anna sees others: %s", answer)
	}
	h.want(http.MethodGet, "/api/access", "", http.StatusOK, "token")
	h.want(http.MethodGet, "/api/state?person=owner", "", http.StatusNotFound, `"unknown"`)
	for _, r := range []struct{ method, path string }{
		{http.MethodPost, "/api/people"}, {http.MethodPut, "/api/people/" + anna.ID},
		{http.MethodDelete, "/api/people/" + anna.ID}, {http.MethodPost, "/api/people/" + anna.ID + "/password"},
	} {
		h.want(r.method, r.path, `{"name":"x"}`, http.StatusForbidden, `"session"`)
	}

	// A new start password ends her session.
	if _, err := h.people.ByID(anna.ID).NewStartPassword(t.Context()); err != nil {
		t.Fatal(err)
	}
	h.want(http.MethodGet, "/api/state", "", http.StatusUnauthorized, `"session"`)
	h.want(http.MethodPost, "/api/session", `{"name":"anna","password":"annas password"}`, http.StatusUnauthorized, `"login"`)
	if err := h.people.Remove(anna.ID); err != nil {
		t.Fatal(err)
	}
	h.want(http.MethodGet, "/api/state", "", http.StatusUnauthorized, `"session"`)
	h.want(http.MethodPost, "/api/session", `{"name":"anna","password":"annas password"}`, http.StatusUnauthorized, `"login"`)
}

func TestGuessing(t *testing.T) {
	h := newHarness(t)
	h.logIn()
	try := func(name, password, address string, status int) {
		t.Helper()
		req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, h.url+"/api/session", strings.NewReader(`{"name":"`+name+`","password":"`+password+`"}`))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("X-Forwarded-For", address)
		resp, err := h.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
		if resp.StatusCode != status {
			t.Errorf("%s from %s: %d, want %d", name, address, resp.StatusCode, status)
		}
	}
	for _, forged := range []string{"1.1.1.1", "2.2.2.2", "3.3.3.3", "4.4.4.4", "5.5.5.5"} {
		try("Bert", "x", forged+", 203.0.113.5", http.StatusUnauthorized)
	}
	try(" bert", password, "6.6.6.6, 203.0.113.5", http.StatusTooManyRequests)
	try("Bert", password, "203.0.113.6", http.StatusOK)

	// Somebody else at home forgot a password.
	for range 5 {
		try("Anna", "x", "203.0.113.7", http.StatusUnauthorized)
	}
	try("Anna", "x", "203.0.113.7", http.StatusTooManyRequests)
	try("Bert", password, "203.0.113.7", http.StatusOK)
	// Trying many names does not help, and an own login in between neither.
	for i := range 15 {
		try("name"+strconv.Itoa(i), "x", "203.0.113.7", http.StatusUnauthorized)
	}
	try("Bert", password, "203.0.113.7", http.StatusTooManyRequests)

	for _, host := range []string{"1", "2", "3", "4", "5"} {
		try("Bert", "x", "2001:db8:0:1::"+host, http.StatusUnauthorized)
	}
	try("Bert", password, "2001:db8:0:1::6", http.StatusTooManyRequests) // the same connection
	try("Bert", password, "2001:db8:0:2::6", http.StatusOK)
}
