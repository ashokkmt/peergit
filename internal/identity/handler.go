package identity

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"peergit/internal/platform/audit"
	"peergit/internal/platform/errormanager"
	"peergit/internal/platform/http/request"
	"peergit/internal/platform/http/response"
)

const sessionCookie = "__Host-peergit_session"
const githubStateCookie = "__Host-peergit_github_state"
const termsPolicyVersion = "draft-1"
const privacyPolicyVersion = "draft-1"

type Config struct {
	GitHubClientID, GitHubClientSecret, GitHubRedirectURL, AppOrigin string
	FacultyOrigin, AdminOrigin                                       string
	GitHubAuthorizeURL, GitHubTokenURL, GitHubAPIURL                 string
	SessionHashKey, MFAEncryptionKey                                 string
	StaffEmailKey                                                    string
	CookieSecure                                                     bool
}

type Handler struct {
	pool *pgxpool.Pool
	cfg  Config
	log  *slog.Logger
	err  *errormanager.Manager
}

type Session struct {
	ID, UserID, CollegeID, CollegeName, Email, DisplayName, AccountType string
	Portal                                                              string
	CSRFHash                                                            []byte
	MFAEnabled, CampusAdmin, CollegeAdmin                               bool
	PlatformAdmin, Faculty, PBLCoordinator                              bool
	MFAFresh                                                            bool
	TermsAccepted, PrivacyAccepted                                      bool
}

type sessionKey struct{}

func NewHandler(pool *pgxpool.Pool, cfg Config, logger *slog.Logger, errors *errormanager.Manager) *Handler {
	return &Handler{pool: pool, cfg: cfg, log: logger, err: errors}
}

func (h *Handler) Register(r chi.Router) {
	h.registerStaff(r)
	r.Get("/auth/github", h.startGitHubLogin)
	r.Get("/auth/github/callback", h.githubCallback)
	r.Group(func(private chi.Router) {
		private.Use(h.loadSession)
		private.Get("/session", h.session)
		private.Group(func(student chi.Router) {
			student.Use(h.requirePortal("student"))
			student.Get("/me", h.me)
			student.Patch("/me/profile", h.csrf(h.updateProfile))
		})
		private.Post("/auth/logout", h.csrf(h.logout))
		private.Put("/me/consent", h.csrf(h.updateConsent))
		private.Post("/auth/mfa/enroll", h.csrf(h.enrollMFA))
		private.Post("/auth/mfa/confirm", h.csrf(h.confirmMFA))
		private.Post("/auth/mfa/verify", h.csrf(h.verifyMFA))
		private.Get("/faculty/me", h.requireFaculty(http.HandlerFunc(h.facultyMe)).ServeHTTP)
	})
}

func (h *Handler) Middleware(next http.Handler) http.Handler { return h.loadSession(next) }

func (h *Handler) RequireCSRF(next http.Handler) http.Handler {
	return h.csrf(func(w http.ResponseWriter, r *http.Request) { next.ServeHTTP(w, r) })
}

func (h *Handler) portal(r *http.Request) string {
	host := strings.ToLower(r.Header.Get("X-PeerGit-Portal"))
	if host == "" {
		host = strings.ToLower(r.Host)
	}
	for portal, origin := range map[string]string{"student": h.cfg.AppOrigin, "faculty": h.cfg.FacultyOrigin, "admin": h.cfg.AdminOrigin} {
		if origin != "" {
			u, err := url.Parse(origin)
			if err == nil && strings.EqualFold(u.Host, host) {
				return portal
			}
		}
	}
	return ""
}

func (h *Handler) studentOnly(next http.Handler) http.Handler {
	return h.requirePortal("student")(next)
}

func (h *Handler) StudentOnly(next http.Handler) http.Handler { return h.studentOnly(next) }

