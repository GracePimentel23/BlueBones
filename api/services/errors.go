// api/services/errors.go
//
// AppError, the expected-error type sent to the client as {code, message}.

// services is the app logic, it sits between the handlers and repo
package services

import (
	"fmt"
)

// AppError is an error we expect and send back to the client as
// { error: { code, message } }
type AppError struct {
	Status  int      `json:"-"`
	Code    string   `json:"code"`
	Message string   `json:"message"`
	Reason  string   `json:"reason,omitempty"`
	Fields  []string `json:"fields,omitempty"`
}

// Error lets an AppError be used as a normal go error (shows up in logs as
// CODE: message)
func (e *AppError) Error() string { return fmt.Sprintf("%s: %s", e.Code, e.Message) }

// NewError makes an AppError with an http status, a code the client can
// check, and a message to show the user
func NewError(status int, code, msg string) *AppError {
	return &AppError{Status: status, Code: code, Message: msg}
}

var (
	ErrNotAuthenticated   = NewError(401, "NOT_AUTHENTICATED", "Please log in.")
	ErrInvalidCredentials = NewError(401, "INVALID_CREDENTIALS", "Wrong username or password.")
	ErrTooManyAttempts    = NewError(429, "TOO_MANY_ATTEMPTS", "Too many login attempts. Try again in a few minutes.")
	ErrInvalidToken       = NewError(403, "INVALID_TOKEN", "This form is no longer valid. Please reload the page.")
	ErrTokenExpired       = NewError(403, "TOKEN_EXPIRED", "This form expired. Please reload the page.")
	ErrTokenMismatch      = NewError(403, "TOKEN_MISMATCH", "This form was opened from a different browser or network. Please reload the page.")
	ErrUsernameTaken      = NewError(409, "USERNAME_TAKEN", "That username is already taken.")

	ErrCannotChallengeSelf = NewError(400, "CANNOT_CHALLENGE_SELF", "You can't challenge yourself.")
	ErrUserNotFound        = NewError(404, "USER_NOT_FOUND", "That player doesn't exist.")
	ErrPlayerBusy          = NewError(409, "PLAYER_BUSY", "That player is offline or already in a game.")
	ErrYouAreBusy          = NewError(409, "PLAYER_BUSY", "You're already in a game.")
	ErrChallengeExists     = NewError(409, "CHALLENGE_EXISTS", "You already have a pending challenge with this player.")
	ErrNotYourChallenge    = NewError(403, "NOT_YOUR_CHALLENGE", "This challenge isn't yours to answer.")
	ErrNotYourToCancel     = NewError(403, "NOT_YOUR_CHALLENGE", "Only the player who sent this challenge can cancel it.")
	ErrChallengeNotFound   = NewError(404, "CHALLENGE_NOT_FOUND", "That challenge doesn't exist.")
	ErrChallengeClosed     = NewError(409, "CHALLENGE_CLOSED", "This challenge was already answered, cancelled, or expired.")

	ErrGameNotFound = NewError(404, "GAME_NOT_FOUND", "That game doesn't exist.")
	ErrNotAPlayer   = NewError(403, "NOT_A_PLAYER", "You're not a player in this game.")
	ErrStaleState   = NewError(409, "STALE_STATE", "The game changed since your last update. Refreshing the board.")
)

// Validation is a 400 VALIDATION_ERROR. fields lists which inputs were bad so
// the form can highlight them
func Validation(msg string, fields ...string) *AppError {
	return &AppError{Status: 400, Code: "VALIDATION_ERROR", Message: msg, Fields: fields}
}
