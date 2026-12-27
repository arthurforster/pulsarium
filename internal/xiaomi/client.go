// Package xiaomi is a client for the unofficial cloud APIs of the apps Mi Fitness
// and Xiaomi Home. The protocol was learned from the projects that NOTICE.md lists.
package xiaomi

import (
	"cmp"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"strings"
	"time"

	"github.com/arthurforster/pulsarium/internal/cloud"
)

const (
	defaultLoginURL  = "https://account.xiaomi.com/pass/serviceLogin"
	defaultSignInURL = "https://account.xiaomi.com/longPolling/loginUrl"
	loginPrefix      = "&&&START&&&"
	userAgent        = "Dalvik/2.1.0 (Linux; U; Android 14)"

	// Names of the apps at the login. A session is only valid for one of them.
	miFitness  = "miothealth"
	xiaomiHome = "xiaomiio"
)

// Credentials identify a Xiaomi account and the data center of its data.
type Credentials struct {
	UserID, PassToken string
	Region            string // for example "de"
}

// Options configure a Client.
type Options struct {
	// Load returns the current credentials. The client calls it before every
	// login, because another process may have renewed the token.
	Load func() (Credentials, error)
	// Save stores credentials that Xiaomi renewed at a login.
	Save func(Credentials) error

	// The remaining fields are for tests. Zero values select the real cloud.
	LoginURL, SignInURL, DataURL string
	cloud.Options
}

// Client talks to the cloud. It keeps the session in memory only. It must not
// be used by several goroutines at the same time.
type Client struct {
	*cloud.Caller
	opts      Options
	app       string
	userID    string
	ssecurity []byte // nil without a session
	cookies   string
	dataURL   string
}

// New returns a client for the data of Mi Fitness. It does not connect.
func New(opts Options) *Client { return newClient(miFitness, opts) }

func newClient(app string, opts Options) *Client {
	if opts.LoginURL == "" {
		opts.LoginURL = defaultLoginURL
	}
	if opts.SignInURL == "" {
		opts.SignInURL = defaultSignInURL
	}
	return &Client{Caller: cloud.NewCaller(opts.Options, isHost), opts: opts, app: app}
}

func dataHost(region string) string {
	if region == "cn" {
		return "hlth.io.mi.com"
	}
	return region + ".hlth.io.mi.com"
}

func isHost(host string) bool {
	return host == "account.xiaomi.com" || strings.HasSuffix(host, ".account.xiaomi.com") || strings.HasSuffix(host, ".io.mi.com")
}

// Login trades the passToken for a new session. It returns cloud.ErrLogin when
// Xiaomi refuses the token.
func (c *Client) Login(ctx context.Context) error {
	cred, err := c.opts.Load()
	if err != nil {
		return fmt.Errorf("load credentials: %w", err)
	}
	reply, err := c.requestLogin(ctx, cred)
	if err != nil {
		return err
	}
	key, err := base64.StdEncoding.DecodeString(reply.Ssecurity)
	if err != nil || len(key) == 0 || reply.Code != 0 || reply.PassToken == "" || reply.Location == "" {
		return cloud.ErrLogin
	}
	cookies, err := c.sessionCookies(ctx, reply.Location)
	if err != nil {
		return err
	}
	c.ssecurity, c.cookies, c.dataURL = key, cookies, c.opts.DataURL
	if c.dataURL == "" {
		c.dataURL = "https://" + dataHost(cred.Region)
	}

	renewed := Credentials{UserID: cmp.Or(reply.userID(), cred.UserID), PassToken: reply.PassToken, Region: cred.Region}
	c.userID = renewed.UserID
	if renewed != cred {
		if err := c.opts.Save(renewed); err != nil {
			return fmt.Errorf("save renewed credentials: %w", err)
		}
	}
	return nil
}

type loginReply struct {
	Code      int             `json:"code"`
	PassToken string          `json:"passToken"`
	UserID    json.RawMessage `json:"userId"` // number or string
	Ssecurity string          `json:"ssecurity"`
	Location  string          `json:"location"`
}

func (r loginReply) userID() string {
	id := strings.Trim(string(r.UserID), `"`)
	if id == "null" {
		return ""
	}
	return id
}

func (c *Client) loginURL() string { return c.opts.LoginURL + "?_json=true&sid=" + c.app }

