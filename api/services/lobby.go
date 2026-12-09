// api/services/lobby.go
//
// Who's online, and creating and answering challenges. Accepting one creates
// the game and deals the tiles in one transaction. ExpireLoop times out old
// challenges.

package services

import (
	"context"
	"database/sql"
	"errors"
	"log"
	"time"

	"dominoes/api/config"
	"dominoes/api/repo"
	"dominoes/api/rules"
)

// LobbyService handles who's online and challenges
type LobbyService struct {
	db     *sql.DB
	cfg    *config.Config
	notify *Notifier
}

// NewLobbyService needs the db, the config (for the challenge timeout) and
// the notifier
func NewLobbyService(db *sql.DB, cfg *config.Config, n *Notifier) *LobbyService {
	return &LobbyService{db: db, cfg: cfg, notify: n}
}

// Players is everyone online, with available / in_game status
func (s *LobbyService) Players(ctx context.Context) ([]repo.LobbyPlayer, error) {
	return repo.LobbyPlayers(ctx, s.db)
}

type ChallengeView struct {
	ID        int        `json:"id"`
	From      PublicUser `json:"from"`
	To        PublicUser `json:"to"`
	Status    string     `json:"status"`
	GameID    *int       `json:"gameId,omitempty"`
	ExpiresAt time.Time  `json:"expiresAt"`
}

// viewOf turns a challenge row into the json the client gets, with both
// players' names
func viewOf(c *repo.Challenge) ChallengeView {
	return ChallengeView{
		ID:        c.ID,
		From:      PublicUser{ID: c.ChallengerID, Username: c.ChallengerName},
		To:        PublicUser{ID: c.OpponentID, Username: c.OpponentName},
		Status:    c.Status,
		GameID:    c.GameID,
		ExpiresAt: c.ExpiresAt,
	}
}

// Pending returns open challenges to and from the user so if they reload
// the lobby the dialogs come back
func (s *LobbyService) Pending(ctx context.Context, user int) (incoming, outgoing []ChallengeView, err error) {
	list, err := repo.PendingFor(ctx, s.db, user)
	if err != nil {
		return nil, nil, err
	} else {
		incoming, outgoing = []ChallengeView{}, []ChallengeView{}
		for _, c := range list {
			if c.OpponentID == user {
				incoming = append(incoming, viewOf(c))
			} else {
				outgoing = append(outgoing, viewOf(c))
			}
		}
		return incoming, outgoing, nil
	}
}

// Challenge sends a challenge to opponentID. both user rows get locked first,
// then it checks: not myself, opponent exists and is online, neither of us is
// in a game, and there isn't already a pending one between us. the opponent
// gets a live "challenge:received" event after it commits
func (s *LobbyService) Challenge(ctx context.Context, me *Session, opponentID int) (*ChallengeView, error) {
	if opponentID == me.UserID {
		return nil, ErrCannotChallengeSelf
	} else {
		var view ChallengeView
		err := repo.InTx(ctx, s.db, func(tx *sql.Tx) error {
			opp, err := repo.UserByID(ctx, tx, opponentID)
			if errors.Is(err, repo.ErrNotFound) {
				return ErrUserNotFound
			} else if err != nil {
				return err
			} else if err := repo.LockUsers(ctx, tx, me.UserID, opponentID); err != nil {
				return err
			} else {
				// busy checks happen after the lock. checking first would let two requests
				// at the same time both see "not busy" and slip through
				if g, err := repo.ActiveGameFor(ctx, tx, me.UserID); err != nil {
					return err
				} else if g > 0 {
					return ErrYouAreBusy
				}
				if g, err := repo.ActiveGameFor(ctx, tx, opponentID); err != nil {
					return err
				} else if g > 0 || !opp.IsOnline {
					return ErrPlayerBusy
				}
				if exists, err := repo.PendingBetween(ctx, tx, me.UserID, opponentID); err != nil {
					return err
				} else if exists {
					return ErrChallengeExists
				}
				expires := time.Now().UTC().Add(s.cfg.ChallengeTTL).Truncate(time.Second)
				id, err := repo.InsertChallenge(ctx, tx, me.UserID, opponentID, expires)
				if err != nil {
					return err
				} else {
					view = ChallengeView{
						ID: id, Status: "pending", ExpiresAt: expires,
						From: PublicUser{ID: me.UserID, Username: me.Username},
						To:   PublicUser{ID: opp.ID, Username: opp.Username},
					}
					return nil
				}
			}
		})
		if err != nil {
			return nil, err
		} else {
			s.notify.Send([]int{opponentID}, "challenge:received", map[string]any{
				"challengeId": view.ID, "from": view.From, "expiresAt": view.ExpiresAt,
			})
			return &view, nil
		}
	}
}

