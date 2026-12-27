package xiaomi

import (
	"crypto/rand"
	"crypto/rc4"  //nolint:gosec // The protocol prescribes RC4. TLS protects the transport.
	"crypto/sha1" //nolint:gosec // The protocol prescribes SHA-1 for its signature.
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"net/url"
	"time"
)

const (
	rc4Drop   = 1024 // key stream bytes that the protocol discards
	nonceSize = 12
)

// newNonce returns eight random bytes and the minutes since 1970.
func newNonce(now time.Time) []byte {
	nonce := make([]byte, nonceSize)
	_, _ = rand.Read(nonce[:8])                                  // It never returns an error, see its documentation.
	binary.BigEndian.PutUint32(nonce[8:], uint32(now.Unix()/60)) //nolint:gosec // Minutes fit until the year 10136.
	return nonce
}

// signedNonce derives the key of one request from the session secret.
func signedNonce(ssecurity, nonce []byte) []byte {
	h := sha256.New()
	h.Write(ssecurity)
	h.Write(nonce)
	return h.Sum(nil)
}

// crypt encrypts or decrypts data, which is the same operation in RC4.
func crypt(key, data []byte) []byte {
	c, err := rc4.NewCipher(key) //nolint:gosec // See the import.
	if err != nil {
		panic(err) // Unreachable: the key is always a SHA-256 sum.
	}
	var drop [rc4Drop]byte
	c.XORKeyStream(drop[:], drop[:])
	out := make([]byte, len(data))
	c.XORKeyStream(out, data)
	return out
}

func sign(path, params string, key []byte) string {
	text := "POST&" + path + "&" + params + "&" + base64.StdEncoding.EncodeToString(key)
	sum := sha1.Sum([]byte(text)) //nolint:gosec // See the import.
	return base64.StdEncoding.EncodeToString(sum[:])
}

// encodeForm builds the signed and encrypted body of a request. The first
// signature covers the plain text, the second one the encrypted values.
func encodeForm(path string, data, ssecurity, nonce []byte) string {
	b64 := base64.StdEncoding.EncodeToString
	key := signedNonce(ssecurity, nonce)
	hash := sign(path, "data="+string(data), key)
	encData, encHash := b64(crypt(key, data)), b64(crypt(key, []byte(hash)))
	return url.Values{
		"data":       {encData},
		"rc4_hash__": {encHash},
		"signature":  {sign(path, "data="+encData+"&rc4_hash__="+encHash, key)},
		"_nonce":     {b64(nonce)},
	}.Encode()
}
