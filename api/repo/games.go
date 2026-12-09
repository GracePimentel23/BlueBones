// api/repo/games.go
//
// Creating games and dealing tiles into them, loading a game and its tiles,
// placing and drawing tiles, updating and finishing games, and the move log.

package repo

import (
	"context"
	"database/sql"
	"strings"
	"time"
)

type Game struct {
	ID                int
	Player1ID         int
	Player2ID         int
	Player1Name       string
	Player2Name       string
	CurrentTurnID     *int
	Status            string
	LeftEnd           *int
	RightEnd          *int
	ConsecutivePasses int
	Version           int
	WinnerID          *int
	EndReason         *string
	WinnerPoints      int
	CreatedAt         time.Time
	EndedAt           *time.Time
}

// GameTile = one game_tiles row plus its pips
type GameTile struct {
	TileID        int
	A, B          int
	Location      string
	OwnerID       *int
	BoneyardOrder *int
	BoardSeq      *int
	BoardSide     *string
	Flipped       bool
}

type Move struct {
	Number int
	UserID int
	Action string
	TileID *int
	Side   *string
}

// GameUpdate is what changes on the games row after each action
type GameUpdate struct {
	CurrentTurnID     *int
	LeftEnd           *int
	RightEnd          *int
	ConsecutivePasses int
}

// ActiveGameFor returns the user's unfinished game id (0 if none)
func ActiveGameFor(ctx context.Context, q DBTX, user int) (int, error) {
	var id int
	err := q.QueryRowContext(ctx, `
		SELECT game_id FROM games
		WHERE status = 'active' AND (player1_id = ? OR player2_id = ?)
		ORDER BY game_id DESC LIMIT 1`, user, user).Scan(&id)
	if err == sql.ErrNoRows {
		return 0, nil
	} else {
		return id, err
	}
}

// InsertGame creates the games row with whoever goes first and returns the id
func InsertGame(ctx context.Context, q DBTX, p1, p2, firstTurn int) (int, error) {
	res, err := q.ExecContext(ctx, `
		INSERT INTO games (player1_id, player2_id, current_turn_id) VALUES (?, ?, ?)`, p1, p2, firstTurn)
	if err != nil {
		return 0, err
	} else {
		id, err := res.LastInsertId()
		return int(id), err
	}
}

// NewGameTile is where a tile starts in a new game
type NewGameTile struct {
	TileID        int
	OwnerID       *int // nil = boneyard
	BoneyardOrder *int
}

// InsertGameTiles inserts all 28 rows in one statement
func InsertGameTiles(ctx context.Context, q DBTX, gameID int, tiles []NewGameTile) error {
	var sb strings.Builder
	sb.WriteString(`INSERT INTO game_tiles (game_id, tile_id, location, owner_id, boneyard_order) VALUES `)
	args := make([]any, 0, len(tiles)*5)
	for i, t := range tiles {
		if i > 0 {
			sb.WriteString(",")
		}
		sb.WriteString("(?, ?, ?, ?, ?)")
		loc := "boneyard"
		if t.OwnerID != nil {
			loc = "hand"
		}
		args = append(args, gameID, t.TileID, loc, t.OwnerID, t.BoneyardOrder)
	}
	_, err := q.ExecContext(ctx, sb.String(), args...)
	return err
}

// GetGame loads a game. lock=true does FOR UPDATE so two moves on the
// same game can't run at the same time
func GetGame(ctx context.Context, q DBTX, id int, lock bool) (*Game, error) {
	query := `
		SELECT g.game_id, g.player1_id, g.player2_id, u1.username, u2.username, g.current_turn_id,
		       g.status, g.left_end, g.right_end, g.consecutive_passes, g.version, g.winner_id,
		       g.end_reason, g.winner_points, g.created_at, g.ended_at
		FROM games g
		JOIN users u1 ON u1.user_id = g.player1_id
		JOIN users u2 ON u2.user_id = g.player2_id
		WHERE g.game_id = ?`
	if lock {
		query += ` FOR UPDATE`
	}
	g := &Game{}
	err := q.QueryRowContext(ctx, query, id).Scan(&g.ID, &g.Player1ID, &g.Player2ID, &g.Player1Name,
		&g.Player2Name, &g.CurrentTurnID, &g.Status, &g.LeftEnd, &g.RightEnd, &g.ConsecutivePasses,
		&g.Version, &g.WinnerID, &g.EndReason, &g.WinnerPoints, &g.CreatedAt, &g.EndedAt)
	if err != nil {
		return nil, notFound(err)
	} else {
		return g, nil
	}
}

