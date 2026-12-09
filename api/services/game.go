// api/services/game.go
//
// Everything in a game. load rebuilds the game from the database. view
// builds what one player sees: only their own hand, and just a count of the
// opponent's tiles. act runs every action in one locked transaction (FOR
// UPDATE plus the version check), and persist saves the changes.

package services

import (
	"context"
	"database/sql"
	"errors"
	"sort"

	"dominoes/api/repo"
	"dominoes/api/rules"
)

type GameService struct {
	db     *sql.DB
	notify *Notifier
}

// NewGameService needs the db and the notifier (to tell node about moves)
func NewGameService(db *sql.DB, n *Notifier) *GameService {
	return &GameService{db: db, notify: n}
}

// what the client gets

type BoardTile struct {
	TileID  int    `json:"tileId"`
	A       int    `json:"a"`
	B       int    `json:"b"`
	Side    string `json:"side"`
	Seq     int    `json:"seq"`
	Flipped bool   `json:"flipped"`
}

type YouView struct {
	ID            int          `json:"id"`
	Username      string       `json:"username"`
	Hand          []rules.Tile `json:"hand"`
	PlayableIDs   []int        `json:"playableTileIds"`
	Pips          int          `json:"pips"`
	OpeningTileID *int         `json:"openingTileId,omitempty"`
}

type OpponentView struct {
	ID        int          `json:"id"`
	Username  string       `json:"username"`
	HandCount int          `json:"handCount"`
	Hand      []rules.Tile `json:"hand,omitempty"` // only shown after the game ends
	Pips      *int         `json:"pips,omitempty"`
}

type LastAction struct {
	UserID int     `json:"userId"`
	Action string  `json:"action"`
	TileID *int    `json:"tileId,omitempty"` // never sent for the other player's draws
	Side   *string `json:"side,omitempty"`
	Number int     `json:"number"`
}

type GameView struct {
	ID                int          `json:"id"`
	Status            string       `json:"status"`
	Version           int          `json:"version"`
	CurrentTurnUserID *int         `json:"currentTurnUserId"`
	LeftEnd           *int         `json:"leftEnd"`
	RightEnd          *int         `json:"rightEnd"`
	BoneyardCount     int          `json:"boneyardCount"`
	Board             []BoardTile  `json:"board"`
	You               YouView      `json:"you"`
	Opponent          OpponentView `json:"opponent"`
	WinnerID          *int         `json:"winnerId"`
	EndReason         *string      `json:"endReason"`
	WinnerPoints      int          `json:"winnerPoints"`
	LastAction        *LastAction  `json:"lastAction"`
}

type StateResponse struct {
	Game GameView `json:"game"`
}

type DrawResponse struct {
	DrawnTile rules.Tile    `json:"drawnTile"`
	State     StateResponse `json:"state"`
}

// loading

type loaded struct {
	game  *repo.Game
	state *rules.State
}

// load gets a game and rebuilds the rules State from game_tiles
func (s *GameService) load(ctx context.Context, q repo.DBTX, gameID int, lock bool) (*loaded, error) {
	g, err := repo.GetGame(ctx, q, gameID, lock)
	if errors.Is(err, repo.ErrNotFound) {
		return nil, ErrGameNotFound
	} else if err != nil {
		return nil, err
	} else {
		tiles, err := repo.GetGameTiles(ctx, q, gameID)
		if err != nil {
			return nil, err
		} else {
			st := &rules.State{
				Players:           [2]int{g.Player1ID, g.Player2ID},
				Hands:             map[int][]rules.Tile{g.Player1ID: {}, g.Player2ID: {}},
				LeftEnd:           -1,
				RightEnd:          -1,
				ConsecutivePasses: g.ConsecutivePasses,
				Finished:          g.Status == "finished",
			}
			if g.CurrentTurnID != nil {
				st.Turn = *g.CurrentTurnID
			}
			if g.LeftEnd != nil {
				st.LeftEnd = *g.LeftEnd
			}
			if g.RightEnd != nil {
				st.RightEnd = *g.RightEnd
			}

			type boneyardTile struct {
				order int
				t     rules.Tile
			}
			var bone []boneyardTile
			for _, gt := range tiles {
				t := rules.Tile{ID: gt.TileID, A: gt.A, B: gt.B}
				switch gt.Location {
				case "hand":
					if gt.OwnerID != nil {
						st.Hands[*gt.OwnerID] = append(st.Hands[*gt.OwnerID], t)
					}
				case "boneyard":
					order := 0
					if gt.BoneyardOrder != nil {
						order = *gt.BoneyardOrder
					}
					bone = append(bone, boneyardTile{order, t})
				case "board":
					p := rules.Placed{Tile: t, Flipped: gt.Flipped}
					if gt.BoardSeq != nil {
						p.Seq = *gt.BoardSeq
					}
					if gt.BoardSide != nil {
						p.Side = *gt.BoardSide
					}
					st.Board = append(st.Board, p)
				}
			}
			sort.Slice(bone, func(i, j int) bool { return bone[i].order < bone[j].order })
			for _, b := range bone {
				st.Boneyard = append(st.Boneyard, b.t)
			}
			sort.Slice(st.Board, func(i, j int) bool { return st.Board[i].Seq < st.Board[j].Seq })
			for _, h := range st.Hands {
				rules.SortHand(h)
			}
			return &loaded{game: g, state: st}, nil
		}
	}
}

