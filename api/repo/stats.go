// api/repo/stats.go
//
// Records wins, losses and draws in the same transaction that ends the game,
// plus history and the leaderboard.

package repo

import (
	"context"
	"time"
)

type Stats struct {
	GamesPlayed   int     `json:"gamesPlayed"`
	Wins          int     `json:"wins"`
	Losses        int     `json:"losses"`
	Draws         int     `json:"draws"`
	WinRate       float64 `json:"winRate"`
	TotalPoints   int     `json:"totalPoints"`
	CurrentStreak int     `json:"currentStreak"`
	BestStreak    int     `json:"bestStreak"`
}

type HistoryRow struct {
	GameID    int       `json:"gameId"`
	Opponent  string    `json:"opponent"`
	Result    string    `json:"result"` // win | loss | draw
	Points    int       `json:"points"`
	EndReason string    `json:"endReason"`
	EndedAt   time.Time `json:"endedAt"`
}

type LeaderRow struct {
	Username    string  `json:"username"`
	Wins        int     `json:"wins"`
	GamesPlayed int     `json:"gamesPlayed"`
	WinRate     float64 `json:"winRate"`
	TotalPoints int     `json:"totalPoints"`
}

// GetStats loads one player's stats row and works out the win rate
// (wins / games played, 2 decimals)
func GetStats(ctx context.Context, q DBTX, user int) (*Stats, error) {
	s := &Stats{}
	err := q.QueryRowContext(ctx, `
		SELECT games_played, wins, losses, draws, total_points, current_streak, best_streak
		FROM player_stats WHERE user_id = ?`, user).
		Scan(&s.GamesPlayed, &s.Wins, &s.Losses, &s.Draws, &s.TotalPoints, &s.CurrentStreak, &s.BestStreak)
	if err != nil {
		return nil, notFound(err)
	} else {
		if s.GamesPlayed > 0 {
			s.WinRate = round2(float64(s.Wins) / float64(s.GamesPlayed))
		}
		return s, nil
	}
}

// RecordWin/Loss/Draw run in the same transaction that ends the game so
// stats always match the games table
func RecordWin(ctx context.Context, q DBTX, user, points int) error {
	_, err := q.ExecContext(ctx, `
		UPDATE player_stats
		SET games_played = games_played + 1, wins = wins + 1, total_points = total_points + ?,
		    current_streak = current_streak + 1,
		    best_streak = GREATEST(best_streak, current_streak)
		WHERE user_id = ?`, points, user)
	return err
}

// RecordLoss adds a loss and resets the win streak
func RecordLoss(ctx context.Context, q DBTX, user int) error {
	_, err := q.ExecContext(ctx, `
		UPDATE player_stats SET games_played = games_played + 1, losses = losses + 1, current_streak = 0
		WHERE user_id = ?`, user)
	return err
}

// RecordDraw adds a draw. a draw also ends the win streak
func RecordDraw(ctx context.Context, q DBTX, user int) error {
	_, err := q.ExecContext(ctx, `
		UPDATE player_stats SET games_played = games_played + 1, draws = draws + 1, current_streak = 0
		WHERE user_id = ?`, user)
	return err
}

// CountFinished counts a player's finished games, used to work out how many
// history pages there are
func CountFinished(ctx context.Context, q DBTX, user int) (int, error) {
	var n int
	err := q.QueryRowContext(ctx, `
		SELECT COUNT(*) FROM games
		WHERE status = 'finished' AND (player1_id = ? OR player2_id = ?)`, user, user).Scan(&n)
	return n, err
}

// History gets one page of a player's finished games, newest first, with the
// opponent's name and win/loss/draw worked out from that player's side
func History(ctx context.Context, q DBTX, user, limit, offset int) ([]HistoryRow, error) {
	rows, err := q.QueryContext(ctx, `
		SELECT g.game_id,
		       CASE WHEN g.player1_id = ? THEN u2.username ELSE u1.username END,
		       CASE WHEN g.winner_id IS NULL THEN 'draw'
		            WHEN g.winner_id = ? THEN 'win' ELSE 'loss' END,
		       g.winner_points, g.end_reason, g.ended_at
		FROM games g
		JOIN users u1 ON u1.user_id = g.player1_id
		JOIN users u2 ON u2.user_id = g.player2_id
		WHERE g.status = 'finished' AND (g.player1_id = ? OR g.player2_id = ?)
		ORDER BY g.ended_at DESC, g.game_id DESC
		LIMIT ? OFFSET ?`, user, user, user, user, limit, offset)
	if err != nil {
		return nil, err
	} else {
		defer rows.Close()
		out := []HistoryRow{}
		for rows.Next() {
			var h HistoryRow
			if err := rows.Scan(&h.GameID, &h.Opponent, &h.Result, &h.Points, &h.EndReason, &h.EndedAt); err != nil {
				return nil, err
			} else {
				out = append(out, h)
			}
		}
		return out, rows.Err()
	}
}

// Leaderboard gets the top players by wins, then points, then name (so ties
// always come out in the same order). players with 0 games are left out
func Leaderboard(ctx context.Context, q DBTX, limit int) ([]LeaderRow, error) {
	rows, err := q.QueryContext(ctx, `
		SELECT u.username, s.wins, s.games_played, s.total_points
		FROM player_stats s JOIN users u ON u.user_id = s.user_id
		WHERE s.games_played > 0
		ORDER BY s.wins DESC, s.total_points DESC, u.username
		LIMIT ?`, limit)
	if err != nil {
		return nil, err
	} else {
		defer rows.Close()
		out := []LeaderRow{}
		for rows.Next() {
			var r LeaderRow
			if err := rows.Scan(&r.Username, &r.Wins, &r.GamesPlayed, &r.TotalPoints); err != nil {
				return nil, err
			} else {
				if r.GamesPlayed > 0 {
					r.WinRate = round2(float64(r.Wins) / float64(r.GamesPlayed))
				}
				out = append(out, r)
			}
		}
		return out, rows.Err()
	}
}

// round2 rounds to 2 decimal places (0.6667 -> 0.67)
func round2(f float64) float64 { return float64(int(f*100+0.5)) / 100 }