// Answer accepts or declines a challenge. accepting makes the game, deals,
// and sets the first turn all in one transaction
func (s *LobbyService) Answer(ctx context.Context, me *Session, challengeID int, accept bool) (*ChallengeView, error) {
	var (
		view   ChallengeView
		closed []*repo.Challenge
	)
	err := repo.InTx(ctx, s.db, func(tx *sql.Tx) error {
		c, err := repo.LockChallenge(ctx, tx, challengeID)
		if errors.Is(err, repo.ErrNotFound) {
			return ErrChallengeNotFound
		} else if err != nil {
			return err
		} else if c.OpponentID != me.UserID {
			return ErrNotYourChallenge
		} else if c.Status != "pending" || !time.Now().UTC().Before(c.ExpiresAt) {
			return ErrChallengeClosed
		} else if !accept {
			c.Status = "declined"
			view = viewOf(c)
			return repo.SetChallengeStatus(ctx, tx, c.ID, "declined", nil)
		} else {
			// check again, a lot can change while a challenge sits there. either
			// player might have started another game, or the challenger left
			if err := repo.LockUsers(ctx, tx, c.ChallengerID, c.OpponentID); err != nil {
				return err
			} else {
				for _, uid := range []int{c.ChallengerID, c.OpponentID} {
					if g, err := repo.ActiveGameFor(ctx, tx, uid); err != nil {
						return err
					} else if g > 0 {
						return ErrPlayerBusy
					}
				}
				challenger, err := repo.UserByID(ctx, tx, c.ChallengerID)
				if err != nil {
					return err
				} else if !challenger.IsOnline {
					return ErrPlayerBusy
				} else {
					gameID, err := s.createGame(ctx, tx, c.ChallengerID, c.OpponentID)
					if err != nil {
						return err
					} else if err := repo.SetChallengeStatus(ctx, tx, c.ID, "accepted", &gameID); err != nil {
						return err
					} else {
						c.Status, c.GameID = "accepted", &gameID
						view = viewOf(c)
						// both players are busy now so close their other open challenges
						closed, err = repo.CloseOpenChallenges(ctx, tx, c.ChallengerID, c.OpponentID, "cancelled")
						return err
					}
				}
			}
		}
	})
	if err != nil {
		return nil, err
	} else {
		s.notify.Send([]int{view.From.ID, view.To.ID}, "challenge:updated", map[string]any{
			"challengeId": view.ID, "status": view.Status, "gameId": view.GameID,
		})
		for _, c := range closed {
			s.notify.Send([]int{c.ChallengerID, c.OpponentID}, "challenge:updated", map[string]any{
				"challengeId": c.ID, "status": c.Status,
			})
		}
		if accept {
			s.notify.RefreshPresence()
		}
		return &view, nil
	}
}

// createGame deals on the server and saves where all 28 tiles start. the
// boneyard order is stored but never sent, so nobody can see what's coming
func (s *LobbyService) createGame(ctx context.Context, tx *sql.Tx, p1, p2 int) (int, error) {
	deal := rules.NewDeal(p1, p2)
	gameID, err := repo.InsertGame(ctx, tx, p1, p2, deal.Turn)
	if err != nil {
		return 0, err
	} else {
		rows := make([]repo.NewGameTile, 0, rules.NumTiles)
		for _, uid := range deal.Players {
			owner := uid
			for _, t := range deal.Hands[uid] {
				rows = append(rows, repo.NewGameTile{TileID: t.ID, OwnerID: &owner})
			}
		}
		for i, t := range deal.Boneyard {
			order := i + 1
			rows = append(rows, repo.NewGameTile{TileID: t.ID, BoneyardOrder: &order})
		}
		return gameID, repo.InsertGameTiles(ctx, tx, gameID, rows)
	}
}

// Cancel takes back a challenge you sent
func (s *LobbyService) Cancel(ctx context.Context, me *Session, challengeID int) error {
	var c *repo.Challenge
	err := repo.InTx(ctx, s.db, func(tx *sql.Tx) error {
		var err error
		c, err = repo.LockChallenge(ctx, tx, challengeID)
		if errors.Is(err, repo.ErrNotFound) {
			return ErrChallengeNotFound
		} else if err != nil {
			return err
		} else if c.ChallengerID != me.UserID {
			return ErrNotYourToCancel
		} else if c.Status != "pending" {
			return ErrChallengeClosed
		} else {
			return repo.SetChallengeStatus(ctx, tx, c.ID, "cancelled", nil)
		}
	})
	if err != nil {
		return err
	} else {
		s.notify.Send([]int{c.ChallengerID, c.OpponentID}, "challenge:updated", map[string]any{
			"challengeId": c.ID, "status": "cancelled",
		})
		return nil
	}
}

// ExpireLoop expires old challenges and tells both players
func (s *LobbyService) ExpireLoop(ctx context.Context) {
	t := time.NewTicker(2 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		var expired []*repo.Challenge
		err := repo.InTx(ctx, s.db, func(tx *sql.Tx) error {
			var err error
			expired, err = repo.ExpireStale(ctx, tx)
			return err
		})
		if err != nil {
			log.Printf("expire challenges: %v", err)
			continue
		} else {
			for _, c := range expired {
				s.notify.Send([]int{c.ChallengerID, c.OpponentID}, "challenge:updated", map[string]any{
					"challengeId": c.ID, "status": "expired",
				})
			}
		}
	}
}
