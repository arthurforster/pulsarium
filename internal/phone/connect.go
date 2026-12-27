package phone

import (
	"encoding/base64"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"rsc.io/qr"
)

const (
	keyHeader    = "X-Api-Key"
	linkValidity = 15 * time.Minute
	linkPurpose  = "connect"
)

// Huawei is the brand whose data the service fetches itself. There the app only
// does the login, see people.Registry.Register.
const Huawei = "huawei"

// Link is a short-lived page that connects a phone.
type Link struct {
	URL        string `json:"url"`
	ValidUntil string `json:"valid_until"`
	Note       string `json:"note"`
}

// NewLink returns a link to the page. base is the address of the service as
// clients see it.
func (s *Service) NewLink(base string) Link {
	until := s.now().Truncate(time.Minute).Add(linkValidity) // The QR code stays the same for a minute.
	return Link{
		URL:        base + "/connect/" + s.keys.Ticket(linkPurpose, until),
		ValidUntil: until.In(s.loc).Format("2006-01-02T15:04Z07:00"),
		Note: "Give the user this link. The page shows the steps for each brand. " +
			"Best opened on the phone, a computer shows a QR code for it. The page contains a key that can add data but not read any, so the link is only for the user.",
	}
}

// ValidCode checks the last part of such a link.
func (s *Service) ValidCode(code string) bool {
	return s.keys.ValidTicket(code, linkPurpose, s.now())
}

// Setup is what an app on the phone needs.
type Setup struct {
	URL    string `json:"url"`
	Header string `json:"header"`
	Key    string `json:"key"`
	App    string `json:"app"` // link that opens the app and connects it
	QR     string `json:"qr"`  // image as data URI, opens the page for a brand on a phone
}

// Setup returns the settings for a phone. brand is what the user has chosen, or empty.
func (s *Service) Setup(base, brand string) (Setup, error) {
	out := Setup{URL: base + "/upload", Header: keyHeader, Key: s.keys.Key(uploadPurpose)}
	link := url.Values{"url": {out.URL}, "key": {out.Key}}
	if brand == Huawei {
		link.Set("brand", brand)
	}
	out.App = "pulsarium://connect?" + link.Encode()
	code, err := qr.Encode(s.NewLink(base).URL+"#"+url.PathEscape(brand), qr.L)
	if err != nil {
		return Setup{}, fmt.Errorf("create QR code: %w", err)
	}
	out.QR = "data:image/png;base64," + base64.StdEncoding.EncodeToString(code.PNG())
	return out, nil
}

// BaseURL returns the address under which the client reached the service. It
// trusts the proxy in front of it.
func BaseURL(r *http.Request) string {
	proto, _, _ := strings.Cut(r.Header.Get("X-Forwarded-Proto"), ",")
	if r.TLS != nil || strings.TrimSpace(proto) == "https" {
		return "https://" + r.Host
	}
	return "http://" + r.Host
}
