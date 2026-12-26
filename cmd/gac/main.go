// Command gac runs the gac authorization service.
//
// Configuration comes from environment variables: GAC_HTTP_PORT (default 8080) and
// GAC_DATABASE_URL (required). At startup gac connects to PostgreSQL, applies pending schema
// migrations, then serves HTTP until it receives SIGINT or SIGTERM.
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	authzapp "github.com/shodo/gac/internal/authz/app"
	authzhttp "github.com/shodo/gac/internal/authz/http"
	authzpostgres "github.com/shodo/gac/internal/authz/infra/postgres"
	"github.com/shodo/gac/internal/health/app"
	healthhttp "github.com/shodo/gac/internal/health/http"
	"github.com/shodo/gac/internal/platform/config"
	"github.com/shodo/gac/internal/platform/postgres"
)

const (
	shutdownTimeout   = 10 * time.Second
	readHeaderTimeout = 5 * time.Second
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	code := run(ctx, os.LookupEnv, os.Stderr)
	stop()
	os.Exit(code)
}

// run starts gac and blocks until ctx is done. It returns the process exit code.
func run(ctx context.Context, lookupEnv func(string) (string, bool), stderr io.Writer) int {
	logger := slog.New(slog.NewJSONHandler(stderr, nil))
	if err := serve(ctx, lookupEnv, logger); err != nil {
		logger.Error("gac stopped", "error", err)
		return 1
	}
	return 0
}

func serve(ctx context.Context, lookupEnv func(string) (string, bool), logger *slog.Logger) error {
	cfg, err := config.Load(lookupEnv)
	if err != nil {
		return fmt.Errorf("configuration: %w", err)
	}

	pool, err := postgres.Open(ctx, cfg.DatabaseURL())
	if err != nil {
		return fmt.Errorf("%s: %w", config.EnvDatabaseURL, err)
	}
	defer pool.Close()

	applied, err := postgres.Migrate(ctx, pool)
	if err != nil {
		return err
	}
	logger.Info("database schema up to date", "migrations_applied", applied)

	readiness, err := app.NewCheckReadiness(pool, app.DefaultCheckTimeout)
	if err != nil {
		return err
	}
	resourceRepository, err := authzpostgres.NewResourceRepository(pool)
	if err != nil {
		return err
	}
	getResource, err := authzapp.NewGetResource(resourceRepository)
	if err != nil {
		return err
	}
	listResources, err := authzapp.NewListResources(resourceRepository)
	if err != nil {
		return err
	}
	addResource, err := authzapp.NewAddResource(resourceRepository)
	if err != nil {
		return err
	}
	deleteResource, err := authzapp.NewDeleteResource(resourceRepository)
	if err != nil {
		return err
	}
	resourceAttributesRepository, err := authzpostgres.NewResourceAttributesRepository(pool)
	if err != nil {
		return err
	}
	getResourceAttributes, err := authzapp.NewGetResourceAttributes(resourceAttributesRepository)
	if err != nil {
		return err
	}
	updateResourceAttributes, err := authzapp.NewUpdateResourceAttributes(resourceAttributesRepository)
	if err != nil {
		return err
	}
	mux := http.NewServeMux()
	healthhttp.NewHandler(readiness, logger).Register(mux)
	authzhttp.NewResourceHandler(getResource, listResources, addResource, deleteResource, logger).Register(mux)
	authzhttp.NewResourceAttributesHandler(getResourceAttributes, updateResourceAttributes, logger).Register(mux)

	listener, err := net.Listen("tcp", net.JoinHostPort("", strconv.Itoa(cfg.HTTPPort())))
	if err != nil {
		return fmt.Errorf("listening on port %d: %w", cfg.HTTPPort(), err)
	}
	server := &http.Server{
		Handler:           mux,
		ReadHeaderTimeout: readHeaderTimeout,
		ErrorLog:          slog.NewLogLogger(logger.Handler(), slog.LevelError),
	}

	serveErr := make(chan error, 1)
	go func() { serveErr <- server.Serve(listener) }()
	logger.Info("gac listening", "port", cfg.HTTPPort())

	select {
	case err := <-serveErr:
		return fmt.Errorf("serving HTTP: %w", err)
	case <-ctx.Done():
	}

	logger.Info("shutting down")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancel()
	if err := server.Shutdown(shutdownCtx); err != nil {
		return fmt.Errorf("shutting down HTTP server: %w", err)
	}
	if err := <-serveErr; err != nil && !errors.Is(err, http.ErrServerClosed) {
		return fmt.Errorf("serving HTTP: %w", err)
	}
	return nil
}
