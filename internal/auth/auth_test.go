package auth_test

import (
	"testing"
	"time"

	"github.com/arthurforster/pulsarium/internal/auth"
)

func TestKeys(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	k, other := auth.New("token"), auth.New("other")
	ticket := k.Ticket("page", now.Add(time.Minute))
	for name, tt := range map[string]struct{ got, want bool }{
		"token":             {k.Matches("token"), true},
		"wrong token":       {k.Matches("Token"), false},
		"key":               {k.MatchesKey(k.Key("a"), "a"), true},
		"key, other use":    {k.MatchesKey(k.Key("a"), "b"), false},
		"key, other token":  {other.MatchesKey(k.Key("a"), "a"), false},
		"ticket":            {k.ValidTicket(ticket, "page", now), true},
		"expired ticket":    {k.ValidTicket(ticket, "page", now.Add(time.Minute)), false},
		"ticket, other use": {k.ValidTicket(ticket, "session", now), false},
		"extended ticket":   {k.ValidTicket("z"+ticket, "page", now), false},
		"empty ticket":      {k.ValidTicket("", "page", now), false},
	} {
		if tt.got != tt.want {
			t.Errorf("%s: %v, want %v", name, tt.got, tt.want)
		}
	}
}

// Phones and AI assistants keep their keys, so an update must not change them.
func TestKeyStaysTheSame(t *testing.T) {
	const want = "bf583604d3c265bffb0f912399519cf308bfe115bd73cbf7463c556668b56bbc"
	if got := auth.New("token").Key("upload"); got != want {
		t.Errorf("Key() = %s, want %s", got, want)
	}
}
