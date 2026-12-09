// api/rules/rules.go
//
// The tiles, the shuffle (Fisher–Yates using secure random numbers),
// dealing, who opens (highest double), turn checks, legal placement, Play,
// Draw, Pass, Forfeit, and the endings (a player empties their hand, or the
// game is blocked and the lowest pip count wins).

// rules has all the dominoes logic. no db or http stuff in here so it's easy
// to unit test. the service layer loads a State from the db, asks rules if
// the move is legal, then saves whatever changed
package rules

import (
	"crypto/rand"
	"math/big"
	"sort"
)

const (
	HandSize    = 7
	NumTiles    = 28
	MaxPip      = 6
	SideLeft    = "left"
	SideRight   = "right"
	SideCenter  = "center"
	EndDomino   = "domino"
	EndBlocked  = "blocked"
	EndForfeit  = "forfeit"
	noEnd       = -1
	passesToEnd = 2 // two passes in a row with an empty boneyard = blocked
)

// Tile is one domino. A is always the smaller side.
type Tile struct {
	ID int `json:"tileId"`
	A  int `json:"a"`
	B  int `json:"b"`
}

// IsDouble is true when both halves match, like 6|6
func (t Tile) IsDouble() bool { return t.A == t.B }

// Pips is the total dots on the tile, used for scoring and picking the opener
func (t Tile) Pips() int { return t.A + t.B }

// Has is true if either half is v, which means it can go on an end showing v
func (t Tile) Has(v int) bool { return t.A == v || t.B == v }

// AllTiles returns all 28 double-six tiles. ids match db/seed.sql
// (sorted by A then B)
func AllTiles() []Tile {
	tiles := make([]Tile, 0, NumTiles)
	id := 1
	for a := 0; a <= MaxPip; a++ {
		for b := a; b <= MaxPip; b++ {
			tiles = append(tiles, Tile{ID: id, A: a, B: b})
			id++
		}
	}
	return tiles
}

// TileByID finds a tile by its id
func TileByID(id int) (Tile, bool) {
	if id < 1 || id > NumTiles {
		return Tile{}, false
	} else {
		return AllTiles()[id-1], true
	}
}

// Shuffle does fisher-yates with crypto/rand so nobody can predict the deal
func Shuffle(tiles []Tile) []Tile {
	out := append([]Tile(nil), tiles...)
	for i := len(out) - 1; i > 0; i-- {
		n, err := rand.Int(rand.Reader, big.NewInt(int64(i+1)))
		if err != nil {
			panic("crypto/rand unavailable: " + err.Error())
		}
		j := int(n.Int64())
		out[i], out[j] = out[j], out[i]
	}
	return out
}

// Placed is a tile on the board. Flipped means it shows B then A reading
// left to right
type Placed struct {
	Tile
	Side    string `json:"side"`
	Seq     int    `json:"seq"`
	Flipped bool   `json:"flipped"`
}

// State is everything the rules need to check a move
type State struct {
	Players           [2]int
	Hands             map[int][]Tile
	Boneyard          []Tile // draw order, index 0 is next
	Board             []Placed
	LeftEnd           int // -1 before the first tile
	RightEnd          int
	Turn              int // user id, 0 when the game is over
	ConsecutivePasses int
	Finished          bool
}

// NewDeal shuffles, deals 7 each, and figures out who goes first
// (whoever has the opening tile)
func NewDeal(p1, p2 int) *State {
	deck := Shuffle(AllTiles())
	s := &State{
		Players:  [2]int{p1, p2},
		Hands:    map[int][]Tile{p1: {}, p2: {}},
		LeftEnd:  noEnd,
		RightEnd: noEnd,
	}
	s.Hands[p1] = append(s.Hands[p1], deck[:HandSize]...)
	s.Hands[p2] = append(s.Hands[p2], deck[HandSize:2*HandSize]...)
	s.Boneyard = append(s.Boneyard, deck[2*HandSize:]...)
	s.Turn, _ = OpeningPlayer(s.Hands[p1], s.Hands[p2], p1, p2)
	return s
}

// better says if tile a beats tile b for opening. doubles win over
// non-doubles, then heavier tiles, then the higher top pip
func better(a, b Tile) bool {
	if a.IsDouble() != b.IsDouble() {
		return a.IsDouble()
	} else if a.Pips() != b.Pips() {
		return a.Pips() > b.Pips()
	} else {
		return a.B > b.B
	}
}

