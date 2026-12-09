// api/repo/challenges.go
//
// Inserting and locking challenges, setting their status, finding pending
// ones, closing other open challenges when a game starts, and expiring old
// ones.

package repo

import (
	"context"
	"time"
)

type Challenge struct {
	ID           int       `json:"id"`
	ChallengerID int       `json:"challengerId"`
	OpponentID   int       `json:"opponentId"`
	Status       string    `json:"status"`
	GameID       *int      `json:"gameId,omitempty"`
	ExpiresAt    time.Time `json:"expiresAt"`

	// only filled in by the list query (for display)
	ChallengerName string `json:"challengerName,omitempty"`
	OpponentName   string `json:"opponentName,omitempty"`
}

const challengeCols = `c.challenge_id, c.challenger_id, c.opponent_id, c.status, c.game_id, c.expires_at,
	uc.username, uo.username`

const challengeFrom = `FROM challenges c
	JOIN users uc ON uc.user_id = c.challenger_id
	JOIN users uo ON uo.user_id = c.opponent_id`

// scanChallenge reads one row in challengeCols order. works for a single
// QueryRow or for each row of a list
func scanChallenge(sc interface{ Scan(...any) error }) (*Challenge, error) {
	c := &Challenge{}
	err := sc.Scan(&c.ID, &c.ChallengerID, &c.OpponentID, &c.Status, &c.GameID, &c.ExpiresAt,
		&c.ChallengerName, &c.OpponentName)
	return c, err
}

// InsertChallenge saves a new pending challenge and returns its id
func InsertChallenge(ctx context.Context, q DBTX, from, to int, expires time.Time) (int, error) {
	res, err := q.ExecContext(ctx, `
		INSERT INTO challenges (challenger_id, opponent_id, expires_at) VALUES (?, ?, ?)`,
		from, to, expires)
	if err != nil {
		return 0, err
	} else {
		id, err := res.LastInsertId()
		return int(id), err
	}
}

// LockChallenge loads one challenge with FOR UPDATE, so accept, decline,
// cancel and expire can't all change it at the same time
func LockChallenge(ctx context.Context, q DBTX, id int) (*Challenge, error) {
	c, err := scanChallenge(q.QueryRowContext(ctx,
		`SELECT `+challengeCols+` `+challengeFrom+` WHERE c.challenge_id = ? FOR UPDATE`, id))
	if err != nil {
		return nil, notFound(err)
	} else {
		return c, nil
	}
}

// SetChallengeStatus changes the status (accepted, declined, cancelled,
// expired). gameID is only set when it was accepted
func SetChallengeStatus(ctx context.Context, q DBTX, id int, status string, gameID *int) error {
	_, err := q.ExecContext(ctx,
		`UPDATE challenges SET status = ?, game_id = ? WHERE challenge_id = ?`, status, gameID, id)
	return err
}

// PendingBetween checks if either player already challenged the other
func PendingBetween(ctx context.Context, q DBTX, a, b int) (bool, error) {
	var n int
	err := q.QueryRowContext(ctx, `
		SELECT COUNT(*) FROM challenges
		WHERE status = 'pending' AND expires_at > UTC_TIMESTAMP()
		  AND ((challenger_id = ? AND opponent_id = ?) OR (challenger_id = ? AND opponent_id = ?))`,
		a, b, b, a).Scan(&n)
	return n > 0, err
}

// PendingFor gets open challenges sent to or from this user
func PendingFor(ctx context.Context, q DBTX, user int) ([]*Challenge, error) {
	return listChallenges(ctx, q, `
		SELECT `+challengeCols+` `+challengeFrom+`
		WHERE c.status = 'pending' AND c.expires_at > UTC_TIMESTAMP()
		  AND (c.challenger_id = ? OR c.opponent_id = ?)
		ORDER BY c.created_at`, user, user)
}

// CloseOpenChallenges closes any other pending challenges for these players
// and returns them so we can notify both sides
func CloseOpenChallenges(ctx context.Context, q DBTX, a, b int, status string) ([]*Challenge, error) {
	list, err := listChallenges(ctx, q, `
		SELECT `+challengeCols+` `+challengeFrom+`
		WHERE c.status = 'pending'
		  AND (c.challenger_id IN (?, ?) OR c.opponent_id IN (?, ?))
		FOR UPDATE`, a, b, a, b)
	if err != nil {
		return nil, err
	} else {
		for _, c := range list {
			if err := SetChallengeStatus(ctx, q, c.ID, status, nil); err != nil {
				return nil, err
			} else {
				c.Status = status
			}
		}
		return list, nil
	}
}

// ExpireStale marks old pending challenges as expired. SKIP LOCKED means if
// someone is answering one right now we don't sit and wait on their lock, we
// just catch it on the next tick if it's still pending
func ExpireStale(ctx context.Context, q DBTX) ([]*Challenge, error) {
	list, err := listChallenges(ctx, q, `
		SELECT `+challengeCols+` `+challengeFrom+`
		WHERE c.status = 'pending' AND c.expires_at <= UTC_TIMESTAMP()
		FOR UPDATE SKIP LOCKED`)
	if err != nil {
		return nil, err
	} else {
		for _, c := range list {
			if err := SetChallengeStatus(ctx, q, c.ID, "expired", nil); err != nil {
				return nil, err
			} else {
				c.Status = "expired"
			}
		}
		return list, nil
	}
}

// listChallenges runs a challenge query and scans every row. returns an empty
// list (not nil) so the json is [] instead of null
func listChallenges(ctx context.Context, q DBTX, query string, args ...any) ([]*Challenge, error) {
	rows, err := q.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	} else {
		defer rows.Close()
		out := []*Challenge{}
		for rows.Next() {
			c, err := scanChallenge(rows)
			if err != nil {
				return nil, err
			} else {
				out = append(out, c)
			}
		}
		return out, rows.Err()
	}
}