// GetGameTiles loads all 28 tiles of a game with their pips and where each
// one is (hand, boneyard or board)
func GetGameTiles(ctx context.Context, q DBTX, gameID int) ([]GameTile, error) {
	rows, err := q.QueryContext(ctx, `
		SELECT gt.tile_id, t.pip_a, t.pip_b, gt.location, gt.owner_id, gt.boneyard_order,
		       gt.board_seq, gt.board_side, gt.flipped
		FROM game_tiles gt JOIN tiles t ON t.tile_id = gt.tile_id
		WHERE gt.game_id = ?`, gameID)
	if err != nil {
		return nil, err
	} else {
		defer rows.Close()
		var out []GameTile
		for rows.Next() {
			var t GameTile
			if err := rows.Scan(&t.TileID, &t.A, &t.B, &t.Location, &t.OwnerID, &t.BoneyardOrder,
				&t.BoardSeq, &t.BoardSide, &t.Flipped); err != nil {
				return nil, err
			} else {
				out = append(out, t)
			}
		}
		return out, rows.Err()
	}
}

// PlaceTile moves a tile onto the board at position seq on the left or right
// end. flipped means its pips are drawn the other way round to match
func PlaceTile(ctx context.Context, q DBTX, gameID, tileID, seq int, side string, flipped bool) error {
	_, err := q.ExecContext(ctx, `
		UPDATE game_tiles
		SET location = 'board', owner_id = NULL, board_seq = ?, board_side = ?, flipped = ?
		WHERE game_id = ? AND tile_id = ?`, seq, side, flipped, gameID, tileID)
	return err
}

// DrawTile moves a tile from the boneyard into a hand. the location check in
// the WHERE means it can never pull a tile out of a hand or off the board
func DrawTile(ctx context.Context, q DBTX, gameID, tileID, owner int) error {
	_, err := q.ExecContext(ctx, `
		UPDATE game_tiles SET location = 'hand', owner_id = ?, boneyard_order = NULL
		WHERE game_id = ? AND tile_id = ? AND location = 'boneyard'`, owner, gameID, tileID)
	return err
}

// UpdateGame saves the turn and  bumps the version
func UpdateGame(ctx context.Context, q DBTX, gameID int, u GameUpdate) error {
	_, err := q.ExecContext(ctx, `
		UPDATE games
		SET current_turn_id = ?, left_end = ?, right_end = ?, consecutive_passes = ?, version = version + 1
		WHERE game_id = ?`, u.CurrentTurnID, u.LeftEnd, u.RightEnd, u.ConsecutivePasses, gameID)
	return err
}

// FinishGame marks the game finished with the winner (nil for a draw), the
// reason and the points, and clears whose turn it is
func FinishGame(ctx context.Context, q DBTX, gameID int, winner *int, reason string, points int) error {
	_, err := q.ExecContext(ctx, `
		UPDATE games
		SET status = 'finished', current_turn_id = NULL, winner_id = ?, end_reason = ?,
		    winner_points = ?, ended_at = UTC_TIMESTAMP()
		WHERE game_id = ?`, winner, reason, points, gameID)
	return err
}

// InsertMove logs a move with the next move number (MAX + 1). that's only
// safe because the games row is locked FOR UPDATE for the whole action, so two
// moves can't grab the same number
func InsertMove(ctx context.Context, q DBTX, gameID, userID int, action string, tileID *int, side *string) error {
	_, err := q.ExecContext(ctx, `
		INSERT INTO moves (game_id, user_id, move_number, action, tile_id, side)
		SELECT ?, ?, COALESCE(MAX(move_number), 0) + 1, ?, ?, ?
		FROM moves WHERE game_id = ?`, gameID, userID, action, tileID, side, gameID)
	return err
}

// LastMove gets the most recent move so the client can animate it
func LastMove(ctx context.Context, q DBTX, gameID int) (*Move, error) {
	m := &Move{}
	err := q.QueryRowContext(ctx, `
		SELECT move_number, user_id, action, tile_id, side FROM moves
		WHERE game_id = ? ORDER BY move_number DESC LIMIT 1`, gameID).
		Scan(&m.Number, &m.UserID, &m.Action, &m.TileID, &m.Side)
	if err != nil {
		return nil, notFound(err)
	} else {
		return m, nil
	}
}
