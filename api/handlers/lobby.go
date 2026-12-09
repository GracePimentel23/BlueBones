// api/handlers/lobby.go
//
// Online players, and creating, accepting, declining and cancelling
// challenges (POST, PUT, DELETE). Also stats, history and the leaderboard.

package handlers

import (
	"net/http"

	"dominoes/api/middleware"
	"dominoes/api/services"
)

type LobbyHandler struct {
	lobby *services.LobbyService
	stats *services.StatsService
}

// NewLobbyHandler wires the lobby and stats services into the handler
func NewLobbyHandler(l *services.LobbyService, s *services.StatsService) *LobbyHandler {
	return &LobbyHandler{lobby: l, stats: s}
}

// Players is GET /api/lobby/players, everyone in the lobby list
func (h *LobbyHandler) Players(w http.ResponseWriter, r *http.Request) {
	players, err := h.lobby.Players(r.Context())
	if err != nil {
		fail(w, err)
		return
	} else {
		writeJSON(w, http.StatusOK, map[string]any{"players": players})
	}
}

// PendingChallenges is GET /api/challenges, the open challenges sent to me
// and from me, so a reload can put the dialogs back
func (h *LobbyHandler) PendingChallenges(w http.ResponseWriter, r *http.Request) {
	in, out, err := h.lobby.Pending(r.Context(), middleware.SessionFrom(r).UserID)
	if err != nil {
		fail(w, err)
		return
	} else {
		writeJSON(w, http.StatusOK, map[string]any{"incoming": in, "outgoing": out})
	}
}

// CreateChallenge is POST /api/challenges. the service checks the opponent is
// online, not me, and not already busy (201 + the challenge)
func (h *LobbyHandler) CreateChallenge(w http.ResponseWriter, r *http.Request) {
	var in struct {
		OpponentID int `json:"opponentId"`
	}
	if err := decode(r, &in); err != nil {
		fail(w, err)
		return
	} else if in.OpponentID <= 0 {
		fail(w, services.Validation("opponentId must be a player ID.", "opponentId"))
		return
	} else {
		c, err := h.lobby.Challenge(r.Context(), middleware.SessionFrom(r), in.OpponentID)
		if err != nil {
			fail(w, err)
			return
		} else {
			writeJSON(w, http.StatusCreated, map[string]any{"challenge": map[string]any{
				"id": c.ID, "opponentId": c.To.ID, "opponent": c.To, "status": c.Status, "expiresAt": c.ExpiresAt,
			}})
		}
	}
}

// AnswerChallenge is PUT /api/challenges/{id} with accept or decline.
// accepting sends back the new game id so the page can go straight to it
func (h *LobbyHandler) AnswerChallenge(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r, "id")
	if !ok {
		fail(w, services.ErrChallengeNotFound)
		return
	} else {
		var in struct {
			Action string `json:"action"`
		}
		if err := decode(r, &in); err != nil {
			fail(w, err)
			return
		} else if in.Action != "accept" && in.Action != "decline" {
			fail(w, services.Validation("Action must be accept or decline.", "action"))
			return
		} else {
			c, err := h.lobby.Answer(r.Context(), middleware.SessionFrom(r), id, in.Action == "accept")
			if err != nil {
				fail(w, err)
				return
			} else {
				body := map[string]any{"challenge": map[string]any{"id": c.ID, "status": c.Status}}
				if c.GameID != nil {
					body["gameId"] = *c.GameID
				}
				writeJSON(w, http.StatusOK, body)
			}
		}
	}
}

// CancelChallenge is DELETE /api/challenges/{id}. only the one who sent it can
// cancel it (204)
func (h *LobbyHandler) CancelChallenge(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r, "id")
	if !ok {
		fail(w, services.ErrChallengeNotFound)
		return
	} else if err := h.lobby.Cancel(r.Context(), middleware.SessionFrom(r), id); err != nil {
		fail(w, err)
		return
	} else {
		w.WriteHeader(http.StatusNoContent)
	}
}

// Stats is GET /api/users/{id}/stats, wins/losses/draws for one player
func (h *LobbyHandler) Stats(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r, "id")
	if !ok {
		fail(w, services.ErrUserNotFound)
		return
	} else {
		st, err := h.stats.Stats(r.Context(), id)
		if err != nil {
			fail(w, err)
			return
		} else {
			writeJSON(w, http.StatusOK, st)
		}
	}
}

// History is GET /api/users/{id}/history?page=, that player's finished games
// one page at a time
func (h *LobbyHandler) History(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r, "id")
	if !ok {
		fail(w, services.ErrUserNotFound)
		return
	} else {
		page, ok := queryInt(r, "page", 1, 1, 100000)
		if !ok {
			fail(w, services.Validation("Page must be 1 or higher.", "page"))
			return
		} else {
			hp, err := h.stats.History(r.Context(), id, page)
			if err != nil {
				fail(w, err)
				return
			} else {
				writeJSON(w, http.StatusOK, hp)
			}
		}
	}
}

// Leaderboard is GET /api/leaderboard?limit=, top players (10 by default, 50 max)
func (h *LobbyHandler) Leaderboard(w http.ResponseWriter, r *http.Request) {
	limit, ok := queryInt(r, "limit", 10, 1, 50)
	if !ok {
		fail(w, services.Validation("Limit must be between 1 and 50.", "limit"))
		return
	} else {
		rows, err := h.stats.Leaderboard(r.Context(), limit)
		if err != nil {
			fail(w, err)
			return
		} else {
			writeJSON(w, http.StatusOK, map[string]any{"players": rows})
		}
	}
}
