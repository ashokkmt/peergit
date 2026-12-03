package main

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"peergit/internal/academic"
	"peergit/internal/campus"
	"peergit/internal/collaboration"
	"peergit/internal/events"
	"peergit/internal/github"
	"peergit/internal/governance"
	"peergit/internal/health"
	"peergit/internal/identity"
	"peergit/internal/media"
	"peergit/internal/notification"
	"peergit/internal/platform/config"
	"peergit/internal/platform/database"
	"peergit/internal/platform/errormanager"
	httpserver "peergit/internal/platform/http"
	"peergit/internal/platform/logging"
	"peergit/internal/platform/storage"
	"peergit/internal/portfolio"
	"peergit/internal/project"
	"peergit/internal/recruitment"
	"peergit/internal/repository"
)

func main() {
	if err := run(); err != nil {
		slog.Error("API server stopped", "error", err)
		os.Exit(1)
	}
}

func run() error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	logger := logging.New(cfg.AppEnv, cfg.LogLevel)
	slog.SetDefault(logger)
	if (cfg.AppEnv == "production" || cfg.AppEnv == "staging") && cfg.ResendWebhookSecret == "" {
		return errors.New("RESEND_WEBHOOK_SECRET is required for the production API")
	}
	errorManager := errormanager.NewManager(logger)
	var pool *pgxpool.Pool
	if cfg.DatabaseURL != "" {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		pool, err = database.Open(ctx, cfg.DatabaseURL, cfg.DatabaseMax)
		cancel()
		if err != nil {
			return err
		}
		defer pool.Close()
	}
	healthHandler := health.NewHandler(errorManager, pool)
	identityHandler := identity.NewHandler(pool, identity.Config{
		GitHubClientID: cfg.GitHubClientID, GitHubClientSecret: cfg.GitHubClientSecret, GitHubRedirectURL: cfg.GitHubRedirectURL,
		GitHubAuthorizeURL: cfg.GitHubAuthorizeURL, GitHubTokenURL: cfg.GitHubTokenURL, GitHubAPIURL: cfg.GitHubAPIURL,
		AppOrigin: cfg.AppOrigin, FacultyOrigin: cfg.FacultyOrigin, AdminOrigin: cfg.AdminOrigin, CookieSecure: cfg.CookieSecure,
		SessionHashKey: cfg.SessionHashKey, MFAEncryptionKey: cfg.MFAEncryptionKey, StaffEmailKey: cfg.VerificationEmailKey,
	}, logger, errorManager)
	campusHandler := campus.NewHandler(pool, identityHandler, cfg.AppOrigin, errorManager, cfg.VerificationHashKey, cfg.VerificationEmailKey)
	var objectStore *storage.Store
	if cfg.ObjectEndpoint != "" {
		objectStore = storage.New(cfg.ObjectEndpoint, cfg.ObjectBucket, cfg.ObjectRegion, cfg.ObjectAccessKey, cfg.ObjectSecretKey)
	}
	mediaHandler := media.NewHandler(pool, objectStore, identityHandler, errorManager)
	projectHandler := project.NewHandler(pool, identityHandler, logger, errorManager)
	recruitmentHandler := recruitment.NewHandler(pool, identityHandler, logger, errorManager)
	cursorKey := cfg.CursorKey
	if len(cursorKey) < 32 {
		derived := sha256.Sum256([]byte("peergit-discovery-cursor:" + cfg.SessionHashKey))
		cursorKey = fmt.Sprintf("%x", derived[:])
	}
	collaborationHandler := collaboration.NewHandler(pool, identityHandler, logger, errorManager, []byte(cursorKey))
	notificationHandler := notification.NewHandler(pool, identityHandler)
	portfolioHandler := portfolio.NewHandler(pool, identityHandler, errorManager)
	academicHandler := academic.NewHandler(pool, identityHandler, errorManager)
	eventHandler := events.NewHandler(pool, identityHandler, errorManager)
	governanceHandler := governance.NewHandler(pool, identityHandler, objectStore, errorManager)
	githubClient := github.New()
	if cfg.GitHubAPIURL != "" {
		githubClient.API = cfg.GitHubAPIURL
	}
	var githubKey []byte
	if cfg.GitHubAppPrivateKey != "" {
		githubKey, err = os.ReadFile(cfg.GitHubAppPrivateKey)
		if err != nil {
			return fmt.Errorf("read GitHub App private key: %w", err)
		}
	}
	repositoryHandler := repository.NewHandler(pool, identityHandler, githubClient, objectStore, repository.AppConfig{
		ID: cfg.GitHubAppID, Slug: cfg.GitHubAppSlug, PrivateKey: githubKey, WebhookSecret: cfg.GitHubWebhookSecret, Origin: cfg.AppOrigin,
		OAuthClientID: cfg.GitHubRepositoryClientID, OAuthClientSecret: cfg.GitHubRepositoryClientSecret, OAuthRedirectURL: cfg.GitHubRepositoryRedirectURL,
		OAuthAuthorizeURL: cfg.GitHubAuthorizeURL, OAuthTokenURL: cfg.GitHubTokenURL, APIURL: cfg.GitHubAPIURL,
		Forge: repository.ForgeConfig{URL: cfg.PBLForgeURL, Owner: cfg.PBLForgeOwner, Token: cfg.PBLForgeToken, WebhookURL: cfg.PBLWebhookURL, WebhookSecret: cfg.PBLWebhookSecret},
	}, logger, errorManager)
	webhookHandler := campus.NewResendWebhookHandler(pool, cfg.ResendWebhookSecret, cfg.VerificationHashKey, logger)
	router := httpserver.NewRouter(healthHandler, logger, errorManager, webhookHandler.Register, identityHandler.Register, campusHandler.Register, mediaHandler.Register, projectHandler.Register, recruitmentHandler.Register, collaborationHandler.Register, notificationHandler.Register, repositoryHandler.Register, portfolioHandler.Register, academicHandler.Register, eventHandler.Register, governanceHandler.Register)

	listener, err := net.Listen("tcp", cfg.HTTPAddr)
	if err != nil {
		return fmt.Errorf("listen on %s: %w", cfg.HTTPAddr, err)
	}
	defer listener.Close()

	server := newHTTPServer(router)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	logger.Info("API server starting",
		"addr", listener.Addr().String(),
	)
	return serve(ctx, server, listener)
}

func newHTTPServer(handler http.Handler) *http.Server {
	return &http.Server{
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       30 * time.Second,
		// SSE responses are long-lived, so WriteTimeout stays unset.
		IdleTimeout:    60 * time.Second,
		MaxHeaderBytes: 1 << 20,
	}
}

func serve(ctx context.Context, server *http.Server, listener net.Listener) error {
	serveResult := make(chan error, 1)
	go func() { serveResult <- server.Serve(listener) }()

	select {
	case err := <-serveResult:
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			return err
		}
		return nil
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := server.Shutdown(shutdownCtx); err != nil {
			return fmt.Errorf("graceful shutdown: %w", err)
		}
		err := <-serveResult
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			return err
		}
		return nil
	}
}
