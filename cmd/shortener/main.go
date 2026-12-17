package main

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	_ "github.com/lib/pq"
	"github.com/mikkims/ya/internal/audit"
	"github.com/mikkims/ya/internal/config"
	appdatabase "github.com/mikkims/ya/internal/database"
	appgzip "github.com/mikkims/ya/internal/gzip"
	"github.com/mikkims/ya/internal/handler"
	"github.com/mikkims/ya/internal/logger"
	"github.com/mikkims/ya/internal/service"
	"github.com/mikkims/ya/internal/storage"
	"github.com/mikkims/ya/migrations"
	"github.com/rs/zerolog"
	"golang.org/x/sync/errgroup"
)

var buildVersion string
var buildDate string
var buildCommit string

func printBuildInfo(w io.Writer) error {
	for _, field := range []struct{ name, value string }{
		{"Build version", buildVersion},
		{"Build date", buildDate},
		{"Build commit", buildCommit},
	} {
		if field.value == "" {
			field.value = "N/A"
		}
		if _, err := fmt.Fprintf(w, "%s: %s\n", field.name, field.value); err != nil {
			return err
		}
	}
	return nil
}

func reportBuildInfo(out, diagnostics io.Writer) {
	if err := printBuildInfo(out); err != nil {
		_, _ = fmt.Fprintf(diagnostics, "print build info: %v\n", err)
	}
}

func main() {
	reportBuildInfo(os.Stdout, os.Stderr)
	cfg, err := config.Load()
	appLogger := zerolog.New(os.Stdout).With().Timestamp().Logger()
	if err != nil {
		appLogger.Error().Err(err).Msg("failed to load configuration")
		return
	}
	key, err := jwtKey(cfg.JWTSecret)
	if err != nil {
		appLogger.Error().Err(err).Msg("invalid JWT configuration")
		return
	}
	if cfg.JWTSecret == "" {
		appLogger.Warn().Msg("temporary JWT key generated; cookies will not survive restart")
	}
	publisher, auditFile, err := buildAudit(cfg, appLogger)
	if err != nil {
		appLogger.Error().Msg("failed to initialize audit")
		return
	}
	var database *sql.DB
	defer func() {
		if err := publisher.Close(context.Background()); err != nil {
			appLogger.Error().Err(err).Msg("audit shutdown incomplete")
		}
		if auditFile != nil {
			if err := auditFile.Close(); err != nil {
				appLogger.Error().Msg("failed to close audit file")
			}
		}
		if database != nil {
			if err := database.Close(); err != nil {
				appLogger.Error().Err(err).Msg("failed to close database")
			}
		}
	}()
	appContext, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM, syscall.SIGQUIT)
	defer stop()
	startupContext, cancelStartup := context.WithTimeout(appContext, 10*time.Second)
	defer cancelStartup()
	urlStorage, db, err := buildStorage(startupContext, cfg, appLogger)
	if err != nil {
		appLogger.Error().Err(err).Msg("failed to initialize storage")
		return
	}
	database = db
	shortenerService := service.NewShortener(urlStorage, service.DeleteOptions{
		BufferSize:    cfg.DeleteBufferSize,
		FlushInterval: cfg.DeleteFlushInterval,
	})
	var pinger handler.Pinger
	if database != nil {
		pinger = database
	}
	router := handler.NewRouterWithAudit(key, cfg.BaseURL, shortenerService, pinger, publisher)
	compressedRouter := appgzip.MiddlewareGzip(appLogger)(router)

	server := &http.Server{
		Addr:    cfg.ServerAddress,
		Handler: logger.Middleware(appLogger)(compressedRouter),
	}
	if cfg.EnableHTTPS {
		server.TLSConfig, err = newTLSConfig(cfg.ServerAddress)
		if err != nil {
			appLogger.Error().Err(err).Msg("failed to initialize HTTPS")
			return
		}
	}
	if err := runServer(appContext, server, shortenerService, cfg.EnableHTTPS); err != nil {
		appLogger.Error().Err(err).Msg("server stopped with error")
	}
}

func runServer(signalCtx context.Context, server *http.Server, shortener *service.Shortener, https bool) error {
	serverDone := make(chan struct{})
	workerDone := make(chan struct{})
	var group errgroup.Group
	group.Go(func() error {
		defer close(serverDone)
		var err error
		if https {
			err = server.ListenAndServeTLS("", "")
		} else {
			err = server.ListenAndServe()
		}
		if errors.Is(err, http.ErrServerClosed) {
			err = nil
		}
		return err
	})
	group.Go(func() error {
		defer close(workerDone)
		return shortener.RunDeleteWorker(context.Background())
	})
	select {
	case <-signalCtx.Done():
	case <-serverDone:
	case <-workerDone:
	}
	shutdownErr := server.Shutdown(context.Background())
	shortener.CloseDeleteInput()
	return errors.Join(group.Wait(), shutdownErr)
}

func jwtKey(secret string) ([]byte, error) {
	if secret != "" {
		if len(secret) < 32 {
			return nil, errors.New("JWT_SECRET must contain at least 32 bytes")
		}
		return []byte(secret), nil
	}
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		return nil, fmt.Errorf("generate JWT key: %w", err)
	}
	return key, nil
}

func buildAudit(cfg *config.Config, appLogger zerolog.Logger) (*audit.Publisher, *audit.File, error) {
	var observers []audit.Observer
	var file *audit.File
	if cfg.AuditFile != "" {
		var err error
		file, err = audit.NewFile(cfg.AuditFile)
		if err != nil {
			return nil, nil, err
		}
		observers = append(observers, file)
	}
	if cfg.AuditURL != "" {
		receiver, err := audit.NewHTTP(cfg.AuditURL)
		if err != nil {
			if file != nil {
				_ = file.Close()
			}
			return nil, nil, err
		}
		observers = append(observers, receiver)
	}
	return audit.NewPublisher(appLogger, observers...), file, nil
}

func buildStorage(ctx context.Context, cfg *config.Config, appLogger zerolog.Logger) (service.URLStorage, *sql.DB, error) {
	if cfg.DatabaseDSN != "" {
		db, err := appdatabase.Open(ctx, "postgres", cfg.DatabaseDSN)
		if err != nil {
			return nil, nil, err
		}
		if err := migrations.Up(db); err != nil {
			_ = db.Close()
			return nil, nil, err
		}
		return storage.NewPostgreSQL(db), db, nil
	}

	if cfg.FileStoragePath != "" {
		fileStorage, err := storage.NewFile(cfg.FileStoragePath, appLogger)
		if err != nil {
			return nil, nil, fmt.Errorf("initialize file storage: %w", err)
		}
		return fileStorage, nil, nil
	}

	return storage.NewMemory(), nil, nil
}
