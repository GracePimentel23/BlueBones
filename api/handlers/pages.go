// api/handlers/pages.go
//
// Renders the 4 HTML pages. Issues the registration token when the register
// page is requested, and puts the CSRF token in a <meta> tag.

package handlers

import (
	"bytes"
	"fmt"
	"html/template"
	"log"
	"net/http"
	"path/filepath"

	"dominoes/api/middleware"
	"dominoes/api/services"
)

// Pages renders the 4 html pages. html/template escapes everything for us.
// the csrf token goes in a <meta> tag since the CSP blocks inline scripts
type Pages struct {
	tpl   map[string]*template.Template
	auth  *services.AuthService
	games *services.GameService
}

type pageData struct {
	Title    string
	Page     string
	CSRF     string
	UserID   int
	Username string
	GameID   int
	RegToken string
}

// NewPages parses each page together with base.html once at startup, so a
// broken template stops the server right away instead of failing later
func NewPages(dir string, auth *services.AuthService, games *services.GameService) (*Pages, error) {
	p := &Pages{tpl: map[string]*template.Template{}, auth: auth, games: games}
	for _, name := range []string{"login", "register", "lobby", "game"} {
		t, err := template.ParseFiles(filepath.Join(dir, "base.html"), filepath.Join(dir, name+".html"))
		if err != nil {
			return nil, fmt.Errorf("template %s: %w", name, err)
		} else {
			p.tpl[name] = t
		}
	}
	return p, nil
}

// render fills the template into a buffer first, so if it fails halfway the
// user gets a clean 500 instead of half a page
func (p *Pages) render(w http.ResponseWriter, name string, d pageData) {
	d.Page = name
	var buf bytes.Buffer
	if err := p.tpl[name].ExecuteTemplate(&buf, "base", d); err != nil {
		log.Printf("render %s: %v", name, err)
		http.Error(w, "Something went wrong.", http.StatusInternalServerError)
		return
	} else {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		buf.WriteTo(w)
	}
}

// Root is "/". logged in goes to the lobby, everyone else to login
func (p *Pages) Root(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		http.NotFound(w, r)
		return
	} else if middleware.SessionFrom(r) == nil {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	} else {
		http.Redirect(w, r, "/lobby", http.StatusSeeOther)
	}
}

// Login shows the login page, or skips it if you're already logged in
func (p *Pages) Login(w http.ResponseWriter, r *http.Request) {
	if middleware.SessionFrom(r) != nil {
		http.Redirect(w, r, "/lobby", http.StatusSeeOther)
		return
	} else {
		p.render(w, "login", pageData{Title: "Log in"})
	}
}

// Register shows the sign up page. a fresh registration token is made for
// every page load and put in the hidden form field
func (p *Pages) Register(w http.ResponseWriter, r *http.Request) {
	if middleware.SessionFrom(r) != nil {
		http.Redirect(w, r, "/lobby", http.StatusSeeOther)
		return
	} else {
		token, err := p.auth.IssueRegToken(r.Context(), middleware.Client(r))
		if err != nil {
			log.Printf("issue reg token: %v", err)
			http.Error(w, "Something went wrong.", http.StatusInternalServerError)
			return
		} else {
			p.render(w, "register", pageData{Title: "Create account", RegToken: token})
		}
	}
}

// Lobby shows the lobby page with this session's csrf token in it
func (p *Pages) Lobby(w http.ResponseWriter, r *http.Request) {
	s := middleware.SessionFrom(r)
	// if they're still in a game, send them back to it
	if gid, err := p.auth.ActiveGame(r.Context(), s.UserID); err == nil && gid != nil {
		http.Redirect(w, r, fmt.Sprintf("/game/%d", *gid), http.StatusSeeOther)
		return
	} else {
		p.render(w, "lobby", pageData{Title: "Lobby", CSRF: s.CSRFToken, UserID: s.UserID, Username: s.Username})
	}
}

// Game shows the game page, but only to the 2 players in that game.
// anyone else (or a bad id) gets sent back to the lobby
func (p *Pages) Game(w http.ResponseWriter, r *http.Request) {
	s := middleware.SessionFrom(r)
	id, ok := pathID(r, "id")
	if !ok {
		http.Redirect(w, r, "/lobby", http.StatusSeeOther)
		return
	} else if isPlayer, err := p.games.IsPlayer(r.Context(), id, s.UserID); err != nil || !isPlayer {
		http.Redirect(w, r, "/lobby", http.StatusSeeOther)
		return
	} else {
		p.render(w, "game", pageData{Title: "Game", CSRF: s.CSRFToken, UserID: s.UserID, Username: s.Username, GameID: id})
	}
}
