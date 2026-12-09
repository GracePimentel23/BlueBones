// api/handlers/games.go
//
// Game state (GET), and Move, Draw, Pass and Forfeit (POST). readVersion
// gets the version number used to reject stale moves. Also loads chat
// history pages for the lobby and for each game.
//
//Everything in a game. 'load' rebuilds the game from the database.
// 'view' builds what one player sees: only their own hand, and
// just a count of the opponent's tiles. 'act' runs every action in
// one locked transaction (FOR UPDATE plus the version check).
// 'persist' saves the changes.

package handlers

import (
	"net/http"
	"strconv"

	"dominoes/api/middleware"
	"dominoes/api/services"
)

type GameHandler struct {
	games *services.GameService
	chat  *services.ChatService
}

// NewGameHandler wires the game and chat services into the handler
func NewGameHandler(g *services.GameService, c *services.ChatService) *GameHandler {
	return &GameHandler{games: g, chat: c}
}

// gameID reads {id} from the url. a bad id gets the same 404 as a missing game
func gameID(w http.ResponseWriter, r *http.Request) (int, bool) {
	id, ok := pathID(r, "id")
	if !ok {
		fail(w, services.ErrGameNotFound)
	}
	return id, ok
}

// State is GET /api/games/{id}/state, the full game as this player sees it
// (only their own hand)
func (h *GameHandler) State(w http.ResponseWriter, r *http.Request) {
	id, ok := gameID(w, r)
	if !ok {
		return
	} else {
		st, err := h.games.State(r.Context(), id, middleware.SessionFrom(r).UserID)
		if err != nil {
			fail(w, err)
			return
		} else {
			writeJSON(w, http.StatusOK, st)
		}
	}
}

// versionBody is used by draw and pass. Version is a pointer so if it's
// missing we can tell, instead of it quietly turning into 0
type versionBody struct {
	Version *int `json:"version"`
}

// Move is POST /api/games/{id}/moves. checks the shape of the input here
// (tile 1-28, side, version), then the service and rules decide if the move
// is actually legal
func (h *GameHandler) Move(w http.ResponseWriter, r *http.Request) {
	id, ok := gameID(w, r)
	if !ok {
		return
	} else {
		var in struct {
			TileID  int    `json:"tileId"`
			Side    string `json:"side"`
			Version *int   `json:"version"`
		}
		if err := decode(r, &in); err != nil {
			fail(w, err)
			return
		} else {
			var bad []string
			if in.TileID < 1 || in.TileID > 28 {
				bad = append(bad, "tileId")
			}
			// side can be empty for the opening tile since it just goes in the center.
			// rules.Play still rejects an empty side once the board has tiles
			if in.Side != "" && in.Side != "left" && in.Side != "right" {
				bad = append(bad, "side")
			}
			if in.Version == nil || *in.Version < 0 {
				bad = append(bad, "version")
			}
			if len(bad) > 0 {
				fail(w, services.Validation("tileId, side (left or right) and version are required.", bad...))
				return
			} else {
				st, err := h.games.Play(r.Context(), id, middleware.SessionFrom(r).UserID, in.TileID, in.Side, *in.Version)
				if err != nil {
					fail(w, err)
					return
				} else {
					writeJSON(w, http.StatusOK, st)
				}
			}
		}
	}
}

// readVersion pulls the required version number out of the body for draw and
// pass. a missing one is a validation error instead of quietly being 0
func (h *GameHandler) readVersion(w http.ResponseWriter, r *http.Request) (int, bool) {
	var in versionBody
	if err := decode(r, &in); err != nil {
		fail(w, err)
		return 0, false
	} else if in.Version == nil || *in.Version < 0 {
		fail(w, services.Validation("version is required.", "version"))
		return 0, false
	} else {
		return *in.Version, true
	}
}

// Draw is POST /api/games/{id}/draw, takes one tile from the boneyard
func (h *GameHandler) Draw(w http.ResponseWriter, r *http.Request) {
	id, ok := gameID(w, r)
	if !ok {
		return
	} else {
		v, ok := h.readVersion(w, r)
		if !ok {
			return
		} else {
			res, err := h.games.Draw(r.Context(), id, middleware.SessionFrom(r).UserID, v)
			if err != nil {
				fail(w, err)
				return
			} else {
				writeJSON(w, http.StatusOK, res)
			}
		}
	}
}

// Pass is POST /api/games/{id}/pass. rules only allow it when you have no
// playable tile and the boneyard is empty
func (h *GameHandler) Pass(w http.ResponseWriter, r *http.Request) {
	id, ok := gameID(w, r)
	if !ok {
		return
	} else {
		v, ok := h.readVersion(w, r)
		if !ok {
			return
		} else {
			st, err := h.games.Pass(r.Context(), id, middleware.SessionFrom(r).UserID, v)
			if err != nil {
				fail(w, err)
				return
			} else {
				writeJSON(w, http.StatusOK, st)
			}
		}
	}
}

// Forfeit is POST /api/games/{id}/forfeit, ends the game and the opponent wins.
// no version needed since you can give up any time
func (h *GameHandler) Forfeit(w http.ResponseWriter, r *http.Request) {
	id, ok := gameID(w, r)
	if !ok {
		return
	} else {
		st, err := h.games.Forfeit(r.Context(), id, middleware.SessionFrom(r).UserID)
		if err != nil {
			fail(w, err)
			return
		} else {
			writeJSON(w, http.StatusOK, st)
		}
	}
}

// chatPaging handles ?before=&limit= for both chat history routes
func chatPaging(w http.ResponseWriter, r *http.Request) (int64, int, bool) {
	limit, ok := queryInt(r, "limit", 50, 1, 100)
	if !ok {
		fail(w, services.Validation("Limit must be between 1 and 100.", "limit"))
		return 0, 0, false
	} else {
		var before int64
		if s := r.URL.Query().Get("before"); s != "" {
			n, err := strconv.ParseInt(s, 10, 64)
			if err != nil || n <= 0 {
				fail(w, services.Validation("before must be a message ID.", "before"))
				return 0, 0, false
			} else {
				before = n
			}
		}
		return before, limit, true
	}
}

// LobbyMessages is GET /api/chat/lobby/messages, a page of lobby chat history
func (h *GameHandler) LobbyMessages(w http.ResponseWriter, r *http.Request) {
	before, limit, ok := chatPaging(w, r)
	if !ok {
		return
	} else {
		msgs, err := h.chat.Lobby(r.Context(), before, limit)
		if err != nil {
			fail(w, err)
			return
		} else {
			writeJSON(w, http.StatusOK, map[string]any{"messages": msgs})
		}
	}
}

// GameMessages is GET /api/chat/games/{id}/messages, a page of one game's chat.
// only the 2 players get it
func (h *GameHandler) GameMessages(w http.ResponseWriter, r *http.Request) {
	id, ok := gameID(w, r)
	if !ok {
		return
	} else {
		before, limit, ok := chatPaging(w, r)
		if !ok {
			return
		} else {
			// game chat is private to the 2 players, so check before handing out history
			isPlayer, err := h.games.IsPlayer(r.Context(), id, middleware.SessionFrom(r).UserID)
			if err != nil {
				fail(w, err)
				return
			} else if !isPlayer {
				fail(w, services.ErrNotAPlayer)
				return
			} else {
				msgs, err := h.chat.Game(r.Context(), id, before, limit)
				if err != nil {
					fail(w, err)
					return
				} else {
					writeJSON(w, http.StatusOK, map[string]any{"messages": msgs})
				}
			}
		}
	}
}
