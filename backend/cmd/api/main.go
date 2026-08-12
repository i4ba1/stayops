package main

import (
	"context"
	"log/slog"
	"net/http"
	"os"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stayops/backend/internal/httpapi"
	"github.com/stayops/backend/internal/reservation"
)

func main() {
	databaseURL := os.Getenv("DATABASE_URL")
	if databaseURL == "" {
		slog.Error("DATABASE_URL is required")
		os.Exit(1)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	pool, err := pgxpool.New(ctx, databaseURL)
	if err != nil || pool.Ping(ctx) != nil {
		slog.Error("database unavailable", "error", err)
		os.Exit(1)
	}
	defer pool.Close()
	address := os.Getenv("HTTP_ADDR")
	if address == "" { address = ":8080" }
	server := http.Server{Addr: address, Handler: httpapi.NewRouter(pool, reservation.NewService(pool, os.Getenv("GUEST_TOKEN_SECRET"))), ReadHeaderTimeout: 5 * time.Second}
	slog.Info("stayops api listening", "address", address)
	if err := server.ListenAndServe(); err != nil && err != http.ErrServerClosed { slog.Error("serve", "error", err) }
}
