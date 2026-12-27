// Package xiaomitest imitates the clouds of Mi Fitness and Xiaomi Home with artificial data. Tests
// and measurements use it. The service itself does not.
package xiaomitest

import (
	"cmp"
	"crypto/rc4"  //nolint:gosec // The protocol prescribes RC4.
	"crypto/sha1" //nolint:gosec // The protocol prescribes SHA-1.
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// Keys of Cloud.Add for the endpoints other than the fitness data.
const (
	WorkoutKey   = "workouts"
	reportPrefix = "report."
	defaultPage  = 1000
)

// ReportKey returns the key for the daily reports of a metric.
func ReportKey(metric string) string { return reportPrefix + metric }

var ssecurity = []byte("0123456789abcdef")

// Record is one entry of the cloud.
type Record struct {
	SourceID   string `json:"sid"`
	Time       int64  `json:"time"`
	ZoneOffset int    `json:"zone_offset"`
	Key        string `json:"key"`
	Value      string `json:"value"` // JSON text
}

// Intercept can replace the answer to a data request. A status other than 0 is
// sent as HTTP error, a reply other than "" as decrypted answer.
type Intercept func(path, key string) (status int, reply string)

// Cloud is an artificial cloud. The zero value refuses every login.
type Cloud struct {
	mu        sync.Mutex
	url       string
	token     string // accepted passToken
	renewed   string // passToken to hand out at the next login
	records   map[string][]Record
	sorted    bool
	pageSize  int
	hideFrom  int64 // records from this time on are not uploaded yet
	intercept Intercept
	logins    int
	requests  int
	session   int
	validFrom int // older sessions are expired
	signedIn  bool
	scales    map[string][]Scale // by region
	timespan  int64              // longest one in seconds, 0 for any
	oldest    int64              // Unix time, see RefuseBefore
	noHome    bool               // the login for Xiaomi Home is refused
}

// New returns a cloud that accepts token. url is its own address.
func New(url, token string) *Cloud {
	return &Cloud{url: url, token: token, records: map[string][]Record{}, scales: map[string][]Scale{}, pageSize: defaultPage}
}

// Start runs a cloud for the duration of a test.
func Start(t testing.TB, token string) *Cloud {
	t.Helper()
	c := New("", token)
	server := httptest.NewServer(c)
	t.Cleanup(server.Close)
	c.url = server.URL
	return c
}

// URL returns the address of the cloud.
func (c *Cloud) URL() string { return c.url }

// LoginURL returns the address of the login.
func (c *Cloud) LoginURL() string { return c.url + "/pass/serviceLogin" }

// SignInURL returns the address that starts a login in the browser.
func (c *Cloud) SignInURL() string { return c.url + "/longPolling/loginUrl" }

// SignIn completes such a login, as the user does on the page.
func (c *Cloud) SignIn() { c.update(func() { c.signedIn = true }) }

// Add uploads a record. value is encoded as JSON.
func (c *Cloud) Add(key, sourceID string, at time.Time, value any) {
	text, err := json.Marshal(value)
	if err != nil {
		panic(err) // Only a mistake in the test can cause this.
	}
	_, offset := at.Zone()
	c.update(func() {
		c.records[key] = append(c.records[key], Record{SourceID: sourceID, Time: at.Unix(), ZoneOffset: offset, Key: key, Value: string(text)})
		c.sorted = false
	})
}

// Clear removes all records of a key.
func (c *Cloud) Clear(key string) { c.update(func() { delete(c.records, key) }) }

// SetToken changes the accepted passToken.
func (c *Cloud) SetToken(token string) { c.update(func() { c.token = token }) }

// RenewToken hands out a new passToken at the next login.
func (c *Cloud) RenewToken(token string) { c.update(func() { c.renewed = token }) }

// ExpireSessions ends all sessions.
func (c *Cloud) ExpireSessions() { c.update(func() { c.validFrom = c.session + 1 }) }

// SetPageSize sets the number of records per page.
func (c *Cloud) SetPageSize(n int) { c.update(func() { c.pageSize = n }) }

// SetIntercept installs f, nil removes it.
func (c *Cloud) SetIntercept(f Intercept) { c.update(func() { c.intercept = f }) }

// LimitTimespan refuses requests for longer timespans.
func (c *Cloud) LimitTimespan(d time.Duration) {
	c.update(func() { c.timespan = int64(d / time.Second) })
}

// RefuseBefore refuses requests for data from before t.
func (c *Cloud) RefuseBefore(t time.Time) { c.update(func() { c.oldest = t.Unix() }) }

// HideFrom hides all records from t on. The zero time shows all.
func (c *Cloud) HideFrom(t time.Time) {
	c.update(func() {
		c.hideFrom = 0
		if !t.IsZero() {
			c.hideFrom = t.Unix()
		}
	})
}

// Counts returns the number of logins for Mi Fitness and of all data requests.
func (c *Cloud) Counts() (logins, requests int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.logins, c.requests
}

func (c *Cloud) update(f func()) {
	c.mu.Lock()
	defer c.mu.Unlock()
	f()
}

// ServeHTTP implements http.Handler.
func (c *Cloud) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	switch r.URL.Path {
	case "/pass/serviceLogin":
		c.serveLogin(w, r)
	case "/longPolling/loginUrl":
		c.serveSignIn(w, r)
	case "/lp":
		c.servePoll(w, r)
	case "/sts":
		c.serveTicket(w)
	default:
		c.serveData(w, r)
	}
}

