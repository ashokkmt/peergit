package identity

import (
	"context"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"net/http"
	"net/mail"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"peergit/internal/platform/audit"
	"peergit/internal/platform/http/request"
	"peergit/internal/platform/http/response"
	"peergit/internal/platform/jobs"
)

const platformAuditTenant = "00000000-0000-0000-0000-000000000000"

func staffEmail(value string) string {
	email := strings.ToLower(strings.TrimSpace(value))
	address, err := mail.ParseAddress(email)
	if err != nil || address.Address != email || len(email) > 254 {
		return ""
	}
	return email
}

func CreateCollege(ctx context.Context, pool *pgxpool.Pool, slug, name string) error {
	slug, name = strings.TrimSpace(slug), strings.TrimSpace(name)
	if slug == "" || name == "" {
		return errors.New("college slug and name are required")
	}
	tag, err := pool.Exec(ctx, `INSERT INTO colleges(slug,name) VALUES($1,$2) ON CONFLICT(slug) DO NOTHING`, slug, name)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return errors.New("college slug already exists")
	}
	return nil
}

// BootstrapCollegeAdmin creates a pending tenant administrator and queues a one-time password setup email.
func BootstrapCollegeAdmin(ctx context.Context, pool *pgxpool.Pool, slug, email, key string) (bool, error) {
	email = staffEmail(email)
	if email == "" || len(key) < 32 {
		return false, errors.New("a valid administrator email and STAFF_EMAIL_ENCRYPTION_KEY are required")
	}
	tx, err := pool.Begin(ctx)
	if err != nil {
		return false, err
	}
	defer tx.Rollback(ctx)
	if _, err = tx.Exec(ctx, `LOCK TABLE staff_credentials IN SHARE ROW EXCLUSIVE MODE`); err != nil {
		return false, err
	}
	var college string
	if err = tx.QueryRow(ctx, `SELECT id::text FROM colleges WHERE slug=$1 AND status='active' FOR UPDATE`, strings.TrimSpace(slug)).Scan(&college); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return false, errors.New("college slug does not identify an active college")
		}
		return false, err
	}
	var id string
	var pending bool
	err = tx.QueryRow(ctx, `SELECT u.id::text,sc.password_hash IS NULL FROM users u JOIN staff_credentials sc ON sc.user_id=u.id
		WHERE u.college_id=$1 AND u.email_normalized=$2 AND sc.campus_admin FOR UPDATE OF u,sc`, college, email).Scan(&id, &pending)
	created := errors.Is(err, pgx.ErrNoRows)
	if err != nil && !created {
		return false, err
	}
	if !created && !pending {
		return false, nil
	}
	if created {
		id, err = insertUser(ctx, tx, email, "College administrator", "campus", college)
		if err != nil {
			return false, err
		}
		if _, err = tx.Exec(ctx, `UPDATE users SET email_verified_at=NULL WHERE id=$1`, id); err != nil {
			return false, err
		}
		if _, err = tx.Exec(ctx, `INSERT INTO campus_roles(college_id,user_id,role) VALUES($1,$2,'campus_admin')`, college, id); err != nil {
			return false, err
		}
		if _, err = tx.Exec(ctx, `INSERT INTO staff_credentials(user_id,campus_admin) VALUES($1,true)`, id); err != nil {
			return false, err
		}
	}
	token, err := randomToken(32)
	if err != nil {
		return false, err
	}
	sealed, err := encryptSecret(staffEmailEncryptionKey(key), []byte(token))
	if err != nil {
		return false, err
	}
	if _, err = tx.Exec(ctx, `UPDATE staff_password_links SET closed_at=now(),encrypted_token=NULL WHERE user_id=$1 AND closed_at IS NULL`, id); err != nil {
		return false, err
	}
	expires := time.Now().UTC().Add(24 * time.Hour).Truncate(time.Microsecond)
	var linkID string
	if err = tx.QueryRow(ctx, `INSERT INTO staff_password_links(user_id,purpose,token_hash,encrypted_token,expires_at)
		VALUES($1,'setup',$2,$3,$4) RETURNING id::text`, id, keyedHash([]byte(key), []byte("staff-password:"+token)), sealed, expires).Scan(&linkID); err != nil {
		return false, err
	}
	payload, err := json.Marshal(map[string]string{"link_id": linkID})
	if err != nil {
		return false, err
	}
	jobID, err := jobs.EnqueueTx(ctx, tx, college, id, StaffEmailJob, linkID, payload, &expires)
	if err != nil {
		return false, err
	}
	if _, err = tx.Exec(ctx, `UPDATE staff_password_links SET job_id=$2 WHERE id=$1`, linkID, jobID); err != nil {
		return false, err
	}
	action := "campus_admin.setup_reissued"
	if created {
		action = "campus_admin.bootstrapped"
	}
	if err = audit.Append(ctx, tx, audit.Entry{TenantID: college, ActorID: id, Action: action, ResourceType: "user", ResourceID: id}); err != nil {
		return false, err
	}
	return true, tx.Commit(ctx)
}

