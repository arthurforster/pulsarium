// Package huaweitest imitates the cloud of Huawei Health with artificial data.
// Tests use it. The service itself does not.
package huaweitest

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// UserID is the only user of the cloud. It is larger than a float can hold.
const UserID = "900860000123456789"

// The largest timespan of a request.
const maxDays = 10

type object = map[string]any

// Cloud is an artificial cloud. It accepts each code once.
type Cloud struct {
	URL string

	mu       sync.Mutex
	loc      *time.Location
	codes    map[string]bool
	session  int // number of the valid access token
	refresh  string
	lifetime time.Duration
	now      func() time.Time
	rows     map[string][]row
	fail     map[string]string // answers by the end of the path
	requests []string
}

type row struct {
	at    time.Time
	list  string // where the answer has it
	value object
}

// Start runs a cloud for the duration of a test. Days start in loc.
func Start(t testing.TB, loc *time.Location, now func() time.Time, codes ...string) *Cloud {
	t.Helper()
	c := &Cloud{loc: loc, now: now, codes: map[string]bool{}, refresh: "refresh-secret", lifetime: time.Hour,
		rows: map[string][]row{}, fail: map[string]string{}}
	for _, code := range codes {
		c.codes[code] = true
	}
	server := httptest.NewServer(c)
	t.Cleanup(server.Close)
	c.URL = server.URL
	return c
}

func (c *Cloud) update(f func()) {
	c.mu.Lock()
	defer c.mu.Unlock()
	f()
}

// ExpireSession makes the access token invalid.
func (c *Cloud) ExpireSession() { c.update(func() { c.session++ }) }

// EndLogin makes the refresh token invalid, too.
func (c *Cloud) EndLogin() { c.update(func() { c.session++; c.refresh = "" }) }

// RenewRefresh hands out another refresh token from now on.
func (c *Cloud) RenewRefresh(token string) { c.update(func() { c.refresh = token }) }

// Fail answers a path with this text, or normally again if it is empty.
func (c *Cloud) Fail(path, answer string) { c.update(func() { c.fail[path] = answer }) }

// Requests returns the last part of the path of all requests so far.
func (c *Cloud) Requests() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]string(nil), c.requests...)
}

// Clear removes everything.
func (c *Cloud) Clear() { c.update(func() { clear(c.rows) }) }

func (c *Cloud) add(path, list string, at time.Time, value object) {
	c.update(func() { c.rows[path] = append(c.rows[path], row{at, list, value}) })
}

func (c *Cloud) dayOf(at time.Time) int {
	n, _ := strconv.Atoi(at.In(c.loc).Format("20060102"))
	return n
}

// AddDay adds the total of a day, for sport 0, or a part of it.
func (c *Cloud) AddDay(at time.Time, sport int, values map[string]any) {
	c.add("getSportsStat", "sportStat", at, object{"recordDay": c.dayOf(at), "sportType": sport, "sportBasicInfo": values})
}

// AddHealth adds a daily value to a list, for example heartRateTotal with the
// block heartRateBasic.
func (c *Cloud) AddHealth(at time.Time, list, block string, values map[string]any) {
	c.add("getHealthStat", list, at, object{"recordDay": strconv.Itoa(c.dayOf(at)), block: values})
}

// AddMinute adds a part of a workout.
func (c *Cloud) AddMinute(at time.Time, sport int, values map[string]any) {
	c.add("getSportsDataByTime", "data", at, object{"startTime": at.UnixMilli(), "endTime": at.Add(time.Minute).UnixMilli(),
		"sportType": sport, "deviceCode": 1, "sportBasicInfos": []object{values}})
}

// AddRecord adds a single value of a type.
func (c *Cloud) AddRecord(at time.Time, typ int, key, value string) {
	c.add("getHealthData", "data", at, object{"startTime": at.UnixMilli(), "endTime": at.UnixMilli(), "type": typ, "dataId": 0,
		"samplePoints": []object{{"startTime": at.UnixMilli(), "endTime": at.UnixMilli(), "key": key, "value": value}}})
}

func (c *Cloud) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	c.mu.Lock()
	defer c.mu.Unlock()
	path := r.URL.Path[strings.LastIndex(r.URL.Path, "/")+1:]
	c.requests = append(c.requests, path)
	var body object
	_ = json.NewDecoder(r.Body).Decode(&body) // An empty body has no token.
	if answer := c.fail[path]; answer != "" {
		if status, err := strconv.Atoi(answer); err == nil {
			w.WriteHeader(status)
			return
		}
		_, _ = fmt.Fprint(w, answer)
		return
	}
	_ = json.NewEncoder(w).Encode(c.answer(path, r.Header, body)) // The client can be gone.
}

func refusal(code int) object { return object{"resultCode": code, "resultDesc": "refused"} }

func (c *Cloud) answer(path string, header http.Header, body object) object {
	switch path {
	case "obtain":
		code, _ := body["authorizationCode"].(string)
		if !c.codes[code] {
			return refusal(20020001)
		}
		delete(c.codes, code)
		if c.refresh == "" {
			c.refresh = "refresh-secret"
		}
		return c.tokens()
	case "refresh":
		if c.refresh == "" || body["refreshToken"] == "" || header.Get("x-huid") != UserID {
			return refusal(20020003)
		}
		return c.tokens()
	}
	token := c.token()
	if body["token"] != token || header.Get("x-token") != token || header.Get("Authorization") != "Bearer "+token {
		return refusal(1002)
	}
	from, to, ok := c.window(body)
	if !ok {
		return refusal(1001)
	}
	return c.data(path, body, from, to)
}

func (c *Cloud) token() string { return "access-secret-" + strconv.Itoa(c.session) }

func (c *Cloud) tokens() object {
	c.session++
	return object{"resultCode": "0", "accessToken": c.token(), "accessTokenExpireTime": strconv.FormatInt(c.now().Add(c.lifetime).UnixMilli(), 10),
		"refreshToken": c.refresh, "uid": json.Number(UserID), "siteId": 7}
}

// window reads the timespan, which is in days or in milliseconds.
func (c *Cloud) window(body object) (from, to time.Time, ok bool) {
	start, _ := body["startTime"].(float64)
	end, _ := body["endTime"].(float64)
	if body["queryType"] == 2.0 {
		from, to = time.UnixMilli(int64(start)), time.UnixMilli(int64(end))
	} else {
		var err1, err2 error
		from, err1 = time.ParseInLocation("20060102", strconv.Itoa(int(start)), c.loc)
		to, err2 = time.ParseInLocation("20060102", strconv.Itoa(int(end)), c.loc)
		if err1 != nil || err2 != nil {
			return from, to, false
		}
		to = to.AddDate(0, 0, 1)
	}
	return from, to, from.Before(to) && !to.After(from.AddDate(0, 0, maxDays))
}

func (c *Cloud) data(path string, body object, from, to time.Time) object {
	out := object{"resultCode": 0}
	lists := map[string][]object{}
	for _, r := range c.rows[path] {
		typ, typed := r.value["type"]
		if !r.at.Before(from) && r.at.Before(to) && (!typed || body["type"] == float64(typ.(int))) {
			lists[r.list] = append(lists[r.list], r.value)
		}
	}
	for name, list := range lists {
		if name == "data" { // grouped, here by nothing
			out[name] = object{"0": list}
			continue
		}
		out[name] = list
	}
	return out
}
