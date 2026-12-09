// api/services/auth.go
//
// The core security code. IssueRegToken, then Register with its 5 checks
// (exists, unused, not expired, same IP and browser, burned on failure).
// Login uses bcrypt, a login limiter (5 failures per username or 20 per IP
// in 5 minutes) and a dummyHash so a wrong username takes as long as a wrong
// password. Authenticate checks a session and slides its expiry forward 2
// hours. CleanupLoop deletes expired sessions and tokens.

package services

import (
	"context"
	"database/sql"
	"errors"
	"strconv"
	"sync"
	"time"

	"golang.org/x/crypto/bcrypt"

	"dominoes/api/config"
	"dominoes/api/repo"
)

const bcryptCost = 12

// dummyHash gets checked when the username doesn't exist so a bad login takes
// the same time either way (cant guess usernames from timing)
var dummyHash, _ = bcrypt.GenerateFromPassword([]byte("not-a-real-password"), bcryptCost)

type AuthService struct {
	db      *sql.DB
	cfg     *config.Config
	limiter *loginLimiter
}

// NewAuthService sets up auth with its own login limiter (5 fails per
// username, 20 per ip, in a 5 minute window by default)
func NewAuthService(db *sql.DB, cfg *config.Config) *AuthService {
	return &AuthService{db: db, cfg: cfg, limiter: newLoginLimiter(cfg.LoginMaxFails, cfg.LoginFailWindow)}
}

// Client is info about the browser making the request
type Client struct {
	IP        string
	UserAgent string
}

type PublicUser struct {
	ID       int    `json:"id"`
	Username string `json:"username"`
}

// NewSession is what you get back after login/register: the raw cookie
// value (we never store this) and the user
type NewSession struct {
	Cookie       string
	User         PublicUser
	ActiveGameID *int
}

// IssueRegToken makes the one time nonce that goes in the register page.
// the token is an HMAC of a random nonce + the client's ip, browser and time.
// the row saves the same info so we can check it against the headers on submit
func (s *AuthService) IssueRegToken(ctx context.Context, c Client) (string, error) {
	now := time.Now().UTC()
	token := hmacHex(s.cfg.TokenSecret, RandomHex(16), c.IP, c.UserAgent, strconv.FormatInt(now.UnixNano(), 10))
	err := repo.InsertRegToken(ctx, s.db, token, c.IP, c.UserAgent, now.Add(s.cfg.RegTokenTTL))
	return token, err
}

type RegisterInput struct {
	Username        string `json:"username"`
	Password        string `json:"password"`
	ConfirmPassword string `json:"confirmPassword"`
	RegToken        string `json:"regToken"`
}

// Register makes a new account. the reg token is checked inside one
// transaction with the row locked: it has to exist, not be used, not be
// expired, and match this ip + browser. then the user, their stats row and
// their first session all get created together
func (s *AuthService) Register(ctx context.Context, in RegisterInput, c Client) (*NewSession, error) {
	if !ValidHexToken(in.RegToken) {
		return nil, ErrInvalidToken
	} else {
		var bad []string
		if !ValidUsername(in.Username) {
			bad = append(bad, "username")
		}
		if !ValidPassword(in.Password) {
			bad = append(bad, "password")
		}
		if in.Password != in.ConfirmPassword {
			bad = append(bad, "confirmPassword")
		}

		// hash first, before the transaction, since bcrypt is slow on purpose
		var hash []byte
		if len(bad) == 0 {
			var err error
			if hash, err = bcrypt.GenerateFromPassword([]byte(in.Password), bcryptCost); err != nil {
				return nil, err
			}
		}

		var sess *NewSession
		err := repo.InTx(ctx, s.db, func(tx *sql.Tx) error {
			tok, err := repo.LockRegToken(ctx, tx, in.RegToken)
			if errors.Is(err, repo.ErrNotFound) {
				return ErrInvalidToken
			} else if err != nil {
				return err
			} else if tok.Used {
				return ErrInvalidToken
			} else if time.Now().UTC().After(tok.ExpiresAt) {
				return ErrTokenExpired
			} else if !SafeEqual(tok.IP, c.IP) || !SafeEqual(tok.UserAgent, c.UserAgent) {
				return ErrTokenMismatch
			} else {
				// form errors don't burn the token so they can fix it and resubmit
				if len(bad) > 0 {
					return Validation("Some fields are missing or invalid.", bad...)
				} else {
					id, err := repo.CreateUser(ctx, tx, in.Username, string(hash))
					if errors.Is(err, repo.ErrDuplicate) {
						return ErrUsernameTaken
					} else if err != nil {
						return err
					} else if err := repo.MarkRegTokenUsed(ctx, tx, tok.ID); err != nil {
						return err
					} else {
						sess, err = s.startSession(ctx, tx, PublicUser{ID: id, Username: in.Username}, c)
						return err
					}
				}
			}
		})
		// if the token fails the security checks we burn it so it can't be retried
		if errors.Is(err, ErrTokenExpired) || errors.Is(err, ErrTokenMismatch) {
			s.burnToken(ctx, in.RegToken)
		}
		return sess, err
	}
}

// burnToken marks a token used after it failed a security check (expired or
// from a different browser/network) so it can't be tried again
func (s *AuthService) burnToken(ctx context.Context, token string) {
	_ = repo.InTx(ctx, s.db, func(tx *sql.Tx) error {
		tok, err := repo.LockRegToken(ctx, tx, token)
		if err != nil {
			return err
		} else {
			return repo.MarkRegTokenUsed(ctx, tx, tok.ID)
		}
	})
}