func staffPasswordHash(password string, salt []byte) ([]byte, error) {
	return pbkdf2.Key(sha256.New, password, salt, 600_000, 32)
}

func makeStaffPassword(password string) ([]byte, []byte, error) {
	if !utf8.ValidString(password) || len(password) > 1024 || utf8.RuneCountInString(password) < 15 {
		return nil, nil, errors.New("use a password of at least 15 characters and at most 1024 bytes")
	}
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return nil, nil, err
	}
	hash, err := staffPasswordHash(password, salt)
	return salt, hash, err
}

// BootstrapAdmin serializes first-admin creation across CLI processes.
func BootstrapAdmin(ctx context.Context, pool *pgxpool.Pool, email string, readPassword func() (string, error)) (bool, error) {
	email = staffEmail(email)
	if email == "" {
		return false, errors.New("enter a valid administrator email address")
	}
	tx, err := pool.Begin(ctx)
	if err != nil {
		return false, err
	}
	defer tx.Rollback(ctx)
	if _, err = tx.Exec(ctx, `LOCK TABLE staff_credentials IN SHARE ROW EXCLUSIVE MODE`); err != nil {
		return false, err
	}
	var existing string
	err = tx.QueryRow(ctx, `SELECT u.email_normalized FROM staff_credentials sc JOIN users u ON u.id=sc.user_id WHERE sc.platform_admin`).Scan(&existing)
	if err == nil {
		if existing == email {
			return false, nil
		}
		return false, errors.New("a platform administrator already exists")
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return false, err
	}
	password, err := readPassword()
	if err != nil {
		return false, err
	}
	salt, hash, err := makeStaffPassword(password)
	if err != nil {
		return false, err
	}
	id, err := insertUser(ctx, tx, email, "Platform administrator", "platform", "")
	if err != nil {
		return false, err
	}
	if _, err = tx.Exec(ctx, `INSERT INTO staff_credentials(user_id,platform_admin,password_salt,password_hash) VALUES($1,true,$2,$3)`, id, salt, hash); err != nil {
		return false, err
	}
	if err = audit.Append(ctx, tx, audit.Entry{TenantID: platformAuditTenant, ActorID: id, Action: "platform_admin.bootstrapped", ResourceType: "user", ResourceID: id}); err != nil {
		return false, err
	}
	return true, tx.Commit(ctx)
}

func (h *Handler) registerStaff(r chi.Router) {
	r.Post("/auth/faculty/login", h.staffLogin("faculty"))
	r.Post("/auth/admin/login", h.staffLogin("admin"))
	r.Post("/auth/admin/login/verify", h.verifyAdminLoginOTP)
	r.Post("/auth/faculty/password", h.setFacultyPassword)
	r.Group(func(admin chi.Router) {
		admin.Use(h.Middleware, h.requireAdmin)
		admin.Get("/admin/faculty/catalog", h.staffCatalog)
		admin.Get("/admin/faculty", h.listStaff)
		admin.With(h.RequireCSRF).Post("/admin/faculty", h.createStaff)
		admin.With(h.RequireCSRF).Post("/admin/faculty/{id}/actions", h.staffAction)
		admin.Get("/admin/domains", h.listCollegeDomains)
		admin.With(h.RequireCSRF).Post("/admin/domains", h.addCollegeDomain)
		admin.Get("/admin/departments", h.listDepartments)
		admin.With(h.RequireCSRF).Post("/admin/departments", h.createDepartment)
	})
}

func (h *Handler) staffOrigin(w http.ResponseWriter, r *http.Request) bool {
	w.Header().Set("Cache-Control", "no-store")
	portal := h.portal(r)
	want := map[string]string{"student": h.cfg.AppOrigin, "faculty": h.cfg.FacultyOrigin, "admin": h.cfg.AdminOrigin}[portal]
	if portal != "" && r.Header.Get("Origin") == strings.TrimRight(want, "/") {
		return true
	}
	h.fail(w, r, http.StatusForbidden, "origin_rejected", "request could not be verified", nil)
	return false
}