func (c *Cloud) serveLogin(w http.ResponseWriter, r *http.Request) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if r.URL.Query().Get("sid") != homeApp {
		c.logins++
	}
	reply := map[string]any{"code": 70016, "desc": "login failed", "location": "https://account.xiaomi.com/fe/login",
		"sid": "miothealth", "qs": "%3Fsid%3Dmiothealth", "callback": "https://sts.example.com/sts"}
	if cookie, err := r.Cookie("passToken"); err == nil && c.token != "" && cookie.Value == c.token &&
		(!c.noHome || r.URL.Query().Get("sid") != homeApp) {
		if c.renewed != "" {
			c.token, c.renewed = c.renewed, ""
		}
		reply = map[string]any{"code": 0, "passToken": c.token, "userId": 42,
			"ssecurity": base64.StdEncoding.EncodeToString(ssecurity), "location": c.url + "/sts?ticket=secret-ticket"}
	}
	text, _ := json.Marshal(reply) // Strings and numbers cannot fail.
	fmt.Fprintf(w, "&&&START&&&%s", text)
}

func (c *Cloud) serveSignIn(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	if q.Get("sid") != "miothealth" || q.Get("qs") != "%3Fsid%3Dmiothealth" || q.Get("callback") == "" {
		http.Error(w, "unknown service", http.StatusBadRequest)
		return
	}
	http.SetCookie(w, &http.Cookie{Name: "poll", Value: "1", Secure: true, HttpOnly: true, SameSite: http.SameSiteStrictMode})
	fmt.Fprintf(w, `&&&START&&&{"code":0,"loginUrl":%q,"lp":%q,"timeout":300}`, c.url+"/page?ticket=1", c.url+"/lp?k=1")
}

// servePoll times out until the login is complete. The real one waits before.
func (c *Cloud) servePoll(w http.ResponseWriter, r *http.Request) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, err := r.Cookie("poll"); err != nil || !c.signedIn {
		http.Error(w, "timeout", http.StatusGatewayTimeout)
		return
	}
	fmt.Fprintf(w, `&&&START&&&{"code":0,"userId":42,"passToken":%q}`, c.token)
}

func (c *Cloud) serveTicket(w http.ResponseWriter) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.session++
	http.SetCookie(w, &http.Cookie{Name: "serviceToken", Value: strconv.Itoa(c.session), Secure: true, HttpOnly: true, SameSite: http.SameSiteStrictMode})
}

type dataQuery struct {
	Start int64  `json:"start_time"`
	End   int64  `json:"end_time"`
	Key   string `json:"key"`
	Next  string `json:"next_key"`
	homeQuery
}

func (c *Cloud) serveData(w http.ResponseWriter, r *http.Request) {
	region, home := "", strings.Contains(r.URL.Path[1:], "/app/") // The region comes first.
	path := r.URL.Path
	if home {
		region, path, _ = strings.Cut(path[1:], "/app")
	}
	query, key, err := decodeRequest(r, path)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.requests++
	status, reply := 0, ""
	if c.intercept != nil {
		status, reply = c.intercept(r.URL.Path, query.Key)
	}
	if status != 0 {
		http.Error(w, "injected", status)
		return
	}
	if reply == "" {
		if reply = c.refusal(r); reply == "" && home {
			reply = c.answerHome(r, region, path, query)
		} else if reply == "" {
			reply = c.answer(r, query)
		}
	}
	fmt.Fprint(w, base64.StdEncoding.EncodeToString(crypt(key, []byte(reply))))
}

