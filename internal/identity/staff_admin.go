package identity

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"peergit/internal/platform/audit"
	"peergit/internal/platform/http/request"
	"peergit/internal/platform/http/response"
	"peergit/internal/platform/jobs"
)

const StaffEmailJob = "staff_password_email"

var collegeDomainPattern = regexp.MustCompile(`^(?:[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z]{2,63}$`)

func (h *Handler) staffCatalog(w http.ResponseWriter, r *http.Request) {
	s, _ := CurrentSession(r.Context())
	collegeScope := s.CollegeID
	if s.PlatformAdmin {
		collegeScope = ""
	}
	var campuses json.RawMessage
	err := h.pool.QueryRow(r.Context(), `SELECT COALESCE(jsonb_agg(jsonb_build_object(
		'id',c.id,'name',c.name,'departments',COALESCE((SELECT jsonb_agg(jsonb_build_object('id',o.id,'name',o.name) ORDER BY o.name)
			FROM organizations o WHERE o.college_id=c.id AND o.kind='department'),'[]'::jsonb)) ORDER BY c.name,c.id),'[]'::jsonb)
		FROM colleges c WHERE c.status='active' AND ($1='' OR c.id::text=$1)`, collegeScope).Scan(&campuses)
	if err != nil {
		h.err.Handle(w, r, err)
		return
	}
	_ = response.OK(w, map[string]any{"items": campuses})
}

func (h *Handler) listStaff(w http.ResponseWriter, r *http.Request) {
	college := r.URL.Query().Get("college_id")
	s, _ := CurrentSession(r.Context())
	if !s.PlatformAdmin {
		college = s.CollegeID
	}
	var items json.RawMessage
	err := h.pool.QueryRow(r.Context(), `SELECT COALESCE(jsonb_agg(to_jsonb(item) ORDER BY item.display_name,item.id),'[]'::jsonb)
		FROM (SELECT u.id,u.display_name,u.email_normalized AS email,f.title,o.name AS department,
			CASE WHEN u.email_verified_at IS NULL THEN 'invited' WHEN f.status='active' AND sc.password_hash IS NULL THEN 'reset pending' ELSE f.status END AS status,
			EXISTS(SELECT 1 FROM campus_roles cr WHERE cr.college_id=u.college_id AND cr.user_id=u.id AND cr.role='pbl_coordinator') AS coordinator,
			CASE WHEN link.id IS NULL THEN ''
				WHEN link.closed_at IS NOT NULL THEN 'closed'
				WHEN link.expires_at<=now() THEN 'expired'
				WHEN link.sent_at IS NOT NULL THEN 'sent'
				WHEN j.state='dead' THEN 'failed'
				ELSE 'queued' END AS delivery
			FROM users u JOIN staff_credentials sc ON sc.user_id=u.id
			JOIN faculty_profiles f ON f.college_id=u.college_id AND f.user_id=u.id
			LEFT JOIN organizations o ON o.id=f.department_id
			LEFT JOIN LATERAL (SELECT l.* FROM staff_password_links l WHERE l.user_id=u.id ORDER BY l.created_at DESC,l.id DESC LIMIT 1) link ON true
			LEFT JOIN jobs j ON j.id=link.job_id
			WHERE u.account_type='faculty' AND u.status='active' AND u.college_id::text=$1) item`, college).Scan(&items)
	if err != nil {
		h.err.Handle(w, r, err)
		return
	}
	_ = response.OK(w, map[string]any{"items": items})
}