func (c *Client) requestLogin(ctx context.Context, cred Credentials) (loginReply, error) {
	var reply loginReply
	err := c.Retry(ctx, func() error {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.loginURL(), http.NoBody)
		if err != nil {
			return errors.New("invalid login URL")
		}
		req.Header.Set("Cookie", "userId="+cred.UserID+"; passToken="+cred.PassToken)
		body, _, err := c.do(req)
		if err != nil {
			return err
		}
		text, ok := strings.CutPrefix(string(body), loginPrefix)
		if !ok || json.Unmarshal([]byte(text), &reply) != nil {
			return &cloud.TransientError{Reason: "unexpected login response"}
		}
		return nil
	})
	return reply, sessionToLogin(err)
}

// sessionCookies follows the ticket URL that a successful login returns.
func (c *Client) sessionCookies(ctx context.Context, ticketURL string) (string, error) {
	var cookies []string
	err := c.Retry(ctx, func() error {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, ticketURL, http.NoBody)
		if err != nil {
			return &cloud.RefusedError{Reason: "invalid redirect after login"} // The error would show the ticket.
		}
		_, header, err := c.do(req)
		if err != nil {
			return err
		}
		cookies = cookiesOf(header)
		return nil
	})
	if err == nil && len(cookies) == 0 {
		err = &cloud.RefusedError{Reason: "login returned no session"}
	}
	return strings.Join(cookies, "; "), sessionToLogin(err)
}

// sessionToLogin turns a refusal during the login itself into cloud.ErrLogin.
func sessionToLogin(err error) error {
	if errors.Is(err, cloud.ErrSession) {
		return cloud.ErrLogin
	}
	return err
}

// ensureLogin logs in when there is no session.
func (c *Client) ensureLogin(ctx context.Context) error {
	if c.ssecurity == nil {
		if err := c.Login(ctx); err != nil {
			return err
		}
	}
	return nil
}

// call sends a request to Mi Fitness and decodes the result.
func (c *Client) call(ctx context.Context, path string, payload, result any) error {
	if err := c.ensureLogin(ctx); err != nil {
		return err
	}
	return c.post(ctx, c.dataURL, path, nil, payload, result)
}

// post sends one signed request. The signature covers path but not base.
func (c *Client) post(ctx context.Context, base, path string, header http.Header, payload, result any) error {
	data, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("encode request: %w", err)
	}
	return c.Retry(ctx, func() error {
		nonce := newNonce(time.Now())
		form := encodeForm(path, data, c.ssecurity, nonce)
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+path, strings.NewReader(form))
		if err != nil {
			return errors.New("invalid data URL")
		}
		maps.Copy(req.Header, header)
		req.Header.Set("Cookie", c.cookies)
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		body, _, err := c.do(req)
		if err != nil {
			return err
		}
		encrypted, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(body)))
		if err != nil {
			// A refused session can be answered with plain JSON.
			return decodeReply(body, nil)
		}
		return decodeReply(crypt(signedNonce(c.ssecurity, nonce), encrypted), result)
	})
}

// decodeReply reads the envelope of a response. A nil result accepts refusals
// only.
func decodeReply(plain []byte, result any) error {
	var reply struct {
		Code    *int            `json:"code"`
		Message string          `json:"message"`
		Result  json.RawMessage `json:"result"`
	}
	if json.Unmarshal(plain, &reply) != nil || reply.Code == nil {
		return &cloud.TransientError{Reason: "unreadable response"}
	}
	switch {
	case isSessionRefusal(*reply.Code, reply.Message):
		return cloud.ErrSession
	case *reply.Code != 0:
		return &cloud.RefusedError{Reason: fmt.Sprintf("Xiaomi error code %d", *reply.Code)}
	case result == nil:
		return &cloud.TransientError{Reason: "unencrypted response"}
	case len(reply.Result) == 0 || string(reply.Result) == "null":
		return nil
	}
	if json.Unmarshal(reply.Result, result) != nil {
		return &cloud.RefusedError{Reason: "unexpected response format"}
	}
	return nil
}

func isSessionRefusal(code int, message string) bool {
	switch code {
	case http.StatusUnauthorized, http.StatusForbidden, -6, -10001:
		return true
	}
	message = strings.ToLower(message)
	return strings.Contains(message, "login required") ||
		strings.Contains(message, "session expired") ||
		strings.Contains(message, "unauthorized")
}

// do sends a request once and returns the body and the header.
func (c *Client) do(req *http.Request) ([]byte, http.Header, error) {
	req.Header.Set("User-Agent", userAgent)
	reply, err := c.Send(req)
	if err == nil {
		err = reply.Refusal()
	}
	return reply.Body, reply.Header, err
}
