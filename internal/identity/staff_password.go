package identity

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"peergit/internal/platform/audit"
	"peergit/internal/platform/http/request"
	"peergit/internal/platform/http/response"
	"peergit/internal/platform/jobs"
)

func (h *Handler) setFacultyPassword(w http.ResponseWriter, r *http.Request) {
	if !h.staffOrigin(w, r) {
		return
	}
	if h.pool == nil || len(h.cfg.StaffEmailKey) < 32 {
		h.fail(w, r, http.StatusServiceUnavailable, "identity_unavailable", "password setup is unavailable", nil)
		return
	}
	if !h.rateLimit(w, r, "staff-password", 15) {
		return
	}
	in, err := request.Decode[struct {
		Token    string `json:"token"`
		Password string `json:"password"`
	}](r)
	if err != nil {
		h.err.Handle(w, r, err)
		return
	}
	deny := func() {
		h.fail(w, r, http.StatusBadRequest, "staff_password_link_invalid", "this link has expired or been replaced. Ask your administrator for a new link.", nil)
	}
	if len(in.Token) != 43 {
		deny()
		return
	}
	ctx := r.Context()
	var id, user string
	err = h.pool.QueryRow(ctx, `SELECT id::text,user_id::text FROM staff_password_links
		WHERE token_hash=$1 AND closed_at IS NULL AND expires_at>now()`,
		keyedHash([]byte(h.cfg.StaffEmailKey), []byte("staff-password:"+in.Token))).Scan(&id, &user)
	if errors.Is(err, pgx.ErrNoRows) {
		deny()
		return
	}
	if err != nil {
		h.err.Handle(w, r, err)
		return
	}
	salt, hash, err := makeStaffPassword(in.Password)
	if err != nil {
		h.fail(w, r, http.StatusBadRequest, "staff_password_invalid", "use a password of at least 15 characters and at most 1024 bytes", nil)
		return
	}
	tx, err := h.pool.Begin(ctx)
	if err != nil {
		h.err.Handle(w, r, err)
		return
	}
	defer tx.Rollback(ctx)
	var college, status, purpose, accountType string
	err = tx.QueryRow(ctx, `SELECT COALESCE(u.college_id::text,''),COALESCE(f.status,''),u.account_type
		FROM users u JOIN colleges c ON c.id=u.college_id AND c.status='active'
		LEFT JOIN faculty_profiles f ON f.college_id=c.id AND f.user_id=u.id
		JOIN staff_credentials sc ON sc.user_id=u.id AND NOT sc.platform_admin AND sc.password_hash IS NULL
		WHERE u.id=$1 AND u.status='active' AND
			((u.account_type='faculty' AND NOT sc.campus_admin AND (f.status='active' OR (f.status='suspended' AND u.email_verified_at IS NULL))) OR
			 (u.account_type='campus' AND sc.campus_admin AND EXISTS(SELECT 1 FROM campus_roles cr WHERE cr.user_id=u.id AND cr.college_id=c.id AND cr.role='campus_admin')))
		FOR UPDATE OF u,sc`, user).Scan(&college, &status, &accountType)
	if err == nil {
		err = tx.QueryRow(ctx, `UPDATE staff_password_links SET closed_at=now(),encrypted_token=NULL
			WHERE id=$1 AND user_id=$2 AND closed_at IS NULL AND expires_at>now() RETURNING purpose`, id, user).Scan(&purpose)
	}
	if errors.Is(err, pgx.ErrNoRows) {
		deny()
		return
	}
	if err == nil {
		_, err = tx.Exec(ctx, `UPDATE staff_credentials SET password_salt=$2,password_hash=$3 WHERE user_id=$1`, user, salt, hash)
	}
	if err == nil && purpose == "setup" {
		_, err = tx.Exec(ctx, `UPDATE users SET email_verified_at=now() WHERE id=$1`, user)
		if err == nil && accountType == "faculty" {
			_, err = tx.Exec(ctx, `UPDATE faculty_profiles SET status='active',verified_at=now() WHERE college_id=$1 AND user_id=$2`, college, user)
		}
	}
	if err == nil {
		actorKind := "faculty"
		if accountType == "campus" {
			actorKind = "campus_admin"
		}
		err = audit.Append(ctx, tx, audit.Entry{TenantID: college, ActorID: user,
			Action: actorKind + ".password_" + purpose + "_completed", ResourceType: "user", ResourceID: user, RequestID: r.Header.Get("X-Request-ID")})
	}
	if err == nil {
		err = tx.Commit(ctx)
	}
	if err != nil {
		h.err.Handle(w, r, err)
		return
	}
	response.NoContent(w)
}

