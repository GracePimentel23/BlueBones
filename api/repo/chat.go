// api/repo/chat.go
//
// Chat history in pages, newest first. Game ID 0 means the lobby.

package repo

import (
	"context"
	"time"
)

type ChatMessage struct {
	ID       int64     `json:"id"`
	Username string    `json:"username"`
	Body     string    `json:"body"`
	SentAt   time.Time `json:"sentAt"`
}

// ChatHistory gets messages for a room, newest first. gameID 0 = lobby.
// before is a message id for paging back, 0 = start from the newest
func ChatHistory(ctx context.Context, q DBTX, roomType string, gameID int, before int64, limit int) ([]ChatMessage, error) {
	query := `
		SELECT m.message_id, u.username, m.body, m.created_at
		FROM chat_messages m JOIN users u ON u.user_id = m.user_id
		WHERE m.room_type = ?`
	args := []any{roomType}
	if roomType == "game" {
		query += ` AND m.game_id = ?`
		args = append(args, gameID)
	} else {
		query += ` AND m.game_id IS NULL`
	}
	if before > 0 {
		query += ` AND m.message_id < ?`
		args = append(args, before)
	}
	query += ` ORDER BY m.message_id DESC LIMIT ?`
	args = append(args, limit)

	rows, err := q.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	} else {
		defer rows.Close()
		out := []ChatMessage{}
		for rows.Next() {
			var m ChatMessage
			if err := rows.Scan(&m.ID, &m.Username, &m.Body, &m.SentAt); err != nil {
				return nil, err
			} else {
				out = append(out, m)
			}
		}
		return out, rows.Err()
	}
}
