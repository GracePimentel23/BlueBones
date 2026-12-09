// api/services/crypto.go
//
// RandomHex (secure random bytes), HashToken (SHA-256, so only hashes of
// session IDs are stored), hmacHex (builds the registration token),
// SafeEqual (constant-time comparison, so timing can't reveal a match).

package services

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
)

// RandomHex = n random bytes as hex
func RandomHex(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		panic("crypto/rand unavailable: " + err.Error())
	}
	return hex.EncodeToString(b)
}

// HashToken is how session ids get stored. only the sha-256 of the cookie
// goes in the db, never the real value
func HashToken(raw string) string {
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}

// hmacHex signs the parts (joined with "|") with HMAC-SHA256 and the secret
// key. used to make the registration token, which can't be forged without the key
func hmacHex(key string, parts ...string) string {
	m := hmac.New(sha256.New, []byte(key))
	for i, p := range parts {
		if i > 0 {
			m.Write([]byte{'|'})
		}
		m.Write([]byte(p))
	}
	return hex.EncodeToString(m.Sum(nil))
}

// SafeEqual compares secrets in constant time (no timing leaks)
func SafeEqual(a, b string) bool {
	return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1
}
