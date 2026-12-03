package identity

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"peergit/internal/platform/http/request"
	"peergit/internal/platform/http/response"
	"peergit/internal/platform/jobs"
)

const AdminLoginOTPJob = "admin_login_otp_email"

func (h *Handler) queueAdminLoginOTP(ctx context.Context, userID, collegeID string) (string, error) {
	if len(h.cfg.StaffEmailKey) < 32 {
		return "", errors.New("administrator email verification is unavailable")
	}
	n, err := rand.Int(rand.Reader, big.NewInt(1_000_000))
	if err != nil {
		return "", err
	}
	code := fmt.Sprintf("%06d", n.Int64())
	encrypted, err := encryptSecret(staffEmailEncryptionKey(h.cfg.StaffEmailKey), []byte(code))
	if err != nil {
		return "", err
	}
	tx, err := h.pool.Begin(ctx)
	if err != nil {
		return "", err
	}
	defer tx.Rollback(ctx)
	if _, err = tx.Exec(ctx, `UPDATE admin_login_challenges SET used_at=now(),encrypted_code=NULL WHERE user_id=$1 AND used_at IS NULL`, userID); err != nil {
		return "", err
	}
	expires := time.Now().UTC().Add(10 * time.Minute)
	var id string
	err = tx.QueryRow(ctx, `INSERT INTO admin_login_challenges(user_id,code_hash,encrypted_code,expires_at)
		VALUES($1,$2,$3,$4) RETURNING id::text`, userID, keyedHash([]byte(h.cfg.StaffEmailKey), []byte("admin-login-otp:"+code)), encrypted, expires).Scan(&id)
	if err != nil {
		return "", err
	}
	tenant := collegeID
	if tenant == "" {
		tenant = platformAuditTenant
	}
	payload, _ := json.Marshal(map[string]string{"challenge_id": id})
	jobID, err := jobs.EnqueueTx(ctx, tx, tenant, userID, AdminLoginOTPJob, id, payload, &expires)
	if err != nil {
		return "", err
	}
	if _, err = tx.Exec(ctx, `UPDATE admin_login_challenges SET job_id=$2 WHERE id=$1`, id, jobID); err != nil {
		return "", err
	}
	if err = tx.Commit(ctx); err != nil {
		return "", err
	}
	return id, nil
}

func (h *Handler) verifyAdminLoginOTP(w http.ResponseWriter, r *http.Request) {
	if !h.staffOrigin(w, r) || h.portal(r) != "admin" {
		return
	}
	if h.pool == nil || len(h.cfg.SessionHashKey) < 32 || len(h.cfg.StaffEmailKey) < 32 {
		h.fail(w, r, http.StatusServiceUnavailable, "identity_unavailable", "administrator sign-in is unavailable", nil)
		return
	}
	in, err := request.Decode[struct {
		ChallengeID string `json:"challenge_id"`
		Code        string `json:"code"`
	}](r)
	if err != nil {
		h.err.Handle(w, r, err)
		return
	}
	if !h.rateLimit(w, r, "admin-login-otp-verify", 20) || !h.rateLimitBucket(w, r, "admin-login-otp-challenge:"+in.ChallengeID, 8) {
		return
	}
	if len(in.ChallengeID) != 36 || len(in.Code) != 6 {
		h.fail(w, r, http.StatusUnauthorized, "admin_sign_in_failed", "the sign-in code is invalid or expired", nil)
		return
	}
	token, err := randomToken(32)
	if err != nil {
		h.err.Handle(w, r, err)
		return
	}
	ctx := r.Context()
	tx, err := h.pool.Begin(ctx)
	if err != nil {
		h.err.Handle(w, r, err)
		return
	}
	defer tx.Rollback(ctx)
	var userID, collegeID string
	var expected []byte
	err = tx.QueryRow(ctx, `SELECT ch.user_id::text,COALESCE(u.college_id::text,''),ch.code_hash
		FROM admin_login_challenges ch JOIN users u ON u.id=ch.user_id
		JOIN staff_credentials sc ON sc.user_id=u.id
		WHERE ch.id=$1 AND ch.used_at IS NULL AND ch.sent_at IS NOT NULL AND ch.expires_at>now() AND ch.attempts<8
			AND u.status='active' AND sc.password_hash IS NOT NULL AND ((sc.platform_admin AND u.account_type='platform') OR
			(sc.campus_admin AND u.account_type='campus' AND u.email_verified_at IS NOT NULL AND
			 EXISTS(SELECT 1 FROM colleges c WHERE c.id=u.college_id AND c.status='active') AND
			 EXISTS(SELECT 1 FROM campus_roles cr WHERE cr.user_id=u.id AND cr.college_id=u.college_id AND cr.role='campus_admin')))
			AND NOT EXISTS(SELECT 1 FROM mfa_credentials mc WHERE mc.user_id=u.id AND mc.enabled_at IS NOT NULL)
		FOR UPDATE OF ch,u,sc`, in.ChallengeID).Scan(&userID, &collegeID, &expected)
	if errors.Is(err, pgx.ErrNoRows) {
		h.fail(w, r, http.StatusUnauthorized, "admin_sign_in_failed", "the sign-in code is invalid or expired", nil)
		return
	}
	if err != nil {
		h.err.Handle(w, r, err)
		return
	}
	provided := keyedHash([]byte(h.cfg.StaffEmailKey), []byte("admin-login-otp:"+in.Code))
	if !hmacEqual(expected, provided) {
		if _, err = tx.Exec(ctx, `UPDATE admin_login_challenges SET attempts=attempts+1 WHERE id=$1`, in.ChallengeID); err == nil {
			err = tx.Commit(ctx)
		}
		if err != nil {
			h.err.Handle(w, r, err)
			return
		}
		h.fail(w, r, http.StatusUnauthorized, "admin_sign_in_failed", "the sign-in code is invalid or expired", nil)
		return
	}
	expires := time.Now().UTC().Add(4 * time.Hour)
	if _, err = tx.Exec(ctx, `UPDATE admin_login_challenges SET used_at=now(),encrypted_code=NULL WHERE id=$1`, in.ChallengeID); err == nil {
		_, err = tx.Exec(ctx, `INSERT INTO sessions(user_id,college_id,portal,token_hash,csrf_hash,mfa_verified_at,expires_at)
			VALUES($1,NULLIF($2,'')::uuid,'admin',$3,$4,now(),$5)`, userID, collegeID,
			keyedHash([]byte(h.cfg.SessionHashKey), []byte(token)), keyedHash([]byte(h.cfg.SessionHashKey), []byte(sessionCSRFToken([]byte(h.cfg.SessionHashKey), token))), expires)
	}
	if err == nil {
		err = tx.Commit(ctx)
	}
	if err != nil {
		h.err.Handle(w, r, err)
		return
	}
	h.setCookie(w, token, expires)
	response.NoContent(w)
}

