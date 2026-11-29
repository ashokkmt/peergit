package governance

import (
	"context"
	"log/slog"

	"github.com/jackc/pgx/v5/pgxpool"
)

func CleanupExpired(ctx context.Context, pool *pgxpool.Pool, logger *slog.Logger) {
	_, err := pool.Exec(ctx, `UPDATE privacy_requests SET export_data=NULL,state='expired',updated_at=now() WHERE request_type='export' AND state='completed' AND download_expires_at<=now() AND export_data IS NOT NULL`)
	if err != nil {
		logger.ErrorContext(ctx, "expired privacy export cleanup failed", "error", err)
	}
	_, err = pool.Exec(ctx, `UPDATE support_access_grants SET state='expired' WHERE state='active' AND expires_at<=now()`)
	if err != nil {
		logger.ErrorContext(ctx, "expired support grant cleanup failed", "error", err)
	}
	_, err = pool.Exec(ctx, `UPDATE institutional_export_grants SET state='expired' WHERE state='approved' AND expires_at<=now()`)
	if err != nil {
		logger.ErrorContext(ctx, "expired institutional export cleanup failed", "error", err)
	}
}