// view builds the response for one player. you only ever get your own hand,
// the other player's tiles and the boneyard order stay hidden
func (s *GameService) view(ctx context.Context, q repo.DBTX, l *loaded, me int) (*StateResponse, error) {
	g, st := l.game, l.state
	opp := st.Opponent(me)
	oppName := g.Player2Name
	myName := g.Player1Name
	if me == g.Player2ID {
		oppName, myName = g.Player1Name, g.Player2Name
	}

	v := GameView{
		ID:                g.ID,
		Status:            g.Status,
		Version:           g.Version,
		CurrentTurnUserID: g.CurrentTurnID,
		LeftEnd:           g.LeftEnd,
		RightEnd:          g.RightEnd,
		BoneyardCount:     len(st.Boneyard),
		Board:             make([]BoardTile, 0, len(st.Board)),
		You: YouView{
			ID: me, Username: myName,
			Hand:        st.Hands[me],
			PlayableIDs: []int{},
			Pips:        rules.HandPips(st.Hands[me]),
		},
		Opponent:     OpponentView{ID: opp, Username: oppName, HandCount: len(st.Hands[opp])},
		WinnerID:     g.WinnerID,
		EndReason:    g.EndReason,
		WinnerPoints: g.WinnerPoints,
	}
	for _, p := range st.Board {
		v.Board = append(v.Board, BoardTile{TileID: p.ID, A: p.A, B: p.B, Side: p.Side, Seq: p.Seq, Flipped: p.Flipped})
	}
	if !st.Finished && st.Turn == me {
		for _, t := range st.PlayableTiles(me) {
			v.You.PlayableIDs = append(v.You.PlayableIDs, t.ID)
		}
		if st.BoardEmpty() {
			id := st.OpeningTile().ID
			v.You.OpeningTileID = &id
		}
	}
	if st.Finished {
		v.Opponent.Hand = st.Hands[opp]
		pips := rules.HandPips(st.Hands[opp])
		v.Opponent.Pips = &pips
	}

	if m, err := repo.LastMove(ctx, q, g.ID); err == nil {
		la := &LastAction{UserID: m.UserID, Action: m.Action, Side: m.Side, Number: m.Number}
		// only the person who drew can see what they drew
		if m.Action == "play" || m.UserID == me {
			la.TileID = m.TileID
		}
		v.LastAction = la
	} else if !errors.Is(err, repo.ErrNotFound) {
		return nil, err
	}
	return &StateResponse{Game: v}, nil
}

// State returns the current game for one of the players
func (s *GameService) State(ctx context.Context, gameID, me int) (*StateResponse, error) {
	l, err := s.load(ctx, s.db, gameID, false)
	if err != nil {
		return nil, err
	} else if !l.state.IsPlayer(me) {
		return nil, ErrNotAPlayer
	} else {
		return s.view(ctx, s.db, l, me)
	}
}

// IsPlayer protects the game page and chat history
func (s *GameService) IsPlayer(ctx context.Context, gameID, me int) (bool, error) {
	g, err := repo.GetGame(ctx, s.db, gameID, false)
	if errors.Is(err, repo.ErrNotFound) {
		return false, ErrGameNotFound
	} else if err != nil {
		return false, err
	} else {
		return g.Player1ID == me || g.Player2ID == me, nil
	}
}

// actions

// act is what every game action goes through: lock the game row, check
// player + version, let rules decide, save it, then notify
func (s *GameService) act(ctx context.Context, gameID, me int, version *int, action string,
	apply func(st *rules.State) (*rules.Result, error)) (*StateResponse, *rules.Result, error) {

	var (
		resp    *StateResponse
		result  *rules.Result
		players [2]int
	)
	err := repo.InTx(ctx, s.db, func(tx *sql.Tx) error {
		l, err := s.load(ctx, tx, gameID, true)
		if err != nil {
			return err
		} else {
			st := l.state
			players = st.Players
			if !st.IsPlayer(me) {
				return ErrNotAPlayer
			} else if st.Finished {
				return rules.ErrGameOver
			} else {
				// the client sends the version of the board it was looking at. if the
				// other player moved since then, reject it instead of playing a move on a
				// board they never saw. forfeit passes nil since it works on any board
				if version != nil && *version != l.game.Version {
					return ErrStaleState
				} else {
					result, err = apply(st)
					if err != nil {
						return err
					} else if err := s.persist(ctx, tx, l, me, action, result); err != nil {
						return err
					} else {
						// read it again inside the transaction so the response matches what got saved
						// log.Println("act:", action, gameID, me)
						l2, err := s.load(ctx, tx, gameID, false)
						if err != nil {
							return err
						} else {
							resp, err = s.view(ctx, tx, l2, me)
							return err
						}
					}
				}
			}
		}
	})
	if err != nil {
		return nil, nil, err
	} else {
		// notify only after the commit, otherwise the other player could get told
		// about a move that ended up rolled back
		g := resp.Game
		s.notify.Send(players[:], "game:updated", map[string]any{
			"gameId": g.ID, "version": g.Version,
			"lastAction": map[string]any{"userId": me, "action": action},
		})
		if result.Finished {
			s.notify.Send(players[:], "game:ended", map[string]any{
				"gameId": g.ID, "winnerId": g.WinnerID, "endReason": g.EndReason, "points": g.WinnerPoints,
			})
			s.notify.RefreshPresence()
		}
		return resp, result, nil
	}
}

