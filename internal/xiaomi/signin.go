package xiaomi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/arthurforster/pulsarium/internal/cloud"
)

const (
	signInValidity = 5 * time.Minute
	signInPause    = time.Second // between two questions for the result
)

// SignIn is a login that the user completes in a browser on a page of Xiaomi.
// The service never sees the password.
type SignIn struct {
	URL string // page for the user

	client  *Client
	poll    string
	cookies string
}

// BeginSignIn asks Xiaomi for a login page.
func (c *Client) BeginSignIn(ctx context.Context) (*SignIn, error) {
	// Without credentials the login answers with the parameters of the service.
	var service struct {
		SID      string `json:"sid"`
		QS       string `json:"qs"`
		Callback string `json:"callback"`
	}
	if _, err := c.getJSON(ctx, c.loginURL(), "", &service); err != nil {
		return nil, err
	}
	var page struct {
		LoginURL string `json:"loginUrl"`
		Poll     string `json:"lp"`
	}
	header, err := c.getJSON(ctx, c.opts.SignInURL+"?"+url.Values{
		"_qrsize": {"240"}, "_hasLogo": {"false"}, "_locale": {"en_US"}, "serviceParam": {""},
		"sid": {service.SID}, "qs": {service.QS}, "callback": {service.Callback},
	}.Encode(), "", &page)
	if err != nil {
		return nil, err
	}
	// The browser of the user must not be sent anywhere else.
	if !sameSite(c.opts.SignInURL, page.LoginURL) || page.Poll == "" {
		return nil, &cloud.RefusedError{Reason: "unexpected login page"}
	}
	return &SignIn{URL: page.LoginURL, client: c, poll: page.Poll, cookies: strings.Join(cookiesOf(header), "; ")}, nil
}

// Wait returns the credentials after the user has logged in. It gives up after
// some minutes. The region is not part of the result.
func (s *SignIn) Wait(ctx context.Context) (Credentials, error) {
	ctx, cancel := context.WithTimeout(ctx, signInValidity)
	defer cancel()
	for {
		// Xiaomi answers when the user is done, or lets the request time out.
		var reply loginReply
		_, err := s.client.getJSON(ctx, s.poll, s.cookies, &reply)
		cred := Credentials{UserID: reply.userID(), PassToken: reply.PassToken}
		if err == nil && cred.UserID != "" && cred.PassToken != "" {
			return cred, nil
		}
		if _, ok := errors.AsType[*cloud.TransientError](err); err != nil && !ok && ctx.Err() == nil {
			return Credentials{}, err
		}
		if err := s.client.Pause(ctx, signInPause); err != nil {
			return Credentials{}, err
		}
	}
}

// getJSON sends one request to the login servers.
func (c *Client) getJSON(ctx context.Context, address, cookies string, result any) (http.Header, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, http.NoBody)
	if err != nil {
		return nil, &cloud.RefusedError{Reason: "invalid login URL"} // The error would show the URL.
	}
	if cookies != "" {
		req.Header.Set("Cookie", cookies)
	}
	body, header, err := c.do(req)
	if err != nil {
		return nil, sessionToLogin(err)
	}
	if json.Unmarshal([]byte(strings.TrimPrefix(string(body), loginPrefix)), result) != nil {
		return nil, &cloud.TransientError{Reason: "unexpected login response"}
	}
	return header, nil
}

// sameSite reports whether other is on the host of site or below it.
func sameSite(site, other string) bool {
	a, err1 := url.Parse(site)
	b, err2 := url.Parse(other)
	return err1 == nil && err2 == nil && a.Scheme == b.Scheme && b.User == nil &&
		(a.Host == b.Host || strings.HasSuffix(b.Host, "."+a.Host))
}

func cookiesOf(header http.Header) (cookies []string) {
	for _, v := range header.Values("Set-Cookie") {
		pair, _, _ := strings.Cut(v, ";")
		cookies = append(cookies, pair)
	}
	return cookies
}