// decodeRequest checks the signature of path and decrypts the query. It also returns
// the key for the answer.
func decodeRequest(r *http.Request, path string) (query dataQuery, key []byte, err error) {
	if err := r.ParseForm(); err != nil {
		return query, nil, err
	}
	b64 := base64.StdEncoding
	nonce, err := b64.DecodeString(r.PostForm.Get("_nonce"))
	if err != nil {
		return query, nil, fmt.Errorf("nonce: %w", err)
	}
	hash := sha256.Sum256(slices.Concat(ssecurity, nonce))
	key = hash[:]
	data := r.PostForm.Get("data")
	text := "POST&" + path + "&data=" + data + "&rc4_hash__=" + r.PostForm.Get("rc4_hash__") + "&" + b64.EncodeToString(key)
	sum := sha1.Sum([]byte(text)) //nolint:gosec // See the import.
	if b64.EncodeToString(sum[:]) != r.PostForm.Get("signature") {
		return query, nil, fmt.Errorf("wrong signature")
	}
	encrypted, err := b64.DecodeString(data)
	if err != nil {
		return query, nil, fmt.Errorf("data: %w", err)
	}
	return query, key, json.Unmarshal(crypt(key, encrypted), &query)
}

func crypt(key, data []byte) []byte {
	c, err := rc4.NewCipher(key) //nolint:gosec // See the import.
	if err != nil {
		panic(err) // Unreachable: the key is always a SHA-256 sum.
	}
	skip := make([]byte, 1024)
	c.XORKeyStream(skip, skip)
	out := make([]byte, len(data))
	c.XORKeyStream(out, data)
	return out
}

// refusal returns the answer to a request without a valid session, or "".
func (c *Cloud) refusal(r *http.Request) string {
	cookie, err := r.Cookie("serviceToken")
	if err != nil {
		return `{"code":-6,"message":"login required"}`
	}
	if n, err := strconv.Atoi(cookie.Value); err != nil || n < c.validFrom {
		return `{"code":-6,"message":"session expired"}`
	}
	return ""
}

func (c *Cloud) answer(r *http.Request, query dataQuery) string {
	key, list := query.Key, "data_list"
	switch path := r.URL.Path; {
	case strings.HasSuffix(path, "/get_source_list"):
		return `{"code":0,"result":{"list":[{"sid":"band","name":"Test Band","model":"test.band"},{"sid":"phone","name":"Test Phone","model":"test.phone"}]}}`
	case strings.HasSuffix(path, "/get_sport_records_by_time"):
		key, list = WorkoutKey, "sport_records"
	case strings.HasSuffix(path, "/get_aggregated_fitness_data_by_time"):
		key = ReportKey(key)
	}
	if c.timespan > 0 && query.End-query.Start > c.timespan {
		return `{"code":-1,"message":"timespan too long"}`
	}
	if query.Start < c.oldest {
		return `{"code":-1,"message":"too old"}`
	}
	records, next := c.page(key, query)
	text, _ := json.Marshal(map[string]any{"code": 0, "message": "ok", // Cannot fail, see serveLogin.
		"result": map[string]any{list: records, "has_more": next != "", "next_key": next}})
	return string(text)
}

// page returns the records of one page and the cursor of the next one.
func (c *Cloud) page(key string, query dataQuery) (records []Record, next string) {
	if !c.sorted {
		for _, l := range c.records {
			slices.SortStableFunc(l, func(a, b Record) int { return cmp.Compare(a.Time, b.Time) })
		}
		c.sorted = true
	}
	if c.hideFrom != 0 {
		query.End = min(query.End, c.hideFrom)
	}
	all := c.records[key]
	index := func(t int64) int {
		i, _ := slices.BinarySearchFunc(all, t, func(r Record, t int64) int { return cmp.Compare(r.Time, t) })
		return i
	}
	first, end := index(query.Start), index(query.End)
	if query.Next != "" {
		first, _ = strconv.Atoi(query.Next) // An invalid cursor starts at 0.
	}
	end = max(first, end)
	last := min(first+c.pageSize, end)
	if last < end {
		next = strconv.Itoa(last)
	}
	return append([]Record{}, all[first:last]...), next
}

// RoundTrip implements http.RoundTripper, for tests that must not use the
// network.
func (c *Cloud) RoundTrip(r *http.Request) (*http.Response, error) {
	if err := r.Context().Err(); err != nil {
		return nil, err
	}
	w := httptest.NewRecorder()
	c.ServeHTTP(w, r)
	resp := w.Result()
	resp.Request = r
	return resp, nil
}
