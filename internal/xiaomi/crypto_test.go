package xiaomi

import (
	"bytes"
	"encoding/hex"
	"testing"
	"time"
)

// The vectors come from tests/test_xiaomi_crypto.py in kaarlyz/mi-fitness-mcp,
// see NOTICE.md.

func fromHex(t *testing.T, s string) []byte {
	t.Helper()
	b, err := hex.DecodeString(s)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestCryptVector(t *testing.T) {
	key := fromHex(t, "000102030405060708090a0b0c0d0e0f101112131415161718191a1b1c1d1e1f")
	plain := []byte("xiaomi-wire-protocol")
	want := fromHex(t, "ce0131835d9ad18c36d39e531a260c06eeaac74f")
	got := crypt(key, plain)
	if !bytes.Equal(got, want) {
		t.Errorf("crypt() = %x, want %x", got, want)
	}
	if back := crypt(key, got); !bytes.Equal(back, plain) {
		t.Errorf("crypt(crypt()) = %q, want %q", back, plain)
	}
}

func TestEncodeFormVector(t *testing.T) {
	got := encodeForm(fitnessPath, []byte(`{"start_time":1,"end_time":2,"key":"steps"}`),
		[]byte("ssecurity-vector"), fromHex(t, "00010203040506070000002a"))
	want := "_nonce=AAECAwQFBgcAAAAq" +
		"&data=g3vvfqg%2B813N5ohDgSOvbGz2M%2B0opF38V%2BqwdO9OVVMVxTFlJM%2ByD90CXg%3D%3D" +
		"&rc4_hash__=y3bsf6oBz2mKuNdQlTbbMRfBaeMPhWf0er3Tew%3D%3D" +
		"&signature=JMynzC0ejL760w9gb9wRbpyvQ34%3D"
	if got != want {
		t.Errorf("encodeForm() =\n%s\nwant\n%s", got, want)
	}
}

func TestNewNonce(t *testing.T) {
	a, b := newNonce(time.Unix(42*60, 0)), newNonce(time.Unix(42*60, 0))
	if want := []byte{0, 0, 0, 42}; !bytes.Equal(a[8:], want) {
		t.Errorf("time in nonce = %v, want %v", a[8:], want)
	}
	if bytes.Equal(a, b) {
		t.Error("two nonces are equal")
	}
}