func (h *Handler) staffLogin(kind string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !h.staffOrigin(w, r) {
			return
		}
		portal := "faculty"
		if kind == "admin" {
			portal = "admin"
		}
		if h.portal(r) != portal {
			h.fail(w, r, http.StatusForbidden, "portal_forbidden", "use the matching staff sign-in portal", nil)
			return
		}
		if h.pool == nil || len(h.cfg.SessionHashKey) < 32 {
			h.fail(w, r, http.StatusServiceUnavailable, "identity_unavailable", "staff sign-in is unavailable", nil)
			return
		}
		in, err := request.Decode[struct {
			Email    string `json:"email"`
			Password string `json:"password"`
		}](r)
		if err != nil {
			h.err.Handle(w, r, err)
			return
		}
		email := staffEmail(in.Email)
		if !h.rateLimit(w, r, "staff-login", 25) || !h.rateLimitBucket(w, r, "staff-login-account:"+kind+":"+email, 8) {
			return
		}
		deny := func() {
			h.fail(w, r, http.StatusUnauthorized, "staff_sign_in_failed", "check your email and password", nil)
		}
		if email == "" || len(in.Password) > 1024 {
			deny()
			return
		}
		ctx := r.Context()
		var id, college string
		var salt, hash []byte
		eligible := `u.account_type='faculty' AND u.status='active' AND NOT sc.platform_admin AND NOT sc.campus_admin AND sc.password_hash IS NOT NULL
			AND u.email_verified_at IS NOT NULL AND EXISTS(SELECT 1 FROM colleges c WHERE c.id=u.college_id AND c.status='active')
			AND EXISTS(SELECT 1 FROM faculty_profiles f WHERE f.user_id=u.id AND f.college_id=u.college_id AND f.status='active')`
		if kind == "admin" {
			eligible = `u.status='active' AND sc.password_hash IS NOT NULL AND (
				(sc.platform_admin AND u.account_type='platform') OR
				(sc.campus_admin AND u.account_type='campus' AND u.email_verified_at IS NOT NULL
					AND EXISTS(SELECT 1 FROM colleges c WHERE c.id=u.college_id AND c.status='active')
					AND EXISTS(SELECT 1 FROM campus_roles cr WHERE cr.user_id=u.id AND cr.college_id=u.college_id AND cr.role='campus_admin')))`
		}
		err = h.pool.QueryRow(ctx, `SELECT u.id::text,COALESCE(u.college_id::text,''),sc.password_salt,sc.password_hash
			FROM users u JOIN staff_credentials sc ON sc.user_id=u.id WHERE u.email_normalized=$1 AND `+eligible, email).Scan(&id, &college, &salt, &hash)
		if errors.Is(err, pgx.ErrNoRows) {
			_, _ = staffPasswordHash(in.Password, make([]byte, 16))
			deny()
			return
		}
		if err != nil {
			h.err.Handle(w, r, err)
			return
		}
		candidate, err := staffPasswordHash(in.Password, salt)
		if err != nil || subtle.ConstantTimeCompare(candidate, hash) != 1 {
			deny()
			return
		}
		if kind == "admin" {
			var mfaEnabled bool
			if err = h.pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM mfa_credentials WHERE user_id=$1 AND enabled_at IS NOT NULL)`, id).Scan(&mfaEnabled); err != nil {
				h.err.Handle(w, r, err)
				return
			}
			if !mfaEnabled {
				if !h.rateLimitBucket(w, r, "admin-login-otp:"+id, 8) {
					return
				}
				challengeID, err := h.queueAdminLoginOTP(ctx, id, college)
				if err != nil {
					h.err.Handle(w, r, err)
					return
				}
				_ = response.JSON(w, http.StatusAccepted, map[string]string{"challenge_id": challengeID, "email": email})
				return
			}
		}
		token, err := randomToken(32)
		if err != nil {
			h.err.Handle(w, r, err)
			return
		}
		expires := time.Now().UTC().Add(12 * time.Hour)
		key := []byte(h.cfg.SessionHashKey)
		tx, err := h.pool.Begin(ctx)
		if err != nil {
			h.err.Handle(w, r, err)
			return
		}
		defer tx.Rollback(ctx)
		var current string
		err = tx.QueryRow(ctx, `SELECT u.id::text FROM users u JOIN staff_credentials sc ON sc.user_id=u.id
			WHERE u.id=$1 AND sc.password_hash=$2 AND `+eligible+` FOR UPDATE OF u,sc`, id, hash).Scan(&current)
		if errors.Is(err, pgx.ErrNoRows) {
			deny()
			return
		}
		if err == nil {
			_, err = tx.Exec(ctx, `INSERT INTO sessions(user_id,college_id,portal,token_hash,csrf_hash,expires_at)
				VALUES($1,NULLIF($2,'')::uuid,$3,$4,$5,$6)`, id, college, portal, keyedHash(key, []byte(token)), keyedHash(key, []byte(sessionCSRFToken(key, token))), expires)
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
}

func (h *Handler) requireAdmin(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		s, ok := CurrentSession(r.Context())
		if !ok {
			h.fail(w, r, http.StatusUnauthorized, "authentication_required", "sign in is required", nil)
			return
		}
		if s.Portal != "admin" || (!s.PlatformAdmin && !s.CollegeAdmin) || !s.MFAFresh {
			h.fail(w, r, http.StatusForbidden, "college_admin_required", "verify your administrator sign-in", nil)
			return
		}
		next.ServeHTTP(w, r)
	})
}