func (h *Handler) createStaff(w http.ResponseWriter, r *http.Request) {
	s, _ := CurrentSession(r.Context())
	in, err := request.Decode[struct {
		Name         string `json:"display_name"`
		Email        string `json:"email"`
		Title        string `json:"title"`
		CollegeID    string `json:"college_id"`
		DepartmentID string `json:"department_id"`
	}](r)
	if err != nil {
		h.err.Handle(w, r, err)
		return
	}
	in.Name, in.Title, in.Email = strings.TrimSpace(in.Name), strings.TrimSpace(in.Title), staffEmail(in.Email)
	if in.Email == "" || len(in.Name) < 1 || len(in.Name) > 120 || len(in.Title) < 2 || len(in.Title) > 120 || (!s.PlatformAdmin && in.CollegeID != s.CollegeID) {
		h.fail(w, r, http.StatusBadRequest, "staff_fields_invalid", "enter a valid name, email and title", nil)
		return
	}
	ctx := r.Context()
	tx, err := h.pool.Begin(ctx)
	if err != nil {
		h.err.Handle(w, r, err)
		return
	}
	defer tx.Rollback(ctx)
	var college string
	err = tx.QueryRow(ctx, `SELECT c.id::text FROM colleges c WHERE c.id::text=$1 AND c.status='active'
		AND EXISTS(SELECT 1 FROM college_domains cd WHERE cd.college_id=c.id AND cd.verified_at IS NOT NULL)
		AND ($2='' OR EXISTS(SELECT 1 FROM organizations o WHERE o.college_id=c.id AND o.kind='department' AND o.id::text=$2))`, in.CollegeID, in.DepartmentID).Scan(&college)
	if errors.Is(err, pgx.ErrNoRows) {
		h.fail(w, r, http.StatusBadRequest, "staff_campus_invalid", "choose an active campus and a department from that campus", nil)
		return
	}
	var id string
	if err == nil {
		id, err = insertUser(ctx, tx, in.Email, in.Name, "faculty", college)
	}
	var databaseErr *pgconn.PgError
	if errors.As(err, &databaseErr) && databaseErr.ConstraintName == "users_email_normalized_key" {
		h.fail(w, r, http.StatusConflict, "staff_email_in_use", "this address already belongs to a PeerGit account", nil)
		return
	}
	if err == nil {
		_, err = tx.Exec(ctx, `UPDATE users SET email_verified_at=NULL WHERE id=$1`, id)
	}
	if err == nil {
		_, err = tx.Exec(ctx, `INSERT INTO faculty_profiles(college_id,user_id,department_id,title,status)
			VALUES($1,$2,NULLIF($3,'')::uuid,$4,'suspended')`, college, id, in.DepartmentID, in.Title)
	}
	if err == nil {
		_, err = tx.Exec(ctx, `INSERT INTO staff_credentials(user_id) VALUES($1)`, id)
	}
	if err == nil {
		err = h.queueStaffPassword(ctx, tx, college, id, s.UserID, "setup")
	}
	if err == nil {
		err = recordStaffAction(ctx, tx, r, s, college, id, "invited")
	}
	if err != nil {
		h.err.Handle(w, r, err)
		return
	}
	_ = response.Created(w, map[string]string{"id": id})
}