func (h *Handler) requirePortal(portal string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			s, ok := CurrentSession(r.Context())
			if !ok {
				h.fail(w, r, http.StatusUnauthorized, "authentication_required", "sign in is required", nil)
				return
			}
			if s.Portal != portal {
				h.fail(w, r, http.StatusForbidden, "portal_forbidden", "this account cannot use this portal", nil)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

func (h *Handler) requireFaculty(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s, ok := CurrentSession(r.Context())
		if !ok {
			h.fail(w, r, http.StatusUnauthorized, "authentication_required", "sign in is required", nil)
			return
		}
		if s.Portal != "faculty" || !s.Faculty {
			h.fail(w, r, http.StatusForbidden, "faculty_required", "faculty access is required", nil)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func CurrentSession(ctx context.Context) (Session, bool) {
	s, ok := ctx.Value(sessionKey{}).(Session)
	return s, ok
}

func (h *Handler) loadSession(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cookie, err := r.Cookie(h.cookieName())
		if err == nil && cookie.Value != "" && h.pool != nil && len(h.cfg.SessionHashKey) >= 32 {
			portal := h.portal(r)
			if portal == "" {
				next.ServeHTTP(w, r)
				return
			}
			tokenHash := keyedHash([]byte(h.cfg.SessionHashKey), []byte(cookie.Value))
			var s Session
			var adminCount int
			var mfaCount int
			var fresh, touchSession bool
			var termsAccepted, privacyAccepted bool
			err = h.pool.QueryRow(r.Context(), `SELECT s.id::text,u.id::text,COALESCE(CASE WHEN c.status='active' AND (staff.faculty OR staff.campus_admin OR EXISTS(
				SELECT 1 FROM campus_verifications v WHERE v.college_id=c.id AND v.user_id=u.id AND v.revoked_at IS NULL AND
				(v.source='administrator_review' OR EXISTS(SELECT 1 FROM campus_emails ce JOIN college_domains d ON d.college_id=ce.college_id AND d.domain=split_part(ce.email_normalized,'@',2) AND d.verified_at IS NOT NULL WHERE ce.id=v.campus_email_id AND ce.verified_at IS NOT NULL))
			)) THEN c.id::text END,''),COALESCE(c.name,''),u.email_normalized,u.display_name,u.account_type,
				s.csrf_hash,
				(SELECT count(*) FROM campus_roles cr WHERE u.account_type='campus' AND cr.college_id=c.id AND cr.user_id=u.id AND cr.role='campus_admin' AND c.status='active' AND (staff.campus_admin OR EXISTS(SELECT 1 FROM campus_verifications v WHERE v.college_id=c.id AND v.user_id=u.id AND v.revoked_at IS NULL))),
				(SELECT count(*) FROM mfa_credentials mc WHERE mc.user_id=u.id AND mc.enabled_at IS NOT NULL),
			COALESCE(s.mfa_verified_at > now()-CASE WHEN s.portal='admin' AND NOT EXISTS(SELECT 1 FROM mfa_credentials mc WHERE mc.user_id=u.id AND mc.enabled_at IS NOT NULL) THEN interval '4 hours' ELSE interval '10 minutes' END,false),
				EXISTS(SELECT 1 FROM consent_records co WHERE co.user_id=u.id AND co.purpose='terms' AND co.policy_version=$2 AND co.revoked_at IS NULL),
				EXISTS(SELECT 1 FROM consent_records co WHERE co.user_id=u.id AND co.purpose='privacy' AND co.policy_version=$3 AND co.revoked_at IS NULL),
				s.last_seen_at < now()-interval '5 minutes', staff.platform_admin, staff.faculty,
				staff.faculty AND EXISTS(SELECT 1 FROM campus_roles cr WHERE cr.college_id=c.id AND cr.user_id=u.id AND cr.role='pbl_coordinator'), staff.campus_admin,s.portal
			FROM sessions s JOIN users u ON u.id=s.user_id
			LEFT JOIN colleges c ON c.id=CASE WHEN s.college_id IS NOT NULL THEN s.college_id ELSE u.college_id END
			CROSS JOIN LATERAL (SELECT
				u.account_type='platform' AND EXISTS(SELECT 1 FROM staff_credentials sc WHERE sc.user_id=u.id AND sc.platform_admin AND sc.password_hash IS NOT NULL) AS platform_admin,
				u.account_type='faculty' AND u.email_verified_at IS NOT NULL AND COALESCE(c.status='active',false)
					AND EXISTS(SELECT 1 FROM staff_credentials sc JOIN faculty_profiles fp ON fp.user_id=sc.user_id
						WHERE sc.user_id=u.id AND sc.password_hash IS NOT NULL AND NOT sc.platform_admin AND fp.college_id=c.id AND fp.status='active') AS faculty
				, u.account_type='campus' AND u.email_verified_at IS NOT NULL AND COALESCE(c.status='active',false)
					AND EXISTS(SELECT 1 FROM staff_credentials sc JOIN campus_roles cr ON cr.user_id=sc.user_id AND cr.college_id=c.id
						WHERE sc.user_id=u.id AND sc.campus_admin AND sc.password_hash IS NOT NULL AND cr.role='campus_admin') AS campus_admin
			) staff
				WHERE s.token_hash=$1 AND s.portal=$4 AND s.expires_at>now() AND u.status='active'
				AND (u.account_type NOT IN ('faculty','platform') OR staff.faculty OR staff.platform_admin OR staff.campus_admin)`, tokenHash, termsPolicyVersion, privacyPolicyVersion, portal).Scan(&s.ID, &s.UserID, &s.CollegeID, &s.CollegeName, &s.Email, &s.DisplayName, &s.AccountType, &s.CSRFHash, &adminCount, &mfaCount, &fresh, &termsAccepted, &privacyAccepted, &touchSession, &s.PlatformAdmin, &s.Faculty, &s.PBLCoordinator, &s.CollegeAdmin, &s.Portal)
			if err == nil {
				s.CampusAdmin, s.MFAEnabled, s.MFAFresh = adminCount > 0, mfaCount > 0, fresh
				s.TermsAccepted, s.PrivacyAccepted = termsAccepted, privacyAccepted
				r = r.WithContext(context.WithValue(r.Context(), sessionKey{}, s))
				if touchSession {
					_, _ = h.pool.Exec(r.Context(), `UPDATE sessions SET last_seen_at=now() WHERE id=$1 AND last_seen_at < now()-interval '5 minutes'`, s.ID)
				}
			} else if !errors.Is(err, pgx.ErrNoRows) {
				h.err.Handle(w, r, err)
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

func (h *Handler) csrf(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		s, ok := CurrentSession(r.Context())
		if !ok {
			h.fail(w, r, http.StatusUnauthorized, "authentication_required", "sign in is required", nil)
			return
		}
		if h.portal(r) != s.Portal {
			h.fail(w, r, http.StatusForbidden, "portal_forbidden", "this account cannot use this portal", nil)
			return
		}
		origin, err := url.Parse(r.Header.Get("Origin"))
		appOrigin, appErr := url.Parse(map[string]string{"student": h.cfg.AppOrigin, "faculty": h.cfg.FacultyOrigin, "admin": h.cfg.AdminOrigin}[s.Portal])
		if err != nil || appErr != nil || origin.Scheme == "" || origin.Host == "" || origin.Scheme+"://"+origin.Host != appOrigin.Scheme+"://"+appOrigin.Host {
			h.fail(w, r, http.StatusForbidden, "origin_rejected", "request origin is not allowed", nil)
			return
		}
		csrf := r.Header.Get("X-CSRF-Token")
		if len(csrf) < 32 || !hmacEqual(s.CSRFHash, keyedHash([]byte(h.cfg.SessionHashKey), []byte(csrf))) {
			h.fail(w, r, http.StatusForbidden, "csrf_rejected", "request could not be verified", nil)
			return
		}
		next(w, r)
	}
}

func insertUser(ctx context.Context, tx pgx.Tx, email, name, accountType, collegeID string) (string, error) {
	base := strings.Split(email, "@")[0]
	var handle strings.Builder
	for _, c := range strings.ToLower(base) {
		if c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '_' {
			handle.WriteRune(c)
		} else if c == '-' || c == '.' {
			handle.WriteRune('_')
		}
	}
	h := strings.Trim(handle.String(), "_")
	if len(h) < 3 {
		h += "_pg"
	}
	if len(h) > 24 {
		h = h[:24]
	}
	for attempt := 0; attempt < 5; attempt++ {
		candidate := h
		if attempt > 0 {
			suffix, err := randomToken(3)
			if err != nil {
				return "", err
			}
			candidate = h + "_" + strings.ReplaceAll(strings.ToLower(suffix), "-", "_")
			if len(candidate) > 30 {
				candidate = candidate[:30]
			}
		}
		var id string
		err := tx.QueryRow(ctx, `INSERT INTO users(college_id,email,email_normalized,display_name,handle,account_type,email_verified_at)
			VALUES(NULLIF($1,'')::uuid,$2,$2,$3,$4,$5,now()) ON CONFLICT(handle) DO NOTHING RETURNING id::text`, collegeID, email, cleanName(name), candidate, accountType).Scan(&id)
		if err == nil {
			return id, nil
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return "", err
		}
	}
	return "", fmt.Errorf("could not allocate a unique user handle")
}

func cleanName(name string) string {
	name = strings.TrimSpace(name)
	if len(name) > 120 {
		name = name[:120]
	}
	if name == "" {
		return "PeerGit member"
	}
	return name
}

func skillSlug(name string) string {
	var base strings.Builder
	separator := false
	for _, c := range name {
		if c >= 'a' && c <= 'z' || c >= '0' && c <= '9' {
			base.WriteRune(c)
			separator = false
		} else if base.Len() > 0 && !separator {
			base.WriteByte('-')
			separator = true
		}
	}
	value := strings.Trim(base.String(), "-")
	if value == "" {
		value = "skill"
	}
	digest := sha256.Sum256([]byte(name))
	return value + "-" + fmt.Sprintf("%x", digest[:3])
}

func (h *Handler) session(w http.ResponseWriter, r *http.Request) {
	s, ok := CurrentSession(r.Context())
	if !ok {
		_ = response.OK(w, map[string]any{"authenticated": false, "portal": h.portal(r), "origins": map[string]string{"student": h.cfg.AppOrigin, "faculty": h.cfg.FacultyOrigin, "admin": h.cfg.AdminOrigin}})
		return
	}
	cookie, err := r.Cookie(h.cookieName())
	if err != nil || cookie.Value == "" {
		h.fail(w, r, http.StatusUnauthorized, "authentication_required", "sign in is required", nil)
		return
	}
	// Derive a stable per-session token so concurrent session reads cannot invalidate
	// another component's in-flight mutation. Only its keyed hash is stored.
	csrf := sessionCSRFToken([]byte(h.cfg.SessionHashKey), cookie.Value)
	campusStatus := "unverified"
	if s.CollegeID != "" {
		campusStatus = "verified"
	} else if s.AccountType == "campus" {
		campusStatus = "inactive"
	} else if s.AccountType == "external" {
		campusStatus = "external"
	}
	w.Header().Set("Cache-Control", "no-store")
	_ = response.OK(w, map[string]any{"authenticated": true, "portal": s.Portal, "origins": map[string]string{"student": h.cfg.AppOrigin, "faculty": h.cfg.FacultyOrigin, "admin": h.cfg.AdminOrigin}, "csrf_token": csrf, "user": map[string]any{"id": s.UserID, "email": s.Email, "display_name": s.DisplayName, "account_type": s.AccountType, "campus_status": campusStatus, "college_id": s.CollegeID, "college_name": s.CollegeName, "campus_admin": s.CampusAdmin, "college_admin": s.CollegeAdmin, "platform_admin": s.PlatformAdmin, "faculty": s.Faculty, "pbl_coordinator": s.PBLCoordinator, "mfa_enabled": s.MFAEnabled, "mfa_verified": s.MFAFresh, "terms_accepted": s.TermsAccepted, "privacy_accepted": s.PrivacyAccepted}})
}

func (h *Handler) facultyMe(w http.ResponseWriter, r *http.Request) {
	s, _ := CurrentSession(r.Context())
	var title string
	var department *string
	err := h.pool.QueryRow(r.Context(), `SELECT f.title,o.name FROM faculty_profiles f LEFT JOIN organizations o ON o.id=f.department_id AND o.college_id=f.college_id AND o.kind='department' WHERE f.user_id=$1 AND f.college_id=$2 AND f.status='active'`, s.UserID, s.CollegeID).Scan(&title, &department)
	if err != nil {
		h.err.Handle(w, r, err)
		return
	}
	_ = response.OK(w, map[string]any{"id": s.UserID, "college_id": s.CollegeID, "college_admin": s.CollegeAdmin, "display_name": s.DisplayName, "email": s.Email, "title": title, "department": department, "pbl_coordinator": s.PBLCoordinator, "mfa_enabled": s.MFAEnabled, "mfa_verified": s.MFAFresh})
}

type academicDetails struct {
	CourseOfStudy string `json:"course_of_study"`
	Year          *int16 `json:"year"`
	Semester      *int16 `json:"semester"`
	Section       string `json:"section"`
}

func (a *academicDetails) valid() bool {
	a.CourseOfStudy = strings.TrimSpace(a.CourseOfStudy)
	a.Section = strings.TrimSpace(a.Section)
	return len(a.CourseOfStudy) <= 120 && len(a.Section) <= 40 &&
		(a.Year == nil || *a.Year >= 1 && *a.Year <= 12) &&
		(a.Semester == nil || *a.Semester >= 1 && *a.Semester <= 24)
}

func (h *Handler) me(w http.ResponseWriter, r *http.Request) {
	s, ok := CurrentSession(r.Context())
	if !ok {
		h.fail(w, r, http.StatusUnauthorized, "authentication_required", "sign in is required", nil)
		return
	}
	var profile json.RawMessage
	var academic academicDetails
	skills := []string{}
	consents := []string{}
	if err := h.pool.QueryRow(r.Context(), `SELECT profile,course_of_study,academic_year,semester,academic_section FROM users WHERE id=$1`, s.UserID).
		Scan(&profile, &academic.CourseOfStudy, &academic.Year, &academic.Semester, &academic.Section); err != nil {
		h.err.Handle(w, r, err)
		return
	}
	rows, err := h.pool.Query(r.Context(), `SELECT sk.name FROM user_skills us JOIN skills sk ON sk.id=us.skill_id WHERE us.user_id=$1 ORDER BY sk.name`, s.UserID)
	if err != nil {
		h.err.Handle(w, r, err)
		return
	}
	defer rows.Close()
	for rows.Next() {
		var name string
		if err = rows.Scan(&name); err != nil {
			h.err.Handle(w, r, err)
			return
		}
		skills = append(skills, name)
	}
	if err = rows.Err(); err != nil {
		h.err.Handle(w, r, err)
		return
	}
	rows, err = h.pool.Query(r.Context(), `SELECT DISTINCT ON(purpose) purpose,granted_at,revoked_at FROM consent_records WHERE user_id=$1 ORDER BY purpose,granted_at DESC`, s.UserID)
	if err != nil {
		h.err.Handle(w, r, err)
		return
	}
	for rows.Next() {
		var purpose string
		var granted time.Time
		var revoked *time.Time
		if err = rows.Scan(&purpose, &granted, &revoked); err != nil {
			rows.Close()
			h.err.Handle(w, r, err)
			return
		}
		if revoked == nil {
			consents = append(consents, purpose)
		}
	}
	if err = rows.Err(); err != nil {
		rows.Close()
		h.err.Handle(w, r, err)
		return
	}
	rows.Close()
	campusStatus := "unverified"
	if s.CollegeID != "" {
		campusStatus = "verified"
	} else if s.AccountType == "campus" {
		campusStatus = "inactive"
	} else if s.AccountType == "external" {
		campusStatus = "external"
	}
	_ = response.OK(w, map[string]any{"id": s.UserID, "college_id": s.CollegeID, "campus_status": campusStatus, "email": s.Email, "display_name": s.DisplayName, "account_type": s.AccountType, "profile": profile, "academic": academic, "skills": skills, "consents": consents, "campus_admin": s.CampusAdmin, "mfa_enabled": s.MFAEnabled})
}

func (h *Handler) updateProfile(w http.ResponseWriter, r *http.Request) {
	s, _ := CurrentSession(r.Context())
	input, err := request.Decode[struct {
		DisplayName   string           `json:"display_name"`
		Bio           string           `json:"bio"`
		Headline      string           `json:"headline"`
		AvatarMediaID string           `json:"avatar_media_id"`
		Skills        []string         `json:"skills"`
		Academic      *academicDetails `json:"academic"`
	}](r)
	if err != nil {
		h.err.Handle(w, r, err)
		return
	}
	input.DisplayName = strings.TrimSpace(input.DisplayName)
	input.Bio = strings.TrimSpace(input.Bio)
	input.Headline = strings.TrimSpace(input.Headline)
	if len(input.DisplayName) < 1 || len(input.DisplayName) > 120 || len(input.Bio) > 2000 || len(input.Headline) > 160 || len(input.Skills) > 30 {
		h.fail(w, r, http.StatusBadRequest, "profile_invalid", "profile fields exceed the allowed limits", nil)
		return
	}
	if input.Academic != nil && (s.CollegeID == "" || !input.Academic.valid()) {
		h.fail(w, r, http.StatusBadRequest, "academic_profile_invalid", "valid academic fields require verified campus access", nil)
		return
	}
	if input.AvatarMediaID != "" {
		var owned bool
		if err := h.pool.QueryRow(r.Context(), `SELECT EXISTS(SELECT 1 FROM media WHERE id=$1 AND owner_user_id=$2 AND scan_status='clean')`, input.AvatarMediaID, s.UserID).Scan(&owned); err != nil {
			h.err.Handle(w, r, err)
			return
		}
		if !owned {
			h.fail(w, r, http.StatusBadRequest, "avatar_not_owned", "profile image must be clean media owned by this account", nil)
			return
		}
	}
	profile, _ := json.Marshal(map[string]string{"bio": input.Bio, "headline": input.Headline, "avatar_media_id": input.AvatarMediaID})
	tx, err := h.pool.Begin(r.Context())
	if err != nil {
		h.err.Handle(w, r, err)
		return
	}
	defer tx.Rollback(r.Context())
	if _, err = tx.Exec(r.Context(), `UPDATE users SET display_name=$2,profile=$3,updated_at=now() WHERE id=$1`, s.UserID, input.DisplayName, profile); err != nil {
		h.err.Handle(w, r, err)
		return
	}
	if academic := input.Academic; academic != nil {
		if _, err = tx.Exec(r.Context(), `UPDATE users SET course_of_study=$3,academic_year=$4,semester=$5,academic_section=$6
			WHERE id=$1 AND college_id=$2`, s.UserID, s.CollegeID, academic.CourseOfStudy, academic.Year, academic.Semester, academic.Section); err != nil {
			h.err.Handle(w, r, err)
			return
		}
	}
	if _, err = tx.Exec(r.Context(), `DELETE FROM user_skills WHERE user_id=$1`, s.UserID); err != nil {
		h.err.Handle(w, r, err)
		return
	}
	seen := map[string]bool{}
	for _, raw := range input.Skills {
		name := strings.TrimSpace(raw)
		if len(name) < 2 || len(name) > 60 {
			h.fail(w, r, http.StatusBadRequest, "skills_invalid", "skill names must be between 2 and 60 characters", nil)
			return
		}
		key := strings.ToLower(name)
		if seen[key] {
			continue
		}
		seen[key] = true
		slug := skillSlug(key)
		_, err = tx.Exec(r.Context(), `INSERT INTO skills(slug,name) VALUES($1,$2) ON CONFLICT(name) DO NOTHING`, slug, name)
		if err != nil {
			h.err.Handle(w, r, err)
			return
		}
		if _, err = tx.Exec(r.Context(), `INSERT INTO user_skills(user_id,skill_id) SELECT $1,id FROM skills WHERE lower(name)=lower($2) ON CONFLICT DO NOTHING`, s.UserID, name); err != nil {
			h.err.Handle(w, r, err)
			return
		}
	}
	if err = tx.Commit(r.Context()); err != nil {
		h.err.Handle(w, r, err)
		return
	}
	_ = response.OK(w, map[string]any{"updated": true})
}

func (h *Handler) updateConsent(w http.ResponseWriter, r *http.Request) {
	s, _ := CurrentSession(r.Context())
	input, err := request.Decode[struct {
		Purpose       string `json:"purpose"`
		PolicyVersion string `json:"policy_version"`
		Granted       bool   `json:"granted"`
	}](r)
	if err != nil {
		h.err.Handle(w, r, err)
		return
	}
	allowed := map[string]bool{"terms": true, "privacy": true, "profile_discovery": true, "portfolio": true, "analytics": true}
	if !allowed[input.Purpose] || input.PolicyVersion == "" || len(input.PolicyVersion) > 40 || input.Purpose == "terms" && input.PolicyVersion != termsPolicyVersion || input.Purpose == "privacy" && input.PolicyVersion != privacyPolicyVersion {
		h.fail(w, r, http.StatusBadRequest, "consent_invalid", "consent request is invalid", nil)
		return
	}
	if !input.Granted && input.Purpose == "portfolio" {
		tx, beginErr := h.pool.Begin(r.Context())
		if beginErr != nil {
			h.err.Handle(w, r, beginErr)
			return
		}
		defer tx.Rollback(r.Context())
		_, err = tx.Exec(r.Context(), `UPDATE consent_records SET revoked_at=now() WHERE user_id=$1 AND purpose='portfolio' AND revoked_at IS NULL`, s.UserID)
		if err == nil {
			_, err = tx.Exec(r.Context(), `UPDATE portfolio_share_grants SET revoked_at=now() WHERE user_id=$1 AND revoked_at IS NULL`, s.UserID)
		}
		if err == nil && s.CollegeID != "" {
			err = audit.Append(r.Context(), tx, audit.Entry{TenantID: s.CollegeID, ActorID: s.UserID, Action: "portfolio.consent.revoked", ResourceType: "portfolio", ResourceID: s.UserID})
		}
		if err == nil {
			err = tx.Commit(r.Context())
		}
	} else if input.Granted {
		_, err = h.pool.Exec(r.Context(), `INSERT INTO consent_records(user_id,purpose,policy_version)
			SELECT $1,$2,$3 WHERE NOT EXISTS(SELECT 1 FROM consent_records WHERE user_id=$1 AND purpose=$2 AND policy_version=$3 AND revoked_at IS NULL)`, s.UserID, input.Purpose, input.PolicyVersion)
	} else {
		_, err = h.pool.Exec(r.Context(), `UPDATE consent_records SET revoked_at=now() WHERE user_id=$1 AND purpose=$2 AND revoked_at IS NULL`, s.UserID, input.Purpose)
	}
	if err != nil {
		h.err.Handle(w, r, err)
		return
	}
	_ = response.OK(w, map[string]any{"updated": true})
}

func (h *Handler) logout(w http.ResponseWriter, r *http.Request) {
	s, _ := CurrentSession(r.Context())
	_, err := h.pool.Exec(r.Context(), `DELETE FROM sessions WHERE id=$1`, s.ID)
	if err != nil {
		h.err.Handle(w, r, err)
		return
	}
	http.SetCookie(w, &http.Cookie{Name: h.cookieName(), Value: "", Path: "/", Expires: time.Unix(1, 0), MaxAge: -1, HttpOnly: true, Secure: h.cfg.CookieSecure, SameSite: http.SameSiteLaxMode})
	response.NoContent(w)
}

func (h *Handler) enrollMFA(w http.ResponseWriter, r *http.Request) {
	s, _ := CurrentSession(r.Context())
	if !h.rateLimit(w, r, "mfa-enroll:"+s.UserID, 5) {
		return
	}
	var alreadyEnabled bool
	if err := h.pool.QueryRow(r.Context(), `SELECT EXISTS(SELECT 1 FROM mfa_credentials WHERE user_id=$1 AND enabled_at IS NOT NULL)`, s.UserID).Scan(&alreadyEnabled); err != nil {
		h.err.Handle(w, r, err)
		return
	}
	if alreadyEnabled && !s.MFAFresh {
		h.fail(w, r, http.StatusForbidden, "mfa_reauthentication_required", "verify your current authenticator before replacing it", nil)
		return
	}
	secret, err := newTOTPSecret()
	if err != nil {
		h.err.Handle(w, r, err)
		return
	}
	encrypted, err := encryptSecret([]byte(h.cfg.MFAEncryptionKey), []byte(secret))
	if err != nil {
		h.err.Handle(w, r, err)
		return
	}
	tx, err := h.pool.Begin(r.Context())
	if err != nil {
		h.err.Handle(w, r, err)
		return
	}
	defer tx.Rollback(r.Context())
	if _, err = tx.Exec(r.Context(), `INSERT INTO mfa_credentials(user_id,encrypted_secret) VALUES($1,$2) ON CONFLICT(user_id) DO UPDATE SET encrypted_secret=EXCLUDED.encrypted_secret,enabled_at=NULL,created_at=now()`, s.UserID, encrypted); err != nil {
		h.err.Handle(w, r, err)
		return
	}
	if _, err = tx.Exec(r.Context(), `DELETE FROM mfa_recovery_codes WHERE user_id=$1`, s.UserID); err != nil {
		h.err.Handle(w, r, err)
		return
	}
	if _, err = tx.Exec(r.Context(), `UPDATE sessions SET mfa_verified_at=NULL WHERE user_id=$1`, s.UserID); err != nil {
		h.err.Handle(w, r, err)
		return
	}
	if err = tx.Commit(r.Context()); err != nil {
		h.err.Handle(w, r, err)
		return
	}
	_ = response.OK(w, map[string]string{"secret": secret, "issuer": "PeerGit", "account": s.Email, "type": "TOTP"})
}

func (h *Handler) confirmMFA(w http.ResponseWriter, r *http.Request) {
	s, _ := CurrentSession(r.Context())
	if !h.rateLimit(w, r, "mfa-confirm:"+s.UserID, 10) {
		return
	}
	input, err := request.Decode[struct {
		Code string `json:"code"`
	}](r)
	if err != nil {
		h.err.Handle(w, r, err)
		return
	}
	if err := h.verifyAuthenticator(r.Context(), s.UserID, input.Code, true); err != nil {
		h.fail(w, r, http.StatusUnauthorized, "mfa_code_invalid", "the authenticator code is invalid", err)
		return
	}
	codes := make([]string, 10)
	for i := range codes {
		raw, e := randomToken(8)
		if e != nil {
			h.err.Handle(w, r, e)
			return
		}
		normalized := strings.ToUpper(strings.TrimRight(strings.ReplaceAll(raw, "-", ""), "_"))
		if len(normalized) > 12 {
			normalized = normalized[:12]
		}
		codes[i] = normalized
	}
	tx, err := h.pool.Begin(r.Context())
	if err != nil {
		h.err.Handle(w, r, err)
		return
	}
	defer tx.Rollback(r.Context())
	if _, err = tx.Exec(r.Context(), `UPDATE mfa_credentials SET enabled_at=COALESCE(enabled_at,now()) WHERE user_id=$1`, s.UserID); err != nil {
		h.err.Handle(w, r, err)
		return
	}
	if _, err = tx.Exec(r.Context(), `DELETE FROM mfa_recovery_codes WHERE user_id=$1`, s.UserID); err != nil {
		h.err.Handle(w, r, err)
		return
	}
	for _, code := range codes {
		hash := keyedHash([]byte(h.cfg.MFAEncryptionKey), []byte(code))
		if _, err = tx.Exec(r.Context(), `INSERT INTO mfa_recovery_codes(user_id,code_hash) VALUES($1,$2)`, s.UserID, hash); err != nil {
			h.err.Handle(w, r, err)
			return
		}
	}
	if _, err = tx.Exec(r.Context(), `UPDATE sessions SET mfa_verified_at=now(),expires_at=LEAST(expires_at,now()+interval '4 hours') WHERE id=$1`, s.ID); err != nil {
		h.err.Handle(w, r, err)
		return
	}
	if err = tx.Commit(r.Context()); err != nil {
		h.err.Handle(w, r, err)
		return
	}
	_ = response.OK(w, map[string]any{"enabled": true, "recovery_codes": codes})
}

func (h *Handler) verifyMFA(w http.ResponseWriter, r *http.Request) {
	s, _ := CurrentSession(r.Context())
	if !h.rateLimit(w, r, "mfa-verify:"+s.UserID, 10) {
		return
	}
	input, err := request.Decode[struct {
		Code string `json:"code"`
	}](r)
	if err != nil {
		h.err.Handle(w, r, err)
		return
	}
	if err := h.verifyAuthenticator(r.Context(), s.UserID, input.Code, false); err != nil {
		hash := keyedHash([]byte(h.cfg.MFAEncryptionKey), []byte(strings.ToUpper(input.Code)))
		tx, e := h.pool.Begin(r.Context())
		if e != nil {
			h.err.Handle(w, r, e)
			return
		}
		defer tx.Rollback(r.Context())
		ct, e := tx.Exec(r.Context(), `UPDATE mfa_recovery_codes SET used_at=now() WHERE user_id=$1 AND code_hash=$2 AND used_at IS NULL AND EXISTS(SELECT 1 FROM mfa_credentials WHERE user_id=$1 AND enabled_at IS NOT NULL)`, s.UserID, hash)
		if e != nil {
			h.err.Handle(w, r, e)
			return
		}
		if ct.RowsAffected() != 1 {
			h.fail(w, r, http.StatusUnauthorized, "mfa_code_invalid", "the authenticator code is invalid", err)
			return
		}
		if _, e = tx.Exec(r.Context(), `UPDATE sessions SET mfa_verified_at=now(),expires_at=LEAST(expires_at,now()+interval '4 hours') WHERE id=$1`, s.ID); e != nil {
			h.err.Handle(w, r, e)
			return
		}
		if e = tx.Commit(r.Context()); e != nil {
			h.err.Handle(w, r, e)
			return
		}
		_ = response.OK(w, map[string]any{"verified": true})
		return
	}
	if _, err := h.pool.Exec(r.Context(), `UPDATE sessions SET mfa_verified_at=now(),expires_at=LEAST(expires_at,now()+interval '4 hours') WHERE id=$1`, s.ID); err != nil {
		h.err.Handle(w, r, err)
		return
	}
	_ = response.OK(w, map[string]any{"verified": true})
}

func (h *Handler) verifyAuthenticator(ctx context.Context, userID, code string, allowPending bool) error {
	var encrypted []byte
	var enabled sql.NullTime
	if err := h.pool.QueryRow(ctx, `SELECT encrypted_secret,enabled_at FROM mfa_credentials WHERE user_id=$1`, userID).Scan(&encrypted, &enabled); err != nil {
		return err
	}
	secret, err := decryptSecret([]byte(h.cfg.MFAEncryptionKey), encrypted)
	if err != nil {
		return err
	}
	if !verifyTOTP(string(secret), code, time.Now().UTC()) {
		return errors.New("invalid time-based code")
	}
	if !enabled.Valid {
		if !allowPending {
			return errors.New("authenticator is not enabled")
		}
	}
	return nil
}

func (h *Handler) cookieName() string {
	if !h.cfg.CookieSecure {
		return "peergit_session"
	}
	return sessionCookie
}
func (h *Handler) setCookie(w http.ResponseWriter, token string, expires time.Time) {
	http.SetCookie(w, &http.Cookie{Name: h.cookieName(), Value: token, Path: "/", Expires: expires, HttpOnly: true, Secure: h.cfg.CookieSecure, SameSite: http.SameSiteLaxMode})
}

func (h *Handler) rateLimit(w http.ResponseWriter, r *http.Request, kind string, limit int) bool {
	return h.rateLimitBucket(w, r, kind+"\x00"+remoteHost(r.RemoteAddr), limit)
}

func (h *Handler) rateLimitBucket(w http.ResponseWriter, r *http.Request, bucket string, limit int) bool {
	key := keyedHash([]byte(h.cfg.SessionHashKey), []byte(bucket))
	var count int
	_, err := h.pool.Exec(r.Context(), `DELETE FROM login_rate_limits WHERE window_started_at < now()-interval '1 day'`)
	if err == nil {
		err = h.pool.QueryRow(r.Context(), `INSERT INTO login_rate_limits(bucket_hash,window_started_at,request_count)
		VALUES($1,now(),1) ON CONFLICT(bucket_hash) DO UPDATE SET
		window_started_at=CASE WHEN login_rate_limits.window_started_at<now()-interval '1 minute' THEN now() ELSE login_rate_limits.window_started_at END,
		request_count=CASE WHEN login_rate_limits.window_started_at<now()-interval '1 minute' THEN 1 ELSE login_rate_limits.request_count+1 END
		RETURNING request_count`, key).Scan(&count)
	}
	if err != nil {
		h.err.Handle(w, r, err)
		return false
	}
	if count > limit {
		w.Header().Set("Retry-After", "60")
		h.fail(w, r, http.StatusTooManyRequests, "rate_limited", "too many sign-in attempts; try again shortly", nil)
		return false
	}
	return true
}

func remoteHost(remoteAddr string) string {
	host, _, err := net.SplitHostPort(remoteAddr)
	if err == nil {
		return host
	}
	return remoteAddr
}

func (h *Handler) fail(w http.ResponseWriter, r *http.Request, status int, code, message string, cause error) {
	h.err.Handle(w, r, errormanager.New(status, code, message, cause))
}
func hmacEqual(a, b []byte) bool {
	return subtle.ConstantTimeCompare(a, b) == 1
}
