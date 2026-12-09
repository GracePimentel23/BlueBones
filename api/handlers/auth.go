// api/handlers/auth.go
//
// Register, Login, Logout, Me. setCookie writes the session cookie
// (HttpOnly, Secure, SameSite=Lax). endOldSession removes any old session
// when you log in again.

//Reads the session cookie, hashes it with SHA-256, and looks it up.
// originAllowed blocks cross-site WebSocket hijacking.
// internalSecretOk checks Go's shared secret.

package handlers

import (
	"net/http"

	"dominoes/api/config"
	"dominoes/api/middleware"
	"dominoes/api/services"
)

type AuthHandler struct {
	auth *services.AuthService
	cfg  *config.Config
}

// NewAuthHandler wires the auth service and config into the handler
func NewAuthHandler(a *services.AuthService, cfg *config.Config) *AuthHandler {
	return &AuthHandler{auth: a, cfg: cfg}
}

// setCookie writes the session cookie. HttpOnly so js (and any xss) can't read
// it, Lax so other sites can't send it along on a POST. maxAge 0 means it goes
// away when the browser closes, -1 deletes it now
func (h *AuthHandler) setCookie(w http.ResponseWriter, value string, maxAge int) {
	http.SetCookie(w, &http.Cookie{
		Name:     middleware.CookieName,
		Value:    value,
		Path:     "/",
		MaxAge:   maxAge,
		HttpOnly: true,
		Secure:   h.cfg.CookieSecure,
		SameSite: http.SameSiteLaxMode,
	})
}

// endOldSession kills any session the browser already had so logging in
// always gets a brand new id (prevents session fixation)
func (h *AuthHandler) endOldSession(r *http.Request) {
	if s := middleware.SessionFrom(r); s != nil {
		h.auth.Logout(r.Context(), s)
	}
}

// Register is POST /api/auth/register. the service checks the reg token and
// the fields, then we swap in a fresh session cookie and send back the new user (201)
func (h *AuthHandler) Register(w http.ResponseWriter, r *http.Request) {
	var in services.RegisterInput
	if err := decode(r, &in); err != nil {
		fail(w, err)
		return
	} else {
		sess, err := h.auth.Register(r.Context(), in, middleware.Client(r))
		if err != nil {
			fail(w, err)
			return
		} else {
			h.endOldSession(r)
			h.setCookie(w, sess.Cookie, 0)
			writeJSON(w, http.StatusCreated, map[string]any{"user": sess.User})
		}
	}
}

// Login is POST /api/auth/login. on success it sets a new session cookie and
// sends back the user plus their unfinished game id (if any) so the page can
// jump straight back into it
func (h *AuthHandler) Login(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if err := decode(r, &in); err != nil {
		fail(w, err)
		return
	} else {
		sess, err := h.auth.Login(r.Context(), in.Username, in.Password, middleware.Client(r))
		if err != nil {
			fail(w, err)
			return
		} else {
			h.endOldSession(r)
			h.setCookie(w, sess.Cookie, 0)
			writeJSON(w, http.StatusOK, map[string]any{"user": sess.User, "activeGameId": sess.ActiveGameID})
		}
	}
}

// Logout deletes the session row and tells the browser to drop the cookie (204)
func (h *AuthHandler) Logout(w http.ResponseWriter, r *http.Request) {
	if err := h.auth.Logout(r.Context(), middleware.SessionFrom(r)); err != nil {
		fail(w, err)
		return
	} else {
		h.setCookie(w, "", -1)
		w.WriteHeader(http.StatusNoContent)
	}
}

// Me returns who is logged in and their active game id. the pages use it to
// check the session is still good
func (h *AuthHandler) Me(w http.ResponseWriter, r *http.Request) {
	s := middleware.SessionFrom(r)
	gid, err := h.auth.ActiveGame(r.Context(), s.UserID)
	if err != nil {
		fail(w, err)
		return
	} else {
		writeJSON(w, http.StatusOK, map[string]any{
			"user":         services.PublicUser{ID: s.UserID, Username: s.Username},
			"activeGameId": gid,
		})
	}
}