// bestTile is the best opening tile in a hand (see better). false if the hand
// is empty
func bestTile(hand []Tile) (Tile, bool) {
	if len(hand) == 0 {
		return Tile{}, false
	} else {
		best := hand[0]
		for _, t := range hand[1:] {
			if better(t, best) {
				best = t
			}
		}
		return best, true
	}
}

// OpeningPlayer returns who goes first and with what tile. highest double,
// or the heaviest tile if nobody has a double
func OpeningPlayer(h1, h2 []Tile, p1, p2 int) (int, Tile) {
	b1, ok1 := bestTile(h1)
	b2, ok2 := bestTile(h2)
	switch {
	case ok1 && (!ok2 || better(b1, b2)):
		return p1, b1
	case ok2:
		return p2, b2
	}
	return p1, Tile{}
}

// OpeningTile is the tile that has to start the game. only matters while the
// board is empty (hands haven't changed from the deal yet)
func (s *State) OpeningTile() Tile {
	_, t := OpeningPlayer(s.Hands[s.Players[0]], s.Hands[s.Players[1]], s.Players[0], s.Players[1])
	return t
}

// Opponent is the other player's id
func (s *State) Opponent(user int) int {
	if s.Players[0] == user {
		return s.Players[1]
	} else {
		return s.Players[0]
	}
}

// IsPlayer is true if user is one of the 2 players in this game
func (s *State) IsPlayer(user int) bool {
	return s.Players[0] == user || s.Players[1] == user
}

// BoardEmpty is true before the opening tile has been played
func (s *State) BoardEmpty() bool { return len(s.Board) == 0 }

// CanPlaceOn checks if tile t fits on that side right now
func (s *State) CanPlaceOn(t Tile, side string) bool {
	if s.BoardEmpty() {
		return t.ID == s.OpeningTile().ID
	} else {
		switch side {
		case SideLeft:
			return t.Has(s.LeftEnd)
		case SideRight:
			return t.Has(s.RightEnd)
		}
		return false
	}
}

// PlayableTiles = tiles in the hand that fit on either end
func (s *State) PlayableTiles(user int) []Tile {
	var out []Tile
	for _, t := range s.Hands[user] {
		if s.CanPlaceOn(t, SideLeft) || s.CanPlaceOn(t, SideRight) {
			out = append(out, t)
		}
	}
	return out
}

// HasPlayable is true if the player has at least one tile that fits. drawing
// and passing are only allowed when this is false
func (s *State) HasPlayable(user int) bool { return len(s.PlayableTiles(user)) > 0 }

// HandPips adds up the dots left in a hand. the winner scores the loser's
// total, and in a blocked game the lower total wins
func HandPips(hand []Tile) int {
	total := 0
	for _, t := range hand {
		total += t.Pips()
	}
	return total
}

// handIndex is where tileID is in the player's hand, or -1 if they don't
// have it (that's how playing the opponent's tile gets caught)
func (s *State) handIndex(user, tileID int) int {
	for i, t := range s.Hands[user] {
		if t.ID == tileID {
			return i
		}
	}
	return -1
}

// checkTurn has the checks every turn action needs
func (s *State) checkTurn(user int) error {
	if s.Finished {
		return ErrGameOver
	} else if !s.IsPlayer(user) {
		return ErrNotAPlayer
	} else if s.Turn != user {
		return ErrNotYourTurn
	} else {
		return nil
	}
}

// Result is what changed after an action so the service layer knows what
// to save
type Result struct {
	Placed       *Placed
	Drawn        *Tile
	Finished     bool
	WinnerID     int // 0 for a draw
	EndReason    string
	WinnerPoints int
}

