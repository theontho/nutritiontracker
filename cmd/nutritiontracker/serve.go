package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/spf13/cobra"

	"github.com/theontho/nutritiontracker/internal/api"
	"github.com/theontho/nutritiontracker/internal/config"
	"github.com/theontho/nutritiontracker/internal/db"
)

func newServeCmd() *cobra.Command {
	var (
		host         string
		port         int
		envFile      string
		dbPath       string
		proxyHeaders bool
	)

	cmd := &cobra.Command{
		Use:   "serve",
		Short: "Run the Nutrition Tracker HTTP API server",
		RunE: func(cmd *cobra.Command, _ []string) error {
			settings, err := config.LoadFromEnv(envFile)
			if err != nil {
				return err
			}
			if dbPath != "" {
				settings.DBPath = dbPath
			}

			ctx := cmd.Context()
			conn, err := db.OpenContext(ctx, settings.DBPath)
			if err != nil {
				return err
			}
			defer func() { _ = conn.Close() }()

			if err := db.InitSchema(ctx, conn, settings.DefaultUserID); err != nil {
				return err
			}
			if err := db.EnsureFTS(ctx, conn); err != nil {
				return err
			}

			srv := api.NewServer(conn, settings, proxyHeaders)
			addr := fmt.Sprintf("%s:%d", host, port)
			httpServer := &http.Server{
				Addr:              addr,
				Handler:           srv,
				ReadHeaderTimeout: 10 * time.Second,
				ReadTimeout:       30 * time.Second,
				WriteTimeout:      60 * time.Second,
				IdleTimeout:       120 * time.Second,
			}

			sigCtx, stop := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
			defer stop()

			errCh := make(chan error, 1)
			go func() {
				log.Printf("Nutrition Tracker server listening on http://%s (db=%s)", addr, settings.DBPath)
				if err := httpServer.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
					errCh <- err
				}
				close(errCh)
			}()

			select {
			case err := <-errCh:
				return err
			case <-sigCtx.Done():
				log.Printf("Shutting down server...")
				shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
				defer cancel()
				return httpServer.Shutdown(shutdownCtx)
			}
		},
	}

	cmd.Flags().StringVar(&host, "host", "127.0.0.1", "Bind host address")
	cmd.Flags().IntVar(&port, "port", 8000, "Bind port")
	cmd.Flags().StringVar(&envFile, "env-file", "", "Optional .env file with NT_* settings")
	cmd.Flags().StringVar(&dbPath, "db", "", "Override SQLite database path (default NT_DB_PATH)")
	cmd.Flags().BoolVar(&proxyHeaders, "proxy-headers", false, "Trust X-Forwarded-For from loopback reverse proxies")
	return cmd
}
