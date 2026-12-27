// Package huawei is a client for the unofficial cloud API of the app Huawei
// Health. The protocol was learned from the projects that NOTICE.md lists.
package huawei

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/arthurforster/pulsarium/internal/cloud"
)

const (
	loginApp   = "10414141" // ID of the app at the login
	dataApp    = "com.huawei.health"
	appVersion = "and_health_16.1.6.320"

	obtainPath  = "/commonAbility/userAccessToken/obtain"
	refreshPath = "/commonAbility/userAccessToken/refresh"

	tokenReserve  = 2 * time.Minute // renews an access token before it expires
	tokenLifetime = 30 * time.Minute
)

// site is a data center. The account decides which one has the data, all others
// answer without data instead of an error.
type site struct{ session, data string }

var sites = map[string]site{
	"1": {"https://healthcommon-drcn.things.dbankcloud.com", "https://healthdata.dbankcloud.cn"},
	"5": {"https://healthcommon-dra.things.dbankcloud.com", "https://sportdata-dra.things.dbankcloud.com"},
	"7": {"https://healthcommon-dre.things.dbankcloud.com", "https://sportdata-dre.things.dbankcloud.com"},
	"8": {"https://healthcommon-drru.things.dbankcloud.ru", "https://sportdata-drru.things.dbankcloud.ru"},
}

// Europe is the site of accounts from Europe, the Middle East and Africa.
const Europe = "7"

// ValidSite reports whether the site is known.
func ValidSite(id string) bool { _, ok := sites[id]; return ok }

func isHost(host string) bool {
	for _, s := range sites {
		if s.session == "https://"+host || s.data == "https://"+host {
			return true
		}
	}
	return false
}

// Tokens are a login. The refresh token is valid for about 180 days.
type Tokens struct {
	Access  string `json:"access"`
	Expires int64  `json:"expires"` // Unix seconds
	Refresh string `json:"refresh"`
	UserID  string `json:"user_id"`
	Site    string `json:"site"`
}

// Options configure a Client.
type Options struct {
	// Load returns the current tokens.
	Load func() (Tokens, error)
	// Save stores renewed tokens.
	Save func(Tokens) error
	// Location decides when a day starts.
	Location *time.Location

	// The remaining fields are for tests. Zero values select the real cloud.
	URL string // replaces all hosts
	Now func() time.Time
	cloud.Options
}

// Client reads the data of one account. It must not be used by several
// goroutines at the same time.
type Client struct {
	*cloud.Caller
	opts   Options
	tokens Tokens
}

// New returns a client. It does not connect.
func New(opts Options) *Client {
	if opts.Now == nil {
		opts.Now = time.Now
	}
	return &Client{Caller: cloud.NewCaller(opts.Options, isHost), opts: opts}
}

// SignIn trades the code of a login on the page of Huawei for tokens. A code
// works once, so there is no second try.
func (c *Client) SignIn(ctx context.Context, siteID, code string) (Tokens, error) {
	if !ValidSite(siteID) {
		return Tokens{}, &cloud.RefusedError{Reason: "unknown region"}
	}
	return c.session(ctx, Tokens{Site: siteID}, obtainPath, map[string]any{"authorizationCode": code, "appId": loginApp})
}

// refresh renews the access token.
func (c *Client) refresh(ctx context.Context) error {
	return c.Retry(ctx, func() error {
		renewed, err := c.session(ctx, c.tokens, refreshPath, map[string]any{"refreshToken": c.tokens.Refresh, "appId": loginApp})
		if err != nil {
			return err
		}
		// Huawei can replace the refresh token, so nothing may use it unsaved.
		if err := c.opts.Save(renewed); err != nil {
			return fmt.Errorf("save renewed tokens: %w", err)
		}
		c.tokens = renewed
		return nil
	})
}

// session asks for tokens. The answer completes old.
func (c *Client) session(ctx context.Context, old Tokens, path string, body map[string]any) (Tokens, error) {
	var reply struct {
		Access  text   `json:"accessToken"`
		Expires number `json:"accessTokenExpireTime"` // Unix milliseconds
		Refresh text   `json:"refreshToken"`
		UserID  text   `json:"uid"`
		Site    text   `json:"siteId"`
	}
	header := http.Header{}
	if old.UserID != "" {
		header.Set("X-Huid", old.UserID)
	}
	if err := c.post(ctx, c.base(sites[old.Site].session)+path, header, body, &reply); err != nil {
		if errors.Is(err, cloud.ErrSession) {
			err = cloud.ErrLogin
		}
		return Tokens{}, err
	}
	t := Tokens{
		Access: string(reply.Access), Expires: int64(reply.Expires) / 1000,
		Refresh: cmp.Or(string(reply.Refresh), old.Refresh), UserID: cmp.Or(string(reply.UserID), old.UserID), Site: old.Site,
	}
	if ValidSite(string(reply.Site)) {
		t.Site = string(reply.Site)
	}
	if t.Expires <= 0 {
		t.Expires = c.opts.Now().Add(tokenLifetime).Unix()
	}
	if t.Access == "" || t.Refresh == "" || t.UserID == "" {
		return Tokens{}, &cloud.RefusedError{Reason: "incomplete answer to the login"}
	}
	return t, nil
}