// Login checks the username and password. a blocked user/ip gets 429, and
// a wrong username or wrong password both give the same error so you can't
// tell which one was wrong
func (s *AuthService) Login(ctx context.Context, username, password string, c Client) (*NewSession, error) {
	if username == "" || password == "" || len(username) > 20 || len(password) > maxPassword {
		return nil, Validation("Enter a username and password.")
	} else if s.limiter.blocked(c.IP, username) {
		return nil, ErrTooManyAttempts
	} else {
		u, err := repo.UserByUsername(ctx, s.db, username)
		if err != nil && !errors.Is(err, repo.ErrNotFound) {
			return nil, err
		} else {
			hash := dummyHash
			if u != nil {
				hash = []byte(u.PasswordHash)
			}
			// u == nil gets checked after bcrypt on purpose. bailing early for unknown
			// users would make those logins way faster and give the username away
			if bcrypt.CompareHashAndPassword(hash, []byte(password)) != nil || u == nil {
				s.limiter.fail(c.IP, username)
				return nil, ErrInvalidCredentials
			} else {
				// only the username count gets cleared. the ip count stays so someone
				// spraying lots of accounts can't reset it with one login of their own
				s.limiter.reset(username)

				sess, err := s.startSession(ctx, s.db, PublicUser{ID: u.ID, Username: u.Username}, c)
				if err != nil {
					return nil, err
				} else {
					if gid, err := repo.ActiveGameFor(ctx, s.db, u.ID); err == nil && gid > 0 {
						sess.ActiveGameID = &gid
					}
					return sess, nil
				}
			}
		}
	}
}

// startSession makes a new random session id. the browser gets the raw value,
// the db only gets the hash, so a leaked sessions table can't be used to log in.
// each session also gets its own csrf token
func (s *AuthService) startSession(ctx context.Context, q repo.DBTX, u PublicUser, c Client) (*NewSession, error) {
	raw := RandomHex(32)
	err := repo.CreateSession(ctx, q, HashToken(raw), u.ID, RandomHex(32), c.IP, c.UserAgent,
		time.Now().UTC().Add(s.cfg.SessionTTL))
	if err != nil {
		return nil, err
	} else {
		return &NewSession{Cookie: raw, User: u}, nil
	}
}

// Session is the logged in user, stored on each request's context
type Session struct {
	IDHash    string
	UserID    int
	Username  string
	CSRFToken string
}

// Authenticate checks the session cookie and pushes the expiry forward
func (s *AuthService) Authenticate(ctx context.Context, cookie string) (*Session, error) {
	if !ValidHexToken(cookie) {
		return nil, ErrNotAuthenticated
	} else {
		hash := HashToken(cookie)
		rs, err := repo.ValidSession(ctx, s.db, hash)
		if errors.Is(err, repo.ErrNotFound) {
			return nil, ErrNotAuthenticated
		} else if err != nil {
			return nil, err
		} else {
			// only update the db if it moved more than a minute
			next := time.Now().UTC().Add(s.cfg.SessionTTL)
			if next.Sub(rs.ExpiresAt) > time.Minute {
				_ = repo.TouchSession(ctx, s.db, hash, next)
			}
			return &Session{IDHash: hash, UserID: rs.UserID, Username: rs.Username, CSRFToken: rs.CSRFToken}, nil
		}
	}
}

// Logout deletes the session, so that cookie stops working right away
func (s *AuthService) Logout(ctx context.Context, sess *Session) error {
	return repo.DeleteSession(ctx, s.db, sess.IDHash)
}

// ActiveGame returns the user's unfinished game id, or nil if they're not in one
func (s *AuthService) ActiveGame(ctx context.Context, user int) (*int, error) {
	gid, err := repo.ActiveGameFor(ctx, s.db, user)
	if err != nil || gid == 0 {
		return nil, err
	} else {
		return &gid, nil
	}
}

// CleanupLoop deletes expired sessions and old register tokens
func (s *AuthService) CleanupLoop(ctx context.Context) {
	t := time.NewTicker(10 * time.Minute)
	defer t.Stop()
	for {
		_ = repo.DeleteExpired(ctx, s.db)
		s.limiter.prune()
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// loginLimiter counts failed logins per username and per ip in a sliding
// window. it's just in memory, which is fine since there's only one api server
type loginLimiter struct {
	mu     sync.Mutex
	max    int
	window time.Duration
	fails  map[string][]time.Time
}

// newLoginLimiter makes an empty limiter. max is per username, ip gets 4x that
func newLoginLimiter(max int, window time.Duration) *loginLimiter {
	return &loginLimiter{max: max, window: window, fails: map[string][]time.Time{}}
}

// recent drops failures older than the window and returns what's left for
// that key. caller has to hold the lock
func (l *loginLimiter) recent(key string, now time.Time) []time.Time {
	var keep []time.Time
	for _, t := range l.fails[key] {
		if now.Sub(t) < l.window {
			keep = append(keep, t)
		}
	}
	if keep == nil {
		delete(l.fails, key)
	} else {
		l.fails[key] = keep
	}
	return keep
}

// blocked is true if this username or this ip has too many recent failures
func (l *loginLimiter) blocked(ip, user string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := time.Now()
	// ip limit is higher so people on the same wifi don't get locked out
	return len(l.recent("u:"+user, now)) >= l.max || len(l.recent("ip:"+ip, now)) >= l.max*4
}

// fail records a failed login against both the username and the ip
func (l *loginLimiter) fail(ip, user string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := time.Now()
	l.fails["u:"+user] = append(l.fails["u:"+user], now)
	l.fails["ip:"+ip] = append(l.fails["ip:"+ip], now)
}

// reset clears the username's failures after a good login
func (l *loginLimiter) reset(user string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.fails, "u:"+user)
}

// prune cleans out old entries so the map doesn't keep growing. runs from
// CleanupLoop
func (l *loginLimiter) prune() {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := time.Now()
	for k := range l.fails {
		l.recent(k, now)
	}
}
