package main

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	identityhttp "room/internal/identity/httpapi"
	identitypg "room/internal/identity/postgres"
	"room/internal/messaging/httpapi"
	"room/internal/messaging/postgres"
)

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

func run() error {
	url := os.Getenv("DATABASE_URL")
	if url == "" {
		return fmt.Errorf("DATABASE_URL not set")
	}
	// Loopback only by default: there is no HTTPS yet, so session cookies would travel in clear text.
	addr := os.Getenv("ADDR")
	if addr == "" {
		addr = "localhost:8080"
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		return fmt.Errorf("create pool: %w", err)
	}
	defer pool.Close()

	pingCtx, cancelPing := context.WithTimeout(ctx, 5*time.Second)
	err = pool.Ping(pingCtx)
	cancelPing()
	if err != nil {
		return fmt.Errorf("ping database: %w", err)
	}
	log.Println("connected to database")

	// API under /api, UI at /. shortcut: "web" is relative to the working directory, so run from the repo root; use go:embed to ship one binary.
	mux := http.NewServeMux()
	identity := identityhttp.New(identitypg.New(pool))
	mux.Handle("/api/auth/", http.StripPrefix("/api", identity))
	mux.Handle("/api/", http.StripPrefix("/api", httpapi.New(postgres.New(pool), identity.UserID)))
	mux.Handle("/", http.FileServer(http.Dir("web")))

	srv := &http.Server{
		Addr:         addr,
		Handler:      mux,
		ReadTimeout:  10 * time.Second,
		WriteTimeout: 10 * time.Second,
		IdleTimeout:  60 * time.Second,
	}
	errc := make(chan error, 1)
	go func() { errc <- srv.ListenAndServe() }()
	log.Printf("listening on %s", addr)

	select {
	case err := <-errc: // failed to start, for example the port is taken
		return err
	case <-ctx.Done():
	}

	log.Println("shutting down")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return srv.Shutdown(shutdownCtx)
}
