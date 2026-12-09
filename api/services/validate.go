// api/services/validate.go
//
// Whitelist checks: ValidUsername, ValidPassword, ValidHexToken, and
// CleanHeader, which trims headers before they're stored.

package services

import (
	"regexp"
	"strings"
	"unicode/utf8"
)

var usernameRe = regexp.MustCompile(`^[A-Za-z0-9_]{3,20}$`)
var hexTokenRe = regexp.MustCompile(`^[0-9a-f]{64}$`)

const (
	minPassword = 8
	maxPassword = 72 // bcrypt ignores anything past 72 bytes
	//TODO: should these be in config?
)

// ValidUsername: 3-20 letters, numbers or underscores (whitelist)
func ValidUsername(s string) bool { return usernameRe.MatchString(s) }

// ValidPassword: 8-72 bytes of valid text. 72 is bcrypt's limit
func ValidPassword(s string) bool {
	return len(s) >= minPassword && len(s) <= maxPassword && utf8.ValidString(s)
}

// ValidHexToken: exactly 64 lowercase hex chars, the shape of both the
// session cookie and the reg token. anything else is rejected before the db
func ValidHexToken(s string) bool { return hexTokenRe.MatchString(s) }

// CleanHeader trims and shortens a header before we store it
func CleanHeader(s string, max int) string {
	s = strings.TrimSpace(s)
	if len(s) > max {
		s = s[:max]
	}
	return strings.ToValidUTF8(s, "")
}