// Play puts a tile from your hand on one end of the line
func (s *State) Play(user, tileID int, side string) (*Result, error) {
	if err := s.checkTurn(user); err != nil {
		return nil, err
	} else {
		idx := s.handIndex(user, tileID)
		if idx < 0 {
			return nil, ErrTileNotInHand
		} else {
			t := s.Hands[user][idx]

			p := Placed{Tile: t, Seq: len(s.Board) + 1}
			if s.BoardEmpty() {
				if t.ID != s.OpeningTile().ID {
					return nil, ErrWrongOpeningTile
				} else {
					p.Side = SideCenter
					s.LeftEnd, s.RightEnd = t.A, t.B
				}
			} else {
				if side != SideLeft && side != SideRight {
					return nil, ErrBadSide
				} else if !s.CanPlaceOn(t, side) {
					return nil, ErrTileDoesNotMatch
				} else {
					p.Side = side
					if side == SideRight {
						// reading left to right, the tile's left pip touches the right end
						if t.A == s.RightEnd {
							s.RightEnd = t.B
						} else {
							p.Flipped = true
							s.RightEnd = t.A
						}
					} else {
						// the tile's right pip touches the left end
						if t.B == s.LeftEnd {
							s.LeftEnd = t.A
						} else {
							p.Flipped = true
							s.LeftEnd = t.B
						}
					}
				}
			}

			s.Hands[user] = append(s.Hands[user][:idx], s.Hands[user][idx+1:]...)
			s.Board = append(s.Board, p)
			s.ConsecutivePasses = 0

			res := &Result{Placed: &p}
			if len(s.Hands[user]) == 0 {
				s.finish(res, user, EndDomino)
				return res, nil
			} else {
				s.Turn = s.Opponent(user)
				return res, nil
			}
		}
	}
}

// Draw takes the next tile from the boneyard. only allowed if you can't play,
// and it's still your turn after
func (s *State) Draw(user int) (*Result, error) {
	if err := s.checkTurn(user); err != nil {
		return nil, err
	} else if s.HasPlayable(user) {
		return nil, ErrHasPlayableTile
	} else if len(s.Boneyard) == 0 {
		return nil, ErrBoneyardEmpty
	} else {
		t := s.Boneyard[0]
		s.Boneyard = s.Boneyard[1:]
		s.Hands[user] = append(s.Hands[user], t)
		return &Result{Drawn: &t}, nil
	}
}

// Pass gives the turn to the other player. only allowed if you can't play and
// the boneyard is empty. 2 passes in a row = blocked game
func (s *State) Pass(user int) (*Result, error) {
	if err := s.checkTurn(user); err != nil {
		return nil, err
	} else if s.HasPlayable(user) {
		return nil, ErrHasPlayableTile
	} else if len(s.Boneyard) > 0 {
		return nil, ErrMustDraw
	} else {
		s.ConsecutivePasses++
		res := &Result{}
		if s.ConsecutivePasses >= passesToEnd {
			s.finishBlocked(res)
			return res, nil
		} else {
			s.Turn = s.Opponent(user)
			return res, nil
		}
	}
}

// Forfeit ends the game right away and the other player wins. works on
// anyone's turn
func (s *State) Forfeit(user int) (*Result, error) {
	if s.Finished {
		return nil, ErrGameOver
	} else if !s.IsPlayer(user) {
		return nil, ErrNotAPlayer
	} else {
		res := &Result{}
		s.finish(res, s.Opponent(user), EndForfeit)
		return res, nil
	}
}

// finish ends the game with a winner. they score the pips left in the
// loser's hand
func (s *State) finish(res *Result, winner int, reason string) {
	s.Finished = true
	s.Turn = 0
	res.Finished = true
	res.WinnerID = winner
	res.EndReason = reason
	res.WinnerPoints = HandPips(s.Hands[s.Opponent(winner)])
}

// finishBlocked ends a blocked game: lowest pip total wins, an exact tie is
// a draw with no winner
func (s *State) finishBlocked(res *Result) {
	p1, p2 := s.Players[0], s.Players[1]
	pips1, pips2 := HandPips(s.Hands[p1]), HandPips(s.Hands[p2])
	switch {
	case pips1 < pips2:
		s.finish(res, p1, EndBlocked)
	case pips2 < pips1:
		s.finish(res, p2, EndBlocked)
	default:
		s.Finished = true
		s.Turn = 0
		res.Finished = true
		res.EndReason = EndBlocked
	}
}

// SortHand sorts a hand for display (by A then B)
func SortHand(hand []Tile) {
	sort.Slice(hand, func(i, j int) bool {
		if hand[i].A != hand[j].A {
			return hand[i].A < hand[j].A
		} else {
			return hand[i].B < hand[j].B
		}
	})
}
