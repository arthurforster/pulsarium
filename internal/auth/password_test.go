package auth_test

import (
	"strings"
	"testing"

	"github.com/arthurforster/pulsarium/internal/auth"
)

func TestPassword(t *testing.T) {
	hash, err := auth.HashPassword("correct horse")
	if err != nil {
		t.Fatal(err)
	}
	if again, _ := auth.HashPassword("correct horse"); again == hash || strings.Contains(hash, "horse") {
		t.Errorf("hash = %s, again %s", hash, again)
	}
	for name, tt := range map[string]struct {
		hash, password string
		want           bool
	}{
		"right":   {hash, "correct horse", true},
		"wrong":   {hash, "Correct horse", false},
		"empty":   {hash, "", false},
		"no hash": {"", "", false},
		"broken":  {"1$x$", "", false},
		"no key":  {"1$00$", "", false},
	} {
		if got := auth.CheckPassword(tt.hash, tt.password); got != tt.want {
			t.Errorf("%s: %v, want %v", name, got, tt.want)
		}
	}
}
