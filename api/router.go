// api/router.go
//
// Maps every URL to its handler. Defines the two route wrappers: private for
// pages (no session → redirect to login) and api for the REST API (no
// session → 401, plus the CSRF check). Proxies /ws to the Node service,
// serves public/ with folder listings turned off, and wraps everything in
// the global middleware.

package main

import (
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"dominoes/api/config"
	"dominoes/api/handlers"
	mw "dominoes/api/middleware"
	"dominoes/api/services"
)

type deps struct {
	cfg   *config.Config
	auth  *services.AuthService
	lobby *services.LobbyService
	games *services.GameService
	stats *services.StatsService
	chat  *services.ChatService
	pages *handlers.Pages
}

// routes builds the whole http handler. each route gets one of 4 wrappers:
// page (public page), private (page that needs a login), public (api that
// works without a login, like register) and api (needs a login + csrf)
func routes(d deps) (http.Handler, error) {
	authH := handlers.NewAuthHandler(d.auth, d.cfg)
	lobbyH := handlers.NewLobbyHandler(d.lobby, d.stats)
	gameH := handlers.NewGameHandler(d.games, d.chat)

	withSession := mw.Sessions(d.auth)
	page := func(h http.HandlerFunc) http.Handler { return mw.Chain(h, withSession, mw.NoStore) }
	private := func(h http.HandlerFunc) http.Handler { return mw.Chain(h, withSession, mw.RequirePage, mw.NoStore) }
	public := func(h http.HandlerFunc) http.Handler { return mw.Chain(h, withSession) }
	api := func(h http.HandlerFunc) http.Handler { return mw.Chain(h, withSession, mw.RequireAPI) }

	mux := http.NewServeMux()

	// pages
	mux.Handle("GET /{$}", page(d.pages.Root))
	mux.Handle("GET /login", page(d.pages.Login))
	mux.Handle("GET /register", page(d.pages.Register))
	mux.Handle("GET /lobby", private(d.pages.Lobby))
	mux.Handle("GET /game/{id}", private(d.pages.Game))

	// auth
	mux.Handle("POST /api/auth/register", public(authH.Register))
	mux.Handle("POST /api/auth/login", public(authH.Login))
	mux.Handle("POST /api/auth/logout", api(authH.Logout))
	mux.Handle("GET /api/auth/me", api(authH.Me))

	// lobby + challenges
	mux.Handle("GET /api/lobby/players", api(lobbyH.Players))
	mux.Handle("GET /api/challenges", api(lobbyH.PendingChallenges))
	mux.Handle("POST /api/challenges", api(lobbyH.CreateChallenge))
	mux.Handle("PUT /api/challenges/{id}", api(lobbyH.AnswerChallenge))
	mux.Handle("DELETE /api/challenges/{id}", api(lobbyH.CancelChallenge))

	// game
	mux.Handle("GET /api/games/{id}/state", api(gameH.State))
	mux.Handle("POST /api/games/{id}/moves", api(gameH.Move))
	mux.Handle("POST /api/games/{id}/draw", api(gameH.Draw))
	mux.Handle("POST /api/games/{id}/pass", api(gameH.Pass))
	mux.Handle("POST /api/games/{id}/forfeit", api(gameH.Forfeit))

	// chat history + stats
	mux.Handle("GET /api/chat/lobby/messages", api(gameH.LobbyMessages))
	mux.Handle("GET /api/chat/games/{id}/messages", api(gameH.GameMessages))
	mux.Handle("GET /api/users/{id}/stats", api(lobbyH.Stats))
	mux.Handle("GET /api/users/{id}/history", api(lobbyH.History))
	mux.Handle("GET /api/leaderboard", api(lobbyH.Leaderboard))

	// anything else under /api gets a json 404 instead of an html page
	mux.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) {
		mw.WriteError(w, services.NewError(404, "NOT_FOUND", "No such endpoint."))
	})

	// websockets get proxied to node so the browser only deals with one origin
	// and the session cookie works on both
	chatURL, err := url.Parse(d.cfg.ChatURL)
	if err != nil {
		return nil, err
	} else {
		mux.Handle("GET /ws", httputil.NewSingleHostReverseProxy(chatURL))

		// static files
		mux.Handle("GET /public/", http.StripPrefix("/public/", staticFiles(d.cfg.PublicDir)))
		mux.Handle("GET /favicon.ico", http.RedirectHandler("/public/img/favicon.svg", http.StatusMovedPermanently))

		// order matters: Recover goes first so it catches panics from everything
		// after it, and SameOrigin runs before any handler can change state
		return mw.Chain(mux, mw.Recover, mw.Logger, mw.SecurityHeaders, mw.SameOrigin(d.cfg.AllowedOrigins), mw.LimitBody(16<<10)), nil
	}
}

// staticFiles serves public/ but with directory listings turned off
func staticFiles(dir string) http.Handler {
	fs := http.FileServer(http.Dir(dir))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// the leading "/" makes Clean drop any ../ so the path can't climb out of dir
		clean := filepath.Clean("/" + r.URL.Path)
		if strings.HasSuffix(r.URL.Path, "/") {
			http.NotFound(w, r)
			return
		} else if info, err := os.Stat(filepath.Join(dir, clean)); err != nil || info.IsDir() {
			http.NotFound(w, r)
			return
		} else {
			w.Header().Set("Cache-Control", "no-cache")
			fs.ServeHTTP(w, r)
		}
	})
}
