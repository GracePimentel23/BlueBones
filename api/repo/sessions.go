// api/repo/sessions.go
//
// Sessions (create, validate, extend, delete) and registration tokens
// (insert, LockRegToken with FOR UPDATE, mark as used).

package repo

import (
	"context"
	"time"
)

type Session struct {
	IDHash    string
	UserID    int
	Username  string
	CSRFToken string
	ExpiresAt time.Time
}

type RegToken struct {
	ID        int
	IP        string
	UserAgent string
	ExpiresAt time.Time
	Used      bool
}

// CreateSession saves a new session. idHash is the sha-256 of the cookie,
// never the cookie itself
func CreateSession(ctx context.Context, q DBTX, idHash string, userID int, csrf, ip, ua string, expires time.Time) error {
	_, err := q.ExecContext(ctx, `
		INSERT INTO sessions (session_id, user_id, csrf_token, ip_address, user_agent, expires_at)
		VALUES (?, ?, ?, ?, ?, ?)`, idHash, userID, csrf, ip, ua, expires)
	return err
}

// ValidSession returns the session + user if it exists and isn't expired
func ValidSession(ctx context.Context, q DBTX, idHash string) (*Session, error) {
	s := &Session{IDHash: idHash}
	err := q.QueryRowContext(ctx, `
		SELECT s.user_id, u.username, s.csrf_token, s.expires_at
		FROM sessions s JOIN users u ON u.user_id = s.user_id
		WHERE s.session_id = ? AND s.expires_at > UTC_TIMESTAMP()`, idHash).
		Scan(&s.UserID, &s.Username, &s.CSRFToken, &s.ExpiresAt)
	if err != nil {
		return nil, notFound(err)
	} else {
		return s, nil
	}
}

// TouchSession pushes the expiry forward (sliding expiry)
func TouchSession(ctx context.Context, q DBTX, idHash string, expires time.Time) error {
	_, err := q.ExecContext(ctx, `UPDATE sessions SET expires_at = ? WHERE session_id = ?`, expires, idHash)
	return err
}

// DeleteSession removes the session, used for logout
func DeleteSession(ctx context.Context, q DBTX, idHash string) error {
	_, err := q.ExecContext(ctx, `DELETE FROM sessions WHERE session_id = ?`, idHash)
	return err
}

// DeleteExpired clears out expired sessions, and registration tokens that
// expired more than a day ago
func DeleteExpired(ctx context.Context, q DBTX) error {
	if _, err := q.ExecContext(ctx, `DELETE FROM sessions WHERE expires_at <= UTC_TIMESTAMP()`); err != nil {
		return err
	} else {
		_, err := q.ExecContext(ctx,
			`DELETE FROM registration_tokens WHERE expires_at <= UTC_TIMESTAMP() - INTERVAL 1 DAY`)
		return err
	}
}

// InsertRegToken saves a new registration token with the IP, user agent and
// expiry it was issued for
func InsertRegToken(ctx context.Context, q DBTX, token, ip, ua string, expires time.Time) error {
	_, err := q.ExecContext(ctx, `
		INSERT INTO registration_tokens (token, ip_address, user_agent, expires_at)
		VALUES (?, ?, ?, ?)`, token, ip, ua, expires)
	return err
}

// LockRegToken locks the token row so it can only be used once
func LockRegToken(ctx context.Context, q DBTX, token string) (*RegToken, error) {
	t := &RegToken{}
	var usedAt *time.Time
	err := q.QueryRowContext(ctx, `
		SELECT token_id, ip_address, user_agent, expires_at, used_at
		FROM registration_tokens WHERE token = ? FOR UPDATE`, token).
		Scan(&t.ID, &t.IP, &t.UserAgent, &t.ExpiresAt, &usedAt)
	if err != nil {
		return nil, notFound(err)
	} else {
		t.Used = usedAt != nil
		return t, nil
	}
}

// MarkRegTokenUsed sets used_at so the token can't be used again
func MarkRegTokenUsed(ctx context.Context, q DBTX, id int) error {
	_, err := q.ExecContext(ctx,
		`UPDATE registration_tokens SET used_at = UTC_TIMESTAMP() WHERE token_id = ?`, id)
	return err
}