// AdminLoginOTPHandler delivers short-lived administrator login codes using the configured email provider.
func AdminLoginOTPHandler(pool *pgxpool.Pool, key string, send func(context.Context, string, string, string, string, string) error) jobs.Handler {
	return func(ctx context.Context, claim jobs.Claim) (string, error) {
		var payload struct {
			ChallengeID string `json:"challenge_id"`
		}
		if err := json.Unmarshal(claim.Payload, &payload); err != nil || payload.ChallengeID == "" {
			return "", &jobs.PermanentError{Code: "admin_login_challenge_invalid"}
		}
		var encrypted []byte
		var email string
		err := pool.QueryRow(ctx, `SELECT ch.encrypted_code,u.email_normalized FROM admin_login_challenges ch
			JOIN users u ON u.id=ch.user_id AND u.status='active'
			WHERE ch.id=$1 AND ch.job_id=$2 AND ch.used_at IS NULL AND ch.expires_at>now() AND ch.sent_at IS NULL
				AND ch.encrypted_code IS NOT NULL AND EXISTS(SELECT 1 FROM jobs j WHERE j.id=$2 AND j.worker=$3 AND j.generation=$4
					AND j.state='running' AND j.lease_until>clock_timestamp())`, payload.ChallengeID, claim.ID, claim.Worker, claim.Generation).Scan(&encrypted, &email)
		if errors.Is(err, pgx.ErrNoRows) {
			return "", nil
		}
		if err != nil {
			return "", err
		}
		code, err := decryptSecret(staffEmailEncryptionKey(key), encrypted)
		if err != nil {
			return "", &jobs.PermanentError{Code: "admin_login_code_unreadable"}
		}
		message := "Your PeerGit administrator sign-in code is " + string(code) + ". It expires in 10 minutes. If you did not request this code, ignore this email."
		if err = send(ctx, payload.ChallengeID, email, "Your PeerGit administrator sign-in code", message, ""); err != nil {
			var permanent *jobs.PermanentError
			if errors.As(err, &permanent) {
				return "", &jobs.PermanentError{Code: permanent.Code}
			}
			return "", errors.New("administrator sign-in email delivery failed")
		}
		tag, err := pool.Exec(ctx, `UPDATE admin_login_challenges SET sent_at=now(),encrypted_code=NULL
			WHERE id=$1 AND used_at IS NULL AND sent_at IS NULL AND EXISTS(SELECT 1 FROM jobs j WHERE j.id=$2 AND j.worker=$3
				AND j.generation=$4 AND j.state='running' AND j.lease_until>clock_timestamp())`, payload.ChallengeID, claim.ID, claim.Worker, claim.Generation)
		if err == nil && tag.RowsAffected() == 0 {
			var open bool
			err = pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM admin_login_challenges WHERE id=$1 AND used_at IS NULL AND sent_at IS NULL)`, payload.ChallengeID).Scan(&open)
			if err == nil && open {
				return "", jobs.ErrStale
			}
		}
		return "", err
	}
}