// persist writes what rules changed: the tile that moved, the games row, a
// moves log entry, and if the game ended, the result plus both players' stats.
// it's all in the caller's transaction so it saves all or nothing
func (s *GameService) persist(ctx context.Context, tx *sql.Tx, l *loaded, me int, action string, r *rules.Result) error {
	st, gid := l.state, l.game.ID
	var tileID *int
	var side *string

	switch {
	case r.Placed != nil:
		p := r.Placed
		if err := repo.PlaceTile(ctx, tx, gid, p.ID, p.Seq, p.Side, p.Flipped); err != nil {
			return err
		} else {
			tileID, side = &p.ID, &p.Side
		}
	case r.Drawn != nil:
		if err := repo.DrawTile(ctx, tx, gid, r.Drawn.ID, me); err != nil {
			return err
		} else {
			tileID = &r.Drawn.ID
		}
	}

	upd := repo.GameUpdate{ConsecutivePasses: st.ConsecutivePasses}
	if st.Turn != 0 {
		turn := st.Turn
		upd.CurrentTurnID = &turn
	}
	if st.LeftEnd >= 0 {
		l, r := st.LeftEnd, st.RightEnd
		upd.LeftEnd, upd.RightEnd = &l, &r
	}
	if err := repo.UpdateGame(ctx, tx, gid, upd); err != nil {
		return err
	} else if err := repo.InsertMove(ctx, tx, gid, me, action, tileID, side); err != nil {
		return err
	} else if !r.Finished {
		return nil
	} else {
		var winner *int
		if r.WinnerID != 0 {
			w := r.WinnerID
			winner = &w
		}
		if err := repo.FinishGame(ctx, tx, gid, winner, r.EndReason, r.WinnerPoints); err != nil {
			return err
		} else {
			// no winner = blocked game with equal pips, both get a draw
			if winner == nil {
				for _, p := range st.Players {
					if err := repo.RecordDraw(ctx, tx, p); err != nil {
						return err
					}
				}
				return nil
			} else if err := repo.RecordWin(ctx, tx, *winner, r.WinnerPoints); err != nil {
				return err
			} else {
				return repo.RecordLoss(ctx, tx, st.Opponent(*winner))
			}
		}
	}
}

// Play places one of my tiles on the left or right end, through act
func (s *GameService) Play(ctx context.Context, gameID, me, tileID int, side string, version int) (*StateResponse, error) {
	resp, _, err := s.act(ctx, gameID, me, &version, "play", func(st *rules.State) (*rules.Result, error) {
		return st.Play(me, tileID, side)
	})
	return resp, err
}

// Draw takes a tile from the boneyard and also sends back which tile it was
// so the client can animate it into the hand
func (s *GameService) Draw(ctx context.Context, gameID, me, version int) (*DrawResponse, error) {
	resp, res, err := s.act(ctx, gameID, me, &version, "draw", func(st *rules.State) (*rules.Result, error) {
		return st.Draw(me)
	})
	if err != nil {
		return nil, err
	} else {
		return &DrawResponse{DrawnTile: *res.Drawn, State: *resp}, nil
	}
}

// Pass gives the turn away (only allowed when I can't play or draw)
func (s *GameService) Pass(ctx context.Context, gameID, me, version int) (*StateResponse, error) {
	resp, _, err := s.act(ctx, gameID, me, &version, "pass", func(st *rules.State) (*rules.Result, error) {
		return st.Pass(me)
	})
	return resp, err
}

// Forfeit ends the game and the other player wins. version is nil because it
// works no matter what the board looks like
func (s *GameService) Forfeit(ctx context.Context, gameID, me int) (*StateResponse, error) {
	resp, _, err := s.act(ctx, gameID, me, nil, "forfeit", func(st *rules.State) (*rules.Result, error) {
		return st.Forfeit(me)
	})
	return resp, err
}
