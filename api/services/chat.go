// api/services/chat.go
//
// Reads chat history only. Sending chat happens in Node.

package services

import (
	"context"
	"database/sql"

	"dominoes/api/repo"
)

// ChatService is just chat history. sending messages happens over the
// websocket in node, go only reads them
type ChatService struct {
	db *sql.DB
}

// NewChatService just needs the db
func NewChatService(db *sql.DB) *ChatService { return &ChatService{db: db} }

// Lobby gets lobby messages, newest first
func (s *ChatService) Lobby(ctx context.Context, before int64, limit int) ([]repo.ChatMessage, error) {
	return repo.ChatHistory(ctx, s.db, "lobby", 0, before, limit)
}

// Game gets one game's messages, newest first
func (s *ChatService) Game(ctx context.Context, gameID int, before int64, limit int) ([]repo.ChatMessage, error) {
	return repo.ChatHistory(ctx, s.db, "game", gameID, before, limit)
}
