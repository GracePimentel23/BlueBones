// api/repo/users.go
//
// Creating and looking up users, and LockUsers, which locks both players'
// rows, always lowest ID first so two transactions can't deadlock. Also
// lists players for the lobby.

package repo

import (
	"context"
)

type User struct {
	ID           int
	Username     string
	PasswordHash string
	IsOnline     bool
}

type LobbyPlayer struct {
	ID       int    `json:"id"`
	Username string `json:"username"`
	Status   string `json:"status"` // available | in_game
}

// CreateUser saves the new user and their empty stats row. a taken username
// comes back as ErrDuplicate (the UNIQUE key catches it, even if two people
// sign up with the same name at once)
func CreateUser(ctx context.Context, q DBTX, username, hash string) (int, error) {
	res, err := q.ExecContext(ctx,
		`INSERT INTO users (username, password_hash) VALUES (?, ?)`, username, hash)
	if isDuplicate(err) {
		return 0, ErrDuplicate
	} else if err != nil {
		return 0, err
	} else {
		id, err := res.LastInsertId()
		if err != nil {
			return 0, err
		} else {
			_, err = q.ExecContext(ctx, `INSERT INTO player_stats (user_id) VALUES (?)`, id)
			return int(id), err
		}
	}
}

// UserByUsername loads a user for login, including the bcrypt hash
func UserByUsername(ctx context.Context, q DBTX, username string) (*User, error) {
	u := &User{}
	err := q.QueryRowContext(ctx,
		`SELECT user_id, username, password_hash, is_online FROM users WHERE username = ?`, username).
		Scan(&u.ID, &u.Username, &u.PasswordHash, &u.IsOnline)
	if err != nil {
		return nil, notFound(err)
	} else {
		return u, nil
	}
}

// UserByID loads a user by id
func UserByID(ctx context.Context, q DBTX, id int) (*User, error) {
	u := &User{}
	err := q.QueryRowContext(ctx,
		`SELECT user_id, username, password_hash, is_online FROM users WHERE user_id = ?`, id).
		Scan(&u.ID, &u.Username, &u.PasswordHash, &u.IsOnline)
	if err != nil {
		return nil, notFound(err)
	} else {
		return u, nil
	}
}

// LockUsers locks both player rows, always lowest id first so two
// transactions can't deadlock each other
func LockUsers(ctx context.Context, q DBTX, a, b int) error {
	if a > b {
		a, b = b, a
	}
	rows, err := q.QueryContext(ctx,
		`SELECT user_id FROM users WHERE user_id IN (?, ?) ORDER BY user_id FOR UPDATE`, a, b)
	if err != nil {
		return err
	} else {
		return rows.Close()
	}
}

// LobbyPlayers lists everyone who is online, marked available or in_game
func LobbyPlayers(ctx context.Context, q DBTX) ([]LobbyPlayer, error) {
	rows, err := q.QueryContext(ctx, `
		SELECT u.user_id, u.username,
		       EXISTS (SELECT 1 FROM games g
		               WHERE g.status = 'active'
		                 AND (g.player1_id = u.user_id OR g.player2_id = u.user_id)) AS in_game
		FROM users u
		WHERE u.is_online = TRUE
		ORDER BY u.username`)
	if err != nil {
		return nil, err
	} else {
		defer rows.Close()
		players := []LobbyPlayer{}
		for rows.Next() {
			var p LobbyPlayer
			var inGame bool
			if err := rows.Scan(&p.ID, &p.Username, &inGame); err != nil {
				return nil, err
			} else {
				p.Status = "available"
				if inGame {
					p.Status = "in_game"
				}
				players = append(players, p)
			}
		}
		return players, rows.Err()
	}
}