func recordStaffAction(ctx context.Context, tx pgx.Tx, r *http.Request, s Session, college, id, action string) error {
	if err := audit.Append(ctx, tx, audit.Entry{TenantID: college, ActorID: s.UserID,
		Action: "faculty." + action, ResourceType: "user", ResourceID: id, RequestID: r.Header.Get("X-Request-ID")}); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (h *Handler) staffAction(w http.ResponseWriter, r *http.Request) {
	s, _ := CurrentSession(r.Context())
	in, err := request.Decode[struct {
		Action string `json:"action"`
	}](r)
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
	var id, college, status string
	var verified bool
	collegeScope := s.CollegeID
	if s.PlatformAdmin {
		collegeScope = ""
	}
	err = tx.QueryRow(ctx, `SELECT u.id::text,u.college_id::text,f.status,u.email_verified_at IS NOT NULL
		FROM users u JOIN colleges c ON c.id=u.college_id AND c.status='active'
		JOIN faculty_profiles f ON f.college_id=c.id AND f.user_id=u.id
		JOIN staff_credentials sc ON sc.user_id=u.id
		WHERE u.id::text=$1 AND u.status='active' AND u.account_type='faculty' AND ($2='' OR u.college_id::text=$2) FOR UPDATE OF u,sc,f`, chi.URLParam(r, "id"), collegeScope).Scan(&id, &college, &status, &verified)
	if errors.Is(err, pgx.ErrNoRows) {
		h.fail(w, r, http.StatusNotFound, "staff_not_found", "faculty account is unavailable", nil)
		return
	}
	if err != nil {
		h.err.Handle(w, r, err)
		return
	}

	switch {
	case in.Action == "resend_setup" && !verified:
		err = h.queueStaffPassword(ctx, tx, college, id, s.UserID, "setup")
	case in.Action == "reset_password" && verified && status == "active":
		_, err = tx.Exec(ctx, `UPDATE staff_credentials SET password_salt=NULL,password_hash=NULL WHERE user_id=$1`, id)
		if err == nil {
			_, err = tx.Exec(ctx, `DELETE FROM sessions WHERE user_id=$1`, id)
		}
		if err == nil {
			err = h.queueStaffPassword(ctx, tx, college, id, s.UserID, "reset")
		}
	case in.Action == "suspend" && verified && status == "active":
		_, err = tx.Exec(ctx, `UPDATE faculty_profiles SET status='suspended' WHERE college_id=$1 AND user_id=$2`, college, id)
		if err == nil {
			_, err = tx.Exec(ctx, `DELETE FROM sessions WHERE user_id=$1`, id)
		}
		if err == nil {
			_, err = tx.Exec(ctx, `UPDATE staff_password_links SET closed_at=now(),encrypted_token=NULL WHERE user_id=$1 AND closed_at IS NULL`, id)
		}
	case in.Action == "reactivate" && verified && status == "suspended":
		_, err = tx.Exec(ctx, `UPDATE faculty_profiles SET status='active' WHERE college_id=$1 AND user_id=$2`, college, id)
	case in.Action == "grant_coordinator" && (status == "active" || !verified):
		_, err = tx.Exec(ctx, `INSERT INTO campus_roles(college_id,user_id,role,granted_by)
			VALUES($1,$2,'pbl_coordinator',$3) ON CONFLICT DO NOTHING`, college, id, s.UserID)
	case in.Action == "revoke_coordinator":
		_, err = tx.Exec(ctx, `DELETE FROM campus_roles WHERE college_id=$1 AND user_id=$2 AND role='pbl_coordinator'`, college, id)
	default:
		h.fail(w, r, http.StatusConflict, "staff_action_unavailable", "this action is unavailable for the current faculty account status", nil)
		return
	}
	if err == nil {
		err = recordStaffAction(ctx, tx, r, s, college, id, in.Action)
	}
	if err != nil {
		h.err.Handle(w, r, err)
		return
	}
	response.NoContent(w)
}

func (h *Handler) queueStaffPassword(ctx context.Context, tx pgx.Tx, college, user, actor, purpose string) error {
	if len(h.cfg.StaffEmailKey) < 32 {
		return errors.New("staff email encryption is unavailable")
	}
	ttl := 24 * time.Hour
	if purpose == "reset" {
		ttl = 30 * time.Minute
	}
	token, err := randomToken(32)
	if err != nil {
		return err
	}
	sealed, err := encryptSecret(staffEmailEncryptionKey(h.cfg.StaffEmailKey), []byte(token))
	if err != nil {
		return err
	}
	expiry := time.Now().UTC().Add(ttl).Truncate(time.Microsecond)
	if _, err = tx.Exec(ctx, `UPDATE staff_password_links SET closed_at=now(),encrypted_token=NULL WHERE user_id=$1 AND closed_at IS NULL`, user); err != nil {
		return err
	}
	var id string
	err = tx.QueryRow(ctx, `INSERT INTO staff_password_links(user_id,purpose,token_hash,encrypted_token,expires_at)
		VALUES($1,$2,$3,$4,$5) RETURNING id::text`, user, purpose, keyedHash([]byte(h.cfg.StaffEmailKey), []byte("staff-password:"+token)), sealed, expiry).Scan(&id)
	if err != nil {
		return err
	}
	payload, err := json.Marshal(map[string]string{"link_id": id})
	if err != nil {
		return err
	}
	jobID, err := jobs.EnqueueTx(ctx, tx, college, actor, StaffEmailJob, id, payload, &expiry)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `UPDATE staff_password_links SET job_id=$2 WHERE id=$1`, id, jobID)
	return err
}

func (h *Handler) listCollegeDomains(w http.ResponseWriter, r *http.Request) {
	s, _ := CurrentSession(r.Context())
	college := r.URL.Query().Get("college_id")
	if !s.PlatformAdmin {
		college = s.CollegeID
	}
	var items json.RawMessage
	err := h.pool.QueryRow(r.Context(), `SELECT COALESCE(jsonb_agg(jsonb_build_object('domain',domain,'verified_at',verified_at) ORDER BY domain),'[]'::jsonb)
		FROM college_domains WHERE college_id::text=$1`, college).Scan(&items)
	if err != nil {
		h.err.Handle(w, r, err)
		return
	}
	_ = response.OK(w, map[string]any{"items": items})
}

func (h *Handler) listDepartments(w http.ResponseWriter, r *http.Request) {
	s, _ := CurrentSession(r.Context())
	college := s.CollegeID
	if s.PlatformAdmin {
		college = r.URL.Query().Get("college_id")
	}
	if (!s.CollegeAdmin && !s.PlatformAdmin) || college == "" {
		h.fail(w, r, http.StatusForbidden, "college_admin_required", "department access is limited to your college", nil)
		return
	}
	var items json.RawMessage
	err := h.pool.QueryRow(r.Context(), `SELECT COALESCE(jsonb_agg(jsonb_build_object('id',id,'name',name,'slug',slug) ORDER BY name,id),'[]'::jsonb) FROM organizations WHERE college_id=$1 AND kind='department'`, college).Scan(&items)
	if err != nil {
		h.err.Handle(w, r, err)
		return
	}
	_ = response.OK(w, map[string]any{"items": items})
}

