package main

import (
	"context"
	"errors"
	"html"
	"log/slog"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"peergit/internal/campus"
	"peergit/internal/events"
	"peergit/internal/github"
	"peergit/internal/governance"
	"peergit/internal/identity"
	"peergit/internal/notification"
	"peergit/internal/platform/config"
	"peergit/internal/platform/database"
	"peergit/internal/platform/idempotency"
	"peergit/internal/platform/jobs"
	"peergit/internal/platform/logging"
	"peergit/internal/platform/outbox"
	"peergit/internal/platform/storage"
	"peergit/internal/repository"
)

func main() {
	if err := run(); err != nil {
		slog.Error("worker stopped", "error", err)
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
	if cfg.DatabaseURL == "" {
		return errors.New("DATABASE_URL is required for the worker")
	}
	if (cfg.AppEnv == "production" || cfg.AppEnv == "staging") && cfg.ResendAPIKey == "" {
		return errors.New("RESEND_API_KEY is required for the production email worker")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	pool, err := database.Open(ctx, cfg.DatabaseURL, cfg.DatabaseMax)
	cancel()
	if err != nil {
		return err
	}
	defer pool.Close()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	workerName, err := os.Hostname()
	if err != nil {
		return errors.New("cannot determine worker name")
	}
	workerName += "-" + strconv.Itoa(os.Getpid())
	workerCtx, cancelWorker := context.WithCancel(ctx)
	defer cancelWorker()
	results := make(chan error, 9)
	githubClient := github.New()
	if cfg.GitHubAPIURL != "" {
		githubClient.API = cfg.GitHubAPIURL
	}
	var githubKey []byte
	if cfg.GitHubAppPrivateKey != "" {
		githubKey, err = os.ReadFile(cfg.GitHubAppPrivateKey)
		if err != nil {
			return err
		}
	}
	var objectStore *storage.Store
	if cfg.ObjectEndpoint != "" {
		objectStore = storage.New(cfg.ObjectEndpoint, cfg.ObjectBucket, cfg.ObjectRegion, cfg.ObjectAccessKey, cfg.ObjectSecretKey)
	}
	resendSender := campus.NewResendSender(workerResendKey(cfg.AppEnv, cfg.ResendAPIKey))
	defer resendSender.CloseIdleConnections()
	jobHandlers := repository.JobHandlers(pool, githubClient, cfg.GitHubAppID, githubKey, objectStore, logger)
	pblHandlers := repository.PBLJobHandlers(pool, githubClient, cfg.GitHubAppID, githubKey, objectStore, logger,
		repository.ForgeConfig{URL: cfg.PBLForgeURL, Owner: cfg.PBLForgeOwner, Token: cfg.PBLForgeToken, WebhookURL: cfg.PBLWebhookURL, WebhookSecret: cfg.PBLWebhookSecret})
	jobHandlers["campus_verification_email"] = campus.DeliveryHandler(pool, cfg.VerificationEmailKey, campus.MailConfig{Host: cfg.SMTPHost, From: cfg.SMTPFrom, Username: cfg.SMTPUsername, Password: cfg.SMTPPassword, TLSMode: cfg.SMTPTLSMode, Resend: resendSender, SuppressionKey: cfg.VerificationHashKey})
	staffMail := campus.MailConfig{Host: cfg.SMTPHost, From: cfg.SMTPFrom, Username: cfg.SMTPUsername, Password: cfg.SMTPPassword, TLSMode: cfg.SMTPTLSMode}
	sendStaffMail := func(ctx context.Context, deliveryID, to, subject, message, link string) error {
		body, markup := message, "<p>"+html.EscapeString(message)+"</p>"
		if link != "" {
			body += "\n\n" + link
			markup += "<p><a href=\"" + html.EscapeString(link) + "\">Choose password</a></p>"
		}
		if resendSender == nil {
			return campus.SendSMTPNotification(ctx, staffMail, to, subject, body, markup)
		}
		var suppressed bool
		if err := pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM email_suppressions WHERE recipient_key=$1)`, campus.RecipientKey(cfg.VerificationHashKey, to)).Scan(&suppressed); err != nil {
			return err
		}
		if suppressed {
			return &jobs.PermanentError{Code: "staff_recipient_suppressed"}
		}
		_, err := resendSender.SendNotification(ctx, deliveryID, cfg.SMTPFrom, to, subject, body, markup)
		return err
	}
	jobHandlers[identity.StaffEmailJob] = identity.StaffEmailHandler(pool, cfg.VerificationEmailKey, cfg.FacultyOrigin, cfg.AdminOrigin, sendStaffMail)
	jobHandlers[identity.AdminLoginOTPJob] = identity.AdminLoginOTPHandler(pool, cfg.VerificationEmailKey, sendStaffMail)
	notificationMail := notification.Mail{Sender: resendSender, From: cfg.SMTPFrom, AppOrigin: cfg.AppOrigin, SuppressionKey: cfg.VerificationHashKey}
	jobHandlers["notification_email"] = notification.EmailJobHandler(pool, notificationMail, campus.MailConfig{Host: cfg.SMTPHost, From: cfg.SMTPFrom, Username: cfg.SMTPUsername, Password: cfg.SMTPPassword, TLSMode: cfg.SMTPTLSMode, SuppressionKey: cfg.VerificationHashKey})
	jobHandlers["event_submission_verify"] = events.VerifyJob(pool)
	go func() {
		results <- (jobs.Queue{Pool: pool}).RunConcurrentTypes(workerCtx, workerName+"-email", jobHandlers, logger, 2, []string{"campus_verification_email", identity.StaffEmailJob, identity.AdminLoginOTPJob})
	}()
	go func() {
		results <- (jobs.Queue{Pool: pool}).RunConcurrentTypes(workerCtx, workerName+"-general", jobHandlers, logger, 8, []string{"github_webhook", "github_reconcile", "github_overview"})
	}()
	go func() {
		results <- (jobs.Queue{Pool: pool}).RunConcurrentTypes(workerCtx, workerName+"-notification-email", jobHandlers, logger, 1, []string{"notification_email"})
	}()
	go func() {
		results <- (jobs.Queue{Pool: pool}).RunConcurrentTypes(workerCtx, workerName+"-event-submissions", jobHandlers, logger, 1, []string{"event_submission_verify"})
	}()
	taskCount := 9
	if cfg.PBLForgeURL != "" {
		taskCount++
		go func() {
			results <- (jobs.Queue{Pool: pool}).RunConcurrentTypes(workerCtx, workerName+"-pbl", pblHandlers, logger, 1, repository.PBLJobTypes)
		}()
	}
	go func() {
		results <- (outbox.Queue{Pool: pool}).Run(workerCtx, workerName, map[string]outbox.Handler{"project.activity": notification.OutboxHandler(pool, notificationMail)}, logger)
	}()
	go func() { campus.RunDeliveryCleanup(workerCtx, pool, logger); results <- nil }()
	go func() {
		idempotency.RunCleanup(workerCtx, pool, logger)
		results <- nil
	}()
	go func() { notification.RunCleanup(workerCtx, pool, logger); results <- nil }()
	go func() {
		ticker := time.NewTicker(10 * time.Minute)
		defer ticker.Stop()
		for workerCtx.Err() == nil {
			if err := repository.ScheduleReconciliation(workerCtx, pool, logger); err != nil {
				logger.ErrorContext(workerCtx, "repository reconciliation schedule failed", "error", err)
			}
			if cfg.PBLForgeURL != "" {
				if err := repository.SchedulePBLReconciliation(workerCtx, pool, cfg.PBLForgeURL); err != nil {
					logger.ErrorContext(workerCtx, "PBL reconciliation schedule failed", "error", err)
				}
			}
			if err := repository.CleanupExpiredGitHubImports(workerCtx, pool); err != nil {
				logger.ErrorContext(workerCtx, "expired GitHub import cleanup failed", "error", err)
			}
			governance.CleanupExpired(workerCtx, pool, logger)
			if err := identity.CleanupStaffPasswordLinks(workerCtx, pool); err != nil && workerCtx.Err() == nil {
				logger.ErrorContext(workerCtx, "staff password link cleanup failed", "error", err)
			}
			select {
			case <-workerCtx.Done():
				results <- nil
				return
			case <-ticker.C:
			}
		}
		results <- nil
	}()
	for range taskCount {
		if err := <-results; err != nil {
			cancelWorker()
			return err
		}
	}
	return nil
}

func workerResendKey(appEnv, key string) string {
	if appEnv == "staging" || appEnv == "production" {
		return key
	}
	return ""
}
