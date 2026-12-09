// api/services/stats.go
//
// Wins, losses, history and the leaderboard.

package services

import (
	"context"
	"database/sql"
	"errors"

	"dominoes/api/repo"
)

const historyPageSize = 10

type StatsService struct {
	db *sql.DB
}

// NewStatsService just needs the db
func NewStatsService(db *sql.DB) *StatsService { return &StatsService{db: db} }

// Stats gets one player's stats, or a 404 if that user doesn't exist
func (s *StatsService) Stats(ctx context.Context, user int) (*repo.Stats, error) {
	st, err := repo.GetStats(ctx, s.db, user)
	if errors.Is(err, repo.ErrNotFound) {
		return nil, ErrUserNotFound
	} else {
		return st, err
	}
}

type HistoryPage struct {
	Games      []repo.HistoryRow `json:"games"`
	Page       int               `json:"page"`
	TotalPages int               `json:"totalPages"`
}

// History gets one page of a player's finished games plus the total number of
// pages (always at least 1 so the page numbers look right)
func (s *StatsService) History(ctx context.Context, user, page int) (*HistoryPage, error) {
	if _, err := repo.UserByID(ctx, s.db, user); errors.Is(err, repo.ErrNotFound) {
		return nil, ErrUserNotFound
	} else if err != nil {
		return nil, err
	}
	total, err := repo.CountFinished(ctx, s.db, user)
	if err != nil {
		return nil, err
	} else {
		games, err := repo.History(ctx, s.db, user, historyPageSize, (page-1)*historyPageSize)
		if err != nil {
			return nil, err
		} else {
			pages := (total + historyPageSize - 1) / historyPageSize
			if pages == 0 {
				pages = 1
			}
			return &HistoryPage{Games: games, Page: page, TotalPages: pages}, nil
		}
	}
}

// Leaderboard is the top players, limit is already checked by the handler
func (s *StatsService) Leaderboard(ctx context.Context, limit int) ([]repo.LeaderRow, error) {
	return repo.Leaderboard(ctx, s.db, limit)
}