// query reads data. If the session was refused, it is renewed once.
func (c *Client) query(ctx context.Context, path string, params map[string]any, result any) error {
	if c.tokens.Refresh == "" {
		tokens, err := c.opts.Load()
		if err != nil {
			return fmt.Errorf("load tokens: %w", err)
		}
		c.tokens = tokens
	}
	if c.opts.Now().Add(tokenReserve).Unix() >= c.tokens.Expires {
		if err := c.refresh(ctx); err != nil {
			return err
		}
	}
	err := c.data(ctx, path, params, result)
	if errors.Is(err, cloud.ErrSession) {
		if err := c.refresh(ctx); err != nil {
			return err
		}
		if err = c.data(ctx, path, params, result); errors.Is(err, cloud.ErrSession) {
			return &cloud.RefusedError{Reason: "not allowed for this account"}
		}
	}
	return err
}

func (c *Client) data(ctx context.Context, path string, params map[string]any, result any) error {
	t := c.tokens
	header := http.Header{}
	header.Set("Authorization", "Bearer "+t.Access)
	header.Set("X-Token", t.Access)
	header.Set("X-Token-Type", "2")
	header.Set("X-Huid", t.UserID)
	siteID, _ := strconv.Atoi(t.Site) // Only known sites are stored.
	params["token"], params["tokenType"], params["appId"] = t.Access, 2, dataApp
	params["source"], params["siteId"] = 1, siteID
	return c.Retry(ctx, func() error {
		params["ts"] = c.opts.Now().UnixMilli()
		return c.post(ctx, c.base(sites[t.Site].data)+path, header, params, result)
	})
}

func (c *Client) base(host string) string { return cmp.Or(c.opts.URL, host) }

// post sends a request once and decodes the answer.
func (c *Client) post(ctx context.Context, address string, header http.Header, body map[string]any, result any) error {
	data, err := json.Marshal(body)
	if err != nil {
		return fmt.Errorf("encode request: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, address, bytes.NewReader(data))
	if err != nil {
		return errors.New("invalid address")
	}
	req.Header = header.Clone()
	req.Header.Set("Content-Type", "application/json;charset=UTF-8")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("X-Version", appVersion)
	req.Header.Set("X-Ts", strconv.FormatInt(c.opts.Now().UnixMilli(), 10))
	reply, err := c.Send(req)
	if err != nil {
		return err
	}
	return decode(reply, result)
}

// Codes that end a session or a login.
var (
	sessionCodes = []number{1002, 1004}
	loginCodes   = []number{1005, 20020001, 20020003}
)

// decode reads an answer. A failure can hide behind a successful status, and
// the reason for a failed one in the text.
func decode(reply cloud.Reply, result any) error {
	var envelope struct {
		Result number `json:"resultCode"`
		Code   number `json:"code"`
		Ret    number `json:"retCode"`
	}
	readable := json.Unmarshal(reply.Body, &envelope) == nil
	code := cmp.Or(envelope.Result, envelope.Code, envelope.Ret)
	switch {
	case slices.Contains(sessionCodes, code):
		return cloud.ErrSession
	case slices.Contains(loginCodes, code):
		return cloud.ErrLogin
	case code != 0:
		return &cloud.RefusedError{Reason: fmt.Sprintf("Huawei error code %.0f", code)}
	}
	if err := reply.Refusal(); err != nil {
		return err
	}
	if !readable {
		return &cloud.TransientError{Reason: "unreadable response"}
	}
	if json.Unmarshal(reply.Body, result) != nil {
		return &cloud.RefusedError{Reason: "unexpected response format"}
	}
	return nil
}

// number is a number that also arrives as a string. Everything else is 0,
// which Huawei uses for "not measured".
type number float64

func (n *number) UnmarshalJSON(b []byte) error {
	v, err := strconv.ParseFloat(strings.Trim(string(b), `"`), 64)
	if err != nil || v != v || v > maxNumber || v < -maxNumber {
		v = 0
	}
	*n = number(v)
	return nil
}

const maxNumber = 1e15

// text is a string that also arrives as a number.
type text string

func (t *text) UnmarshalJSON(b []byte) error {
	if s := string(b); s != "null" {
		*t = text(strings.Trim(s, `"`))
		if b[0] == '"' {
			return json.Unmarshal(b, (*string)(t))
		}
	}
	return nil
}
