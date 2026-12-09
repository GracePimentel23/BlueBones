// api/main.go
//
// Entry point (go run ./api). Loads the config, opens the database, builds
// the services, starts the background cleanup jobs, and starts the HTTP
// server.

// main entry for the bluebones go server (api + pages)
//
//	go run ./api        (run from the project root)
package main

import (
	"context"
	"errors"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"dominoes/api/config"
	"dominoes/api/handlers"
	"dominoes/api/repo"
	"dominoes/api/services"
)

// main loads the config, connects to mysql, builds the services and routes,
// starts the background cleanup loops, then serves until ctrl-c / SIGTERM and
// shuts down cleanly (in-flight requests get 5s to finish)
func main() {
	cfg, err := config.Load(".env")
	if err != nil {
		log.Fatalf("config: %v", err)
	}
	db, err := repo.Open(cfg.DSN())
	if err != nil {
		log.Fatalf("database: %v", err)
	}
	defer db.Close()

	notifier := services.NewNotifier(cfg.ChatURL, cfg.InternalSecret)
	auth := services.NewAuthService(db, cfg)
	lobby := services.NewLobbyService(db, cfg, notifier)
	games := services.NewGameService(db, notifier)
	pages, err := handlers.NewPages(cfg.TemplateDir, auth, games)
	if err != nil {
		log.Fatalf("templates: %v", err)
	}

	handler, err := routes(deps{
		cfg: cfg, auth: auth, lobby: lobby, games: games,
		stats: services.NewStatsService(db), chat: services.NewChatService(db), pages: pages,
	})
	if err != nil {
		log.Fatalf("routes: %v", err)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go lobby.ExpireLoop(ctx)
	go auth.CleanupLoop(ctx)

	srv := &http.Server{
		Addr:              cfg.Addr,
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		IdleTimeout:       120 * time.Second,
		MaxHeaderBytes:    32 << 10,
	}
	go func() {
		log.Printf("Dominoes API listening on %s", cfg.Addr)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatalf("server: %v", err)
		}
	}()

	<-ctx.Done()
	log.Println("shutting down")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	srv.Shutdown(shutdownCtx)
}