func (h *Handler) createDepartment(w http.ResponseWriter, r *http.Request) {
	s, _ := CurrentSession(r.Context())
	in, err := request.Decode[struct {
		Name      string `json:"name"`
		Slug      string `json:"slug"`
		CollegeID string `json:"college_id"`
	}](r)
	if err != nil {
		h.err.Handle(w, r, err)
		return
	}
	in.Name, in.Slug = strings.TrimSpace(in.Name), strings.ToLower(strings.TrimSpace(in.Slug))
	if len(in.Name) < 2 || len(in.Name) > 160 || !regexp.MustCompile(`^[a-z0-9]+(?:-[a-z0-9]+)*$`).MatchString(in.Slug) {
		h.fail(w, r, http.StatusBadRequest, "department_invalid", "enter a department name and a lowercase hyphenated slug", nil)
		return
	}
	college := s.CollegeID
	if s.PlatformAdmin {
		college = in.CollegeID
	}
	if (!s.CollegeAdmin && !s.PlatformAdmin) || college == "" || (s.CollegeAdmin && in.CollegeID != "" && in.CollegeID != s.CollegeID) {
		h.fail(w, r, http.StatusForbidden, "college_scope_denied", "department access is limited to your college", nil)
		return
	}
	tx, err := h.pool.Begin(r.Context())
	if err != nil {
		h.err.Handle(w, r, err)
		return
	}
	defer tx.Rollback(r.Context())
	var id string
	err = tx.QueryRow(r.Context(), `INSERT INTO organizations(college_id,kind,slug,name) SELECT id,'department',$2,$3 FROM colleges WHERE id=$1 AND status='active' RETURNING id::text`, college, in.Slug, in.Name).Scan(&id)
	var databaseErr *pgconn.PgError
	if errors.As(err, &databaseErr) && databaseErr.Code == "23505" {
		h.fail(w, r, http.StatusConflict, "department_slug_in_use", "this department slug is already in use at your college", nil)
		return
	}
	if err == nil {
		err = audit.Append(r.Context(), tx, audit.Entry{TenantID: college, ActorID: s.UserID, Action: "department.created", ResourceType: "organization", ResourceID: id, RequestID: r.Header.Get("X-Request-ID")})
	}
	if err == nil {
		err = tx.Commit(r.Context())
	}
	if err != nil {
		h.err.Handle(w, r, err)
		return
	}
	_ = response.Created(w, map[string]string{"id": id, "name": in.Name, "slug": in.Slug})
}

func (h *Handler) addCollegeDomain(w http.ResponseWriter, r *http.Request) {
	s, _ := CurrentSession(r.Context())
	in, err := request.Decode[struct {
		CollegeID string `json:"college_id"`
		Domain    string `json:"domain"`
	}](r)
	if err != nil {
		h.err.Handle(w, r, err)
		return
	}
	in.Domain = strings.ToLower(strings.TrimSpace(strings.TrimSuffix(in.Domain, ".")))
	if len(in.Domain) > 253 || !collegeDomainPattern.MatchString(in.Domain) {
		h.fail(w, r, http.StatusBadRequest, "college_domain_invalid", "enter a valid domain name", nil)
		return
	}
	college := in.CollegeID
	if !s.PlatformAdmin {
		if in.CollegeID != "" && in.CollegeID != s.CollegeID {
			h.fail(w, r, http.StatusForbidden, "college_scope_denied", "domain access is limited to your college", nil)
			return
		}
		college = s.CollegeID
	}
	tx, err := h.pool.Begin(r.Context())
	if err != nil {
		h.err.Handle(w, r, err)
		return
	}
	defer tx.Rollback(r.Context())
	var domain string
	err = tx.QueryRow(r.Context(), `INSERT INTO college_domains(college_id,domain,verified_at)
		SELECT id,$2,now() FROM colleges WHERE id::text=$1 AND status='active'
		ON CONFLICT(college_id,domain) DO UPDATE SET verified_at=COALESCE(college_domains.verified_at,now())
		RETURNING domain`, college, in.Domain).Scan(&domain)
	if err != nil {
		h.fail(w, r, http.StatusConflict, "college_domain_unavailable", "this domain could not be added to the selected college", nil)
		return
	}
	if err = audit.Append(r.Context(), tx, audit.Entry{TenantID: college, ActorID: s.UserID, Action: "college.domain_configured", ResourceType: "college", ResourceID: college, RequestID: r.Header.Get("X-Request-ID"), Details: json.RawMessage(`{"domain":"` + domain + `"}`)}); err == nil {
		err = tx.Commit(r.Context())
	}
	if err != nil {
		h.err.Handle(w, r, err)
		return
	}
	_ = response.Created(w, map[string]string{"domain": domain})
}

func staffEmailEncryptionKey(key string) []byte {
	return []byte("peergit-staff-email:" + key)
}