// StaffEmailHandler sends encrypted, queued links through the worker's configured provider.
func StaffEmailHandler(pool *pgxpool.Pool, key, facultyOrigin, adminOrigin string, send func(context.Context, string, string, string, string, string) error) jobs.Handler {
	deliver := func(ctx context.Context, claim jobs.Claim) error {
		var payload struct {
			LinkID string `json:"link_id"`
		}
		if err := json.Unmarshal(claim.Payload, &payload); err != nil || payload.LinkID == "" {
			return &jobs.PermanentError{Code: "staff_link_invalid"}
		}
		var encrypted []byte
		var email, purpose, accountType string
		err := pool.QueryRow(ctx, `SELECT l.encrypted_token,u.email_normalized,l.purpose,u.account_type
			FROM staff_password_links l JOIN users u ON u.id=l.user_id AND u.status='active'
			JOIN colleges c ON c.id=u.college_id AND c.status='active'
			WHERE l.id=$1 AND l.job_id=$2 AND l.closed_at IS NULL AND l.expires_at>now() AND l.sent_at IS NULL
				AND l.encrypted_token IS NOT NULL
				AND EXISTS(SELECT 1 FROM jobs j WHERE j.id=$2 AND j.worker=$3 AND j.generation=$4
					AND j.state='running' AND j.lease_until>clock_timestamp())`,
			payload.LinkID, claim.ID, claim.Worker, claim.Generation).Scan(&encrypted, &email, &purpose, &accountType)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		token, err := decryptSecret(staffEmailEncryptionKey(key), encrypted)
		if err != nil {
			return &jobs.PermanentError{Code: "staff_link_unreadable"}
		}
		subject := "Set up your PeerGit faculty account"
		path, role := "/faculty/login", "faculty"
		if accountType == "campus" {
			subject = "Set up your PeerGit college administrator account"
			path, role = "/admin/login", "college administrator"
		}
		if purpose == "reset" {
			subject = "Reset your PeerGit " + role + " password"
		}
		passwordPath := "/faculty/password"
		origin := facultyOrigin
		if accountType == "campus" {
			passwordPath = "/admin/password"
			origin = adminOrigin
		}
		link := strings.TrimRight(origin, "/") + passwordPath + "#" + string(token)
		body := "Your PeerGit " + role + " sign-in address is " + email + ". Open this one-time link to choose your password. Then sign in at " + strings.TrimRight(origin, "/") + path + "."
		if err = send(ctx, payload.LinkID, email, subject, body, link); err != nil {
			var permanent *jobs.PermanentError
			if errors.As(err, &permanent) {
				return &jobs.PermanentError{Code: permanent.Code}
			}
			return errors.New("staff email delivery failed")
		}
		tag, err := pool.Exec(ctx, `UPDATE staff_password_links SET sent_at=now(),encrypted_token=NULL
			WHERE id=$1 AND closed_at IS NULL AND sent_at IS NULL
				AND EXISTS(SELECT 1 FROM jobs j WHERE j.id=$2 AND j.worker=$3 AND j.generation=$4
					AND j.state='running' AND j.lease_until>clock_timestamp())`, payload.LinkID, claim.ID, claim.Worker, claim.Generation)
		if err == nil && tag.RowsAffected() == 0 {
			var stillOpen bool
			err = pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM staff_password_links WHERE id=$1 AND closed_at IS NULL AND sent_at IS NULL)`, payload.LinkID).Scan(&stillOpen)
			if err == nil && stillOpen {
				return jobs.ErrStale
			}
		}
		return err
	}
	return func(ctx context.Context, claim jobs.Claim) (string, error) {
		return "", deliver(ctx, claim)
	}
}

func CleanupStaffPasswordLinks(ctx context.Context, pool *pgxpool.Pool) error {
	_, err := pool.Exec(ctx, `UPDATE staff_password_links SET encrypted_token=NULL
		WHERE encrypted_token IS NOT NULL AND (expires_at<=now()
			OR EXISTS(SELECT 1 FROM jobs WHERE id=job_id AND state='dead'))`)
	return err
}
