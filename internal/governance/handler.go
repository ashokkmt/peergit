package governance

import (
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"peergit/internal/identity"
	"peergit/internal/platform/audit"
	"peergit/internal/platform/errormanager"
	"peergit/internal/platform/http/request"
	"peergit/internal/platform/http/response"
	"peergit/internal/platform/storage"
)

var privacyDeletionClasses = []string{"profile", "activity", "media", "portfolio", "backup"}

type Handler struct {
	pool  *pgxpool.Pool
	auth  *identity.Handler
	store *storage.Store
	err   *errormanager.Manager
}

func NewHandler(pool *pgxpool.Pool, auth *identity.Handler, store *storage.Store, errors *errormanager.Manager) *Handler {
	return &Handler{pool: pool, auth: auth, store: store, err: errors}
}

func (h *Handler) Register(r chi.Router) {
	r.Group(func(api chi.Router) {
		api.Use(h.auth.Middleware)
		api.Get("/admin/governance/cases", h.listCases)
		api.With(h.auth.RequireCSRF).Post("/admin/governance/cases/{id}/decision", h.decideCase)
		api.With(h.auth.RequireCSRF).Post("/governance/cases/{id}/appeals", h.createAppeal)
		api.Get("/me/governance/cases", h.myCases)
		api.Get("/governance/cases/{id}/events", h.caseEvents)
		api.Get("/admin/governance/appeals", h.listAppeals)
		api.With(h.auth.RequireCSRF).Post("/admin/governance/appeals/{id}/decision", h.decideAppeal)
		api.Get("/campus/reports/summary", h.reportSummary)
		api.With(h.auth.RequireCSRF).Post("/campus/reports/export-grants", h.requestExportGrant)
		api.Get("/campus/reports/export-grants", h.listExportGrants)
		api.With(h.auth.RequireCSRF).Post("/admin/campus/reports/export-grants/{id}/decision", h.decideExportGrant)
		api.Get("/campus/reports/export-grants/{id}.csv", h.downloadCampusExport)
		api.Get("/admin/governance/incidents", h.listIncidents)
		api.Get("/admin/governance/incidents/{id}/events", h.incidentEvents)
		api.With(h.auth.RequireCSRF).Post("/admin/governance/incidents", h.createIncident)
		api.With(h.auth.RequireCSRF).Patch("/admin/governance/incidents/{id}", h.updateIncident)
		api.Get("/me/privacy-requests", h.listPrivacyRequests)
		api.With(h.auth.RequireCSRF).Post("/me/privacy-requests", h.createPrivacyRequest)
		api.Get("/me/privacy-requests/{id}/download", h.downloadPrivacyExport)
		api.Get("/admin/governance/privacy-requests", h.listDeletionRequests)
		api.With(h.auth.RequireCSRF).Post("/admin/governance/privacy-requests/{id}/decision", h.decideDeletionRequest)
		api.With(h.auth.RequireCSRF).Post("/admin/governance/privacy-requests/{id}/execute", h.executeDeletionRequest)
		api.With(h.auth.RequireCSRF).Post("/admin/governance/privacy-requests/{id}/replay", h.replayDeletionRequest)
		api.Get("/admin/governance/support-grants", h.listSupportGrants)
		api.With(h.auth.RequireCSRF).Post("/admin/governance/support-grants", h.requestSupportGrant)
		api.With(h.auth.RequireCSRF).Post("/admin/governance/support-grants/{id}/decision", h.decideSupportGrant)
		api.Get("/admin/governance/support-grants/{id}/resource", h.readSupportResource)
	})
}

func (h *Handler) session(w http.ResponseWriter, r *http.Request, admin, moderator bool) (identity.Session, bool) {
	s, ok := identity.CurrentSession(r.Context())
	if !ok {
		h.fail(w, r, http.StatusUnauthorized, "authentication_required", "sign in is required", nil)
		return s, false
	}
	if s.CollegeID == "" || !s.TermsAccepted || !s.PrivacyAccepted {
		h.fail(w, r, http.StatusForbidden, "campus_access_required", "active campus verification and current consent are required", nil)
		return s, false
	}
	var isModerator bool
	if err := h.pool.QueryRow(r.Context(), `SELECT EXISTS(SELECT 1 FROM campus_roles WHERE college_id=$1 AND user_id=$2 AND role='moderator')`, s.CollegeID, s.UserID).Scan(&isModerator); err != nil {
		h.err.Handle(w, r, err)
		return s, false
	}
	if (admin && !s.CampusAdmin) || (moderator && !isModerator && !s.CampusAdmin) {
		h.fail(w, r, http.StatusForbidden, "governance_scope_required", "this governance action is outside your campus role", nil)
		return s, false
	}
	if admin && !s.MFAFresh || moderator && (!s.MFAEnabled || !s.MFAFresh) {
		h.fail(w, r, http.StatusForbidden, "fresh_mfa_required", "verify your administrator sign-in or moderator authenticator before this governance action", nil)
		return s, false
	}
	return s, true
}

func (h *Handler) listCases(w http.ResponseWriter, r *http.Request) {
	s, ok := h.session(w, r, false, true)
	if !ok {
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	rows, err := h.pool.Query(r.Context(), `SELECT c.id::text,c.source_type,c.source_report_id::text,COALESCE(u.display_name,'Unavailable'),COALESCE(u.handle,''),c.state,COALESCE(c.decision,''),
		CASE c.source_type WHEN 'project' THEN (SELECT reason FROM project_content_reports pr WHERE pr.id=c.source_report_id)
		WHEN 'message' THEN (SELECT reason FROM message_reports mr WHERE mr.id=c.source_report_id)
		WHEN 'campus_test' THEN COALESCE((SELECT r.details FROM project_content_reports r WHERE r.id=c.source_report_id AND r.college_id=c.college_id AND r.project_id IS NULL),'Report unavailable')
		ELSE 'other' END,
		CASE c.source_type WHEN 'project' THEN (SELECT details FROM project_content_reports pr WHERE pr.id=c.source_report_id)
		WHEN 'message' THEN (SELECT details FROM message_reports mr WHERE mr.id=c.source_report_id)
		WHEN 'campus_test' THEN COALESCE((SELECT CASE r.test_comment_kind WHEN 'reply' THEN 'Testing reply' WHEN 'feedback' THEN 'Testing feedback' ELSE 'Testing post' END FROM project_content_reports r WHERE r.id=c.source_report_id AND r.college_id=c.college_id AND r.project_id IS NULL),'Report unavailable')
		ELSE 'General mentorship was retired.' END,c.created_at::text
		FROM moderation_cases c LEFT JOIN users u ON u.id=c.subject_user_id AND u.college_id=c.college_id
		WHERE c.college_id=$1 ORDER BY CASE c.state WHEN 'open' THEN 0 WHEN 'reviewing' THEN 1 ELSE 2 END,c.created_at,c.id LIMIT 200`, s.CollegeID)
	if err != nil {
		h.err.Handle(w, r, err)
		return
	}
	defer rows.Close()
	items := []map[string]any{}
	for rows.Next() {
		var id, kind, reportID, name, handle, state, decision, reason, details, created string
		if err = rows.Scan(&id, &kind, &reportID, &name, &handle, &state, &decision, &reason, &details, &created); err != nil {
			h.err.Handle(w, r, err)
			return
		}
		items = append(items, map[string]any{"id": id, "source_type": kind, "report_id": reportID, "subject": name, "handle": handle, "state": state, "decision": decision, "reason": reason, "details": details, "created_at": created})
	}
	if err = rows.Err(); err != nil {
		h.err.Handle(w, r, err)
		return
	}
	_ = response.OK(w, map[string]any{"items": items})
}

func (h *Handler) decideCase(w http.ResponseWriter, r *http.Request) {
	s, ok := h.session(w, r, false, true)
	if !ok {
		return
	}
	in, err := request.Decode[struct {
		Decision string `json:"decision"`
		Reason   string `json:"reason"`
	}](r)
	if err != nil {
		h.err.Handle(w, r, err)
		return
	}
	in.Reason = strings.TrimSpace(in.Reason)
	if (in.Decision != "hide_content" && in.Decision != "no_action") || len(in.Reason) < 5 || len(in.Reason) > 1000 {
		h.fail(w, r, http.StatusBadRequest, "case_decision_invalid", "choose hide_content or no_action and provide a reason", nil)
		return
	}
	ctx := r.Context()
	tx, err := h.pool.Begin(ctx)
	if err != nil {
		h.err.Handle(w, r, err)
		return
	}
	defer tx.Rollback(ctx)
	var source, reportID, subject string
	err = tx.QueryRow(ctx, `SELECT source_type,source_report_id::text,COALESCE(subject_user_id::text,'') FROM moderation_cases WHERE id=$1 AND college_id=$2 AND state IN ('open','reviewing') FOR UPDATE`, chi.URLParam(r, "id"), s.CollegeID).Scan(&source, &reportID, &subject)
	if err == pgx.ErrNoRows {
		h.fail(w, r, http.StatusNotFound, "case_not_found", "open moderation case was not found", nil)
		return
	}
	if err != nil {
		h.err.Handle(w, r, err)
		return
	}
	if in.Decision == "hide_content" {
		if !s.CampusAdmin {
			h.fail(w, r, http.StatusForbidden, "content_action_requires_admin", "only a campus administrator can hide reported content", nil)
			return
		}
		if source != "project" && source != "campus_test" {
			h.fail(w, r, http.StatusConflict, "content_action_unavailable", "reported messages require a separate privacy review before removal", nil)
			return
		}
		var previousState string
		var hiddenAt time.Time
		if source == "campus_test" {
			previousState = "visible"
			hiddenAt = time.Now().UTC().Truncate(time.Microsecond)
			err = updateTestModeration(ctx, tx, reportID, s.CollegeID, nil, &hiddenAt)
		} else {
			var targetType, targetID string
			err = tx.QueryRow(ctx, `SELECT CASE WHEN update_id IS NOT NULL THEN 'update' WHEN comment_id IS NOT NULL THEN 'comment' WHEN discussion_id IS NOT NULL THEN 'discussion' ELSE 'task' END,
				COALESCE(update_id,comment_id,discussion_id,task_id)::text FROM project_content_reports WHERE id=$1 AND college_id=$2`, reportID, s.CollegeID).Scan(&targetType, &targetID)
			if err != nil {
				h.err.Handle(w, r, err)
				return
			}
			switch targetType {
			case "update":
				previousState = "visible"
				err = tx.QueryRow(ctx, `UPDATE project_updates SET deleted_at=now() WHERE id=$1 AND college_id=$2 AND deleted_at IS NULL RETURNING deleted_at`, targetID, s.CollegeID).Scan(&hiddenAt)
			case "comment":
				previousState = "visible"
				err = tx.QueryRow(ctx, `UPDATE project_comments SET deleted_at=now() WHERE id=$1 AND college_id=$2 AND deleted_at IS NULL RETURNING deleted_at`, targetID, s.CollegeID).Scan(&hiddenAt)
			case "discussion":
				err = tx.QueryRow(ctx, `UPDATE project_discussions SET status='hidden',updated_at=now(),version=version+1 WHERE id=$1 AND college_id=$2 AND status IN ('open','locked') RETURNING status`, targetID, s.CollegeID).Scan(&previousState)
				hiddenAt = time.Now().UTC()
			default:
				err = pgx.ErrNoRows
			}
		}
		if err != nil {
			if err == pgx.ErrNoRows {
				h.fail(w, r, http.StatusConflict, "content_action_unavailable", "reported content is unavailable or already hidden", nil)
			} else {
				h.err.Handle(w, r, err)
			}
			return
		}
		if _, err = tx.Exec(ctx, `UPDATE moderation_cases SET hidden_at=$2,previous_target_state=$3 WHERE id=$1`, chi.URLParam(r, "id"), hiddenAt, previousState); err != nil {
			h.err.Handle(w, r, err)
			return
		}
	}
	state := "dismissed"
	if in.Decision == "hide_content" {
		state = "actioned"
	}
	if _, err = tx.Exec(ctx, `UPDATE moderation_cases SET state=$2,decision=$3,decision_reason=$4,decided_by=$5,decided_at=now() WHERE id=$1`, chi.URLParam(r, "id"), state, in.Decision, in.Reason, s.UserID); err != nil {
		h.err.Handle(w, r, err)
		return
	}
	if _, err = tx.Exec(ctx, `INSERT INTO moderation_case_events(case_id,college_id,actor_id,action,reason) VALUES($1,$2,$3,$4,$5)`, chi.URLParam(r, "id"), s.CollegeID, s.UserID, in.Decision, in.Reason); err != nil {
		h.err.Handle(w, r, err)
		return
	}
	if err = audit.Append(ctx, tx, audit.Entry{TenantID: s.CollegeID, ActorID: s.UserID, Action: "moderation.case." + in.Decision, ResourceType: "moderation_case", ResourceID: chi.URLParam(r, "id")}); err != nil {
		h.err.Handle(w, r, err)
		return
	}
	if err = tx.Commit(ctx); err != nil {
		h.err.Handle(w, r, err)
		return
	}
	_ = response.OK(w, map[string]any{"id": chi.URLParam(r, "id"), "subject_user_id": subject, "state": state, "decision": in.Decision})
}

func (h *Handler) createAppeal(w http.ResponseWriter, r *http.Request) {
	s, ok := h.session(w, r, false, false)
	if !ok {
		return
	}
	in, err := request.Decode[struct {
		Reason string `json:"reason"`
	}](r)
	if err != nil {
		h.err.Handle(w, r, err)
		return
	}
	in.Reason = strings.TrimSpace(in.Reason)
	if len(in.Reason) < 10 || len(in.Reason) > 2000 {
		h.fail(w, r, http.StatusBadRequest, "appeal_invalid", "provide an appeal between 10 and 2000 characters", nil)
		return
	}
	ctx := r.Context()
	tx, err := h.pool.Begin(ctx)
	if err != nil {
		h.err.Handle(w, r, err)
		return
	}
	defer tx.Rollback(ctx)
	var id string
	err = tx.QueryRow(ctx, `INSERT INTO moderation_appeals(case_id,college_id,appellant_id,reason)
		SELECT c.id,c.college_id,$3,$4 FROM moderation_cases c WHERE c.id=$1 AND c.college_id=$2 AND c.subject_user_id=$3 AND c.state='actioned'
		ON CONFLICT(case_id,appellant_id) DO NOTHING RETURNING id::text`, chi.URLParam(r, "id"), s.CollegeID, s.UserID, in.Reason).Scan(&id)
	if err == pgx.ErrNoRows {
		h.fail(w, r, http.StatusConflict, "appeal_unavailable", "an appeal is unavailable for this case", nil)
		return
	}
	if err != nil {
		h.err.Handle(w, r, err)
		return
	}
	if _, err = tx.Exec(ctx, `INSERT INTO moderation_case_events(case_id,college_id,actor_id,action,reason) VALUES($1,$2,$3,'appeal_submitted',$4)`, chi.URLParam(r, "id"), s.CollegeID, s.UserID, in.Reason); err != nil {
		h.err.Handle(w, r, err)
		return
	}
	if err = audit.Append(ctx, tx, audit.Entry{TenantID: s.CollegeID, ActorID: s.UserID, Action: "moderation.appeal.submitted", ResourceType: "moderation_appeal", ResourceID: id}); err != nil {
		h.err.Handle(w, r, err)
		return
	}
	if err = tx.Commit(ctx); err != nil {
		h.err.Handle(w, r, err)
		return
	}
	_ = response.Created(w, map[string]string{"id": id, "state": "pending"})
}

func (h *Handler) myCases(w http.ResponseWriter, r *http.Request) {
	s, ok := identity.CurrentSession(r.Context())
	if !ok {
		h.fail(w, r, http.StatusUnauthorized, "authentication_required", "sign in is required", nil)
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	if s.CollegeID == "" {
		_ = response.OK(w, map[string]any{"items": []any{}})
		return
	}
	rows, err := h.pool.Query(r.Context(), `SELECT c.id::text,c.state,COALESCE(c.decision,''),c.decision_reason,c.decided_at::text,COALESCE(a.id::text,''),COALESCE(a.state,'') FROM moderation_cases c LEFT JOIN moderation_appeals a ON a.case_id=c.id AND a.appellant_id=$2 WHERE c.college_id=$1 AND c.subject_user_id=$2 AND c.state IN ('actioned','dismissed') ORDER BY c.created_at DESC,c.id DESC LIMIT 50`, s.CollegeID, s.UserID)
	if err != nil {
		h.err.Handle(w, r, err)
		return
	}
	defer rows.Close()
	items := []map[string]string{}
	for rows.Next() {
		var id, state, decision, reason, decided, appealID, appealState string
		if err = rows.Scan(&id, &state, &decision, &reason, &decided, &appealID, &appealState); err != nil {
			h.err.Handle(w, r, err)
			return
		}
		items = append(items, map[string]string{"id": id, "state": state, "decision": decision, "reason": reason, "decided_at": decided, "appeal_id": appealID, "appeal_state": appealState})
	}
	if err = rows.Err(); err != nil {
		h.err.Handle(w, r, err)
		return
	}
	_ = response.OK(w, map[string]any{"items": items})
}

func (h *Handler) caseEvents(w http.ResponseWriter, r *http.Request) {
	s, ok := identity.CurrentSession(r.Context())
	if !ok {
		h.fail(w, r, http.StatusUnauthorized, "authentication_required", "sign in is required", nil)
		return
	}
	if s.CollegeID == "" {
		h.fail(w, r, http.StatusForbidden, "campus_access_required", "campus access is required", nil)
		return
	}
	if !s.TermsAccepted || !s.PrivacyAccepted {
		h.fail(w, r, http.StatusForbidden, "policy_consent_required", "current policy consent is required", nil)
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	var allowed bool
	err := h.pool.QueryRow(r.Context(), `SELECT EXISTS(SELECT 1 FROM moderation_cases c WHERE c.id=$1 AND c.college_id=$2 AND (c.subject_user_id=$3 OR $4 OR EXISTS(SELECT 1 FROM campus_roles cr WHERE cr.college_id=c.college_id AND cr.user_id=$3 AND cr.role='moderator')))`, chi.URLParam(r, "id"), s.CollegeID, s.UserID, s.CampusAdmin).Scan(&allowed)
	if err != nil {
		h.err.Handle(w, r, err)
		return
	}
	if !allowed {
		h.fail(w, r, http.StatusNotFound, "case_not_found", "case was not found", nil)
		return
	}
	rows, err := h.pool.Query(r.Context(), `SELECT action,reason,created_at::text FROM moderation_case_events WHERE case_id=$1 AND college_id=$2 ORDER BY created_at,id`, chi.URLParam(r, "id"), s.CollegeID)
	if err != nil {
		h.err.Handle(w, r, err)
		return
	}
	defer rows.Close()
	items := []map[string]string{}
	for rows.Next() {
		var action, reason, created string
		if err = rows.Scan(&action, &reason, &created); err != nil {
			h.err.Handle(w, r, err)
			return
		}
		items = append(items, map[string]string{"action": action, "reason": reason, "created_at": created})
	}
	if err = rows.Err(); err != nil {
		h.err.Handle(w, r, err)
		return
	}
	_ = response.OK(w, map[string]any{"items": items})
}

func (h *Handler) listAppeals(w http.ResponseWriter, r *http.Request) {
	s, ok := h.session(w, r, false, true)
	if !ok {
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	rows, err := h.pool.Query(r.Context(), `SELECT a.id::text,a.case_id::text,u.display_name,a.reason,a.state,a.review_reason,a.created_at::text FROM moderation_appeals a JOIN users u ON u.id=a.appellant_id AND u.college_id=a.college_id WHERE a.college_id=$1 ORDER BY a.created_at,a.id LIMIT 200`, s.CollegeID)
	if err != nil {
		h.err.Handle(w, r, err)
		return
	}
	defer rows.Close()
	items := []map[string]string{}
	for rows.Next() {
		var id, caseID, name, reason, state, review, created string
		if err = rows.Scan(&id, &caseID, &name, &reason, &state, &review, &created); err != nil {
			h.err.Handle(w, r, err)
			return
		}
		items = append(items, map[string]string{"id": id, "case_id": caseID, "appellant": name, "reason": reason, "state": state, "review_reason": review, "created_at": created})
	}
	if err = rows.Err(); err != nil {
		h.err.Handle(w, r, err)
		return
	}
	_ = response.OK(w, map[string]any{"items": items})
}

func (h *Handler) decideAppeal(w http.ResponseWriter, r *http.Request) {
	s, ok := h.session(w, r, true, false)
	if !ok {
		return
	}
	in, err := request.Decode[struct {
		Decision string `json:"decision"`
		Reason   string `json:"reason"`
	}](r)
	if err != nil {
		h.err.Handle(w, r, err)
		return
	}
	in.Reason = strings.TrimSpace(in.Reason)
	if (in.Decision != "upheld" && in.Decision != "reversed") || len(in.Reason) < 5 || len(in.Reason) > 1000 {
		h.fail(w, r, http.StatusBadRequest, "appeal_decision_invalid", "choose upheld or reversed and provide a reason", nil)
		return
	}
	ctx := r.Context()
	tx, err := h.pool.Begin(ctx)
	if err != nil {
		h.err.Handle(w, r, err)
		return
	}
	defer tx.Rollback(ctx)
	var caseID string
	err = tx.QueryRow(ctx, `UPDATE moderation_appeals SET state=$2,reviewer_id=$3,review_reason=$4,reviewed_at=now() WHERE id=$1 AND college_id=$5 AND state='pending' RETURNING case_id::text`, chi.URLParam(r, "id"), in.Decision, s.UserID, in.Reason, s.CollegeID).Scan(&caseID)
	if err == pgx.ErrNoRows {
		h.fail(w, r, http.StatusNotFound, "appeal_not_found", "pending appeal was not found", nil)
		return
	}
	if err != nil {
		h.err.Handle(w, r, err)
		return
	}
	if _, err = tx.Exec(ctx, `INSERT INTO moderation_case_events(case_id,college_id,actor_id,action,reason) VALUES($1,$2,$3,'appeal_decided',$4)`, caseID, s.CollegeID, s.UserID, in.Reason); err != nil {
		h.err.Handle(w, r, err)
		return
	}
	if in.Decision == "reversed" {
		var source, reportID, previousState string
		var hiddenAt *time.Time
		err = tx.QueryRow(ctx, `SELECT source_type,source_report_id::text,COALESCE(previous_target_state,''),hidden_at FROM moderation_cases WHERE id=$1 AND college_id=$2 AND decision='hide_content'`, caseID, s.CollegeID).Scan(&source, &reportID, &previousState, &hiddenAt)
		if err != nil {
			h.fail(w, r, http.StatusConflict, "appeal_reversal_unavailable", "this case has no restorable content action", err)
			return
		}
		if source == "campus_test" {
			if hiddenAt == nil || updateTestModeration(ctx, tx, reportID, s.CollegeID, hiddenAt, nil) != nil {
				h.fail(w, r, http.StatusConflict, "appeal_reversal_unavailable", "content changed after moderation and was not restored", nil)
				return
			}
		}
		if source == "project" && hiddenAt != nil {
			var targetType, targetID string
			err = tx.QueryRow(ctx, `SELECT CASE WHEN update_id IS NOT NULL THEN 'update' WHEN comment_id IS NOT NULL THEN 'comment' WHEN discussion_id IS NOT NULL THEN 'discussion' ELSE 'task' END,
				COALESCE(update_id,comment_id,discussion_id,task_id)::text FROM project_content_reports WHERE id=$1 AND college_id=$2`, reportID, s.CollegeID).Scan(&targetType, &targetID)
			if err == nil {
				var tag pgconn.CommandTag
				switch targetType {
				case "update":
					tag, err = tx.Exec(ctx, `UPDATE project_updates SET deleted_at=NULL WHERE id=$1 AND college_id=$2 AND deleted_at=$3`, targetID, s.CollegeID, *hiddenAt)
				case "comment":
					tag, err = tx.Exec(ctx, `UPDATE project_comments SET deleted_at=NULL WHERE id=$1 AND college_id=$2 AND deleted_at=$3`, targetID, s.CollegeID, *hiddenAt)
				case "discussion":
					tag, err = tx.Exec(ctx, `UPDATE project_discussions SET status=$3,updated_at=now(),version=version+1 WHERE id=$1 AND college_id=$2 AND status='hidden'`, targetID, s.CollegeID, previousState)
				default:
					err = pgx.ErrNoRows
				}
				if err == nil && tag.RowsAffected() != 1 {
					err = pgx.ErrNoRows
				}
			}
			if err != nil {
				h.fail(w, r, http.StatusConflict, "appeal_reversal_unavailable", "content changed after moderation and was not restored", err)
				return
			}
		}
		if _, err = tx.Exec(ctx, `UPDATE moderation_cases SET state='reviewing',decision=NULL,decision_reason='',decided_by=NULL,decided_at=NULL,hidden_at=NULL,previous_target_state=NULL WHERE id=$1 AND college_id=$2`, caseID, s.CollegeID); err != nil {
			h.err.Handle(w, r, err)
			return
		}
	}
	if err = audit.Append(ctx, tx, audit.Entry{TenantID: s.CollegeID, ActorID: s.UserID, Action: "moderation.appeal." + in.Decision, ResourceType: "moderation_case", ResourceID: caseID}); err != nil {
		h.err.Handle(w, r, err)
		return
	}
	if err = tx.Commit(ctx); err != nil {
		h.err.Handle(w, r, err)
		return
	}
	_ = response.OK(w, map[string]string{"case_id": caseID, "state": in.Decision})
}

func updateTestModeration(ctx context.Context, tx pgx.Tx, report, college string, from, to *time.Time) error {
	tag, err := tx.Exec(ctx, `WITH target AS (
		SELECT discussion_id,comment_id FROM project_content_reports
		WHERE id=$1 AND college_id=$2 AND project_id IS NULL
	), posts AS (
		UPDATE project_discussions SET hidden_at=$3 FROM target
		WHERE id=target.discussion_id AND college_id=$2 AND is_test_post AND hidden_at IS NOT DISTINCT FROM $4 RETURNING id
	), comments AS (
		UPDATE project_comments SET deleted_at=$3 FROM target
		WHERE id=target.comment_id AND college_id=$2 AND project_id IS NULL AND deleted_at IS NOT DISTINCT FROM $4 RETURNING id
	)
	SELECT id FROM posts UNION ALL SELECT id FROM comments`, report, college, to, from)
	if err == nil && tag.RowsAffected() != 1 {
		return pgx.ErrNoRows
	}
	return err
}

func (h *Handler) reportSummary(w http.ResponseWriter, r *http.Request) {
	s, ok := h.session(w, r, true, false)
	if !ok {
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	rows, err := h.pool.Query(r.Context(), `SELECT c.id::text,c.label,course.course_code,count(DISTINCT e.user_id)::int,
		count(DISTINCT p.id)::int
		FROM academic_cohorts c JOIN academic_courses course ON course.id=c.course_id AND course.college_id=c.college_id
		LEFT JOIN academic_enrollments e ON e.cohort_id=c.id AND e.college_id=c.college_id AND e.status='active'
		LEFT JOIN project_members pm ON pm.user_id=e.user_id AND pm.college_id=c.college_id
		LEFT JOIN projects p ON p.id=pm.project_id AND p.college_id=pm.college_id
		WHERE c.college_id=$1 GROUP BY c.id,c.label,course.course_code ORDER BY c.label,c.id LIMIT 200`, s.CollegeID)
	if err != nil {
		h.err.Handle(w, r, err)
		return
	}
	defer rows.Close()
	items := []map[string]any{}
	for rows.Next() {
		var id, name, course string
		var students, projects int
		if err = rows.Scan(&id, &name, &course, &students, &projects); err != nil {
			h.err.Handle(w, r, err)
			return
		}
		if students < 5 {
			items = append(items, map[string]any{"cohort_id": id, "suppressed": true})
			continue
		}
		items = append(items, map[string]any{"cohort_id": id, "cohort": name, "course_id": course, "students": students, "projects": projects})
	}
	if err = rows.Err(); err != nil {
		h.err.Handle(w, r, err)
		return
	}
	_ = response.OK(w, map[string]any{"suppression_threshold": 5, "items": items})
}

func (h *Handler) listIncidents(w http.ResponseWriter, r *http.Request) {
	s, ok := h.session(w, r, true, false)
	if !ok {
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	rows, err := h.pool.Query(r.Context(), `SELECT id::text,title,summary,severity,state,created_at::text,updated_at::text FROM campus_incidents WHERE college_id=$1 ORDER BY created_at DESC,id DESC LIMIT 100`, s.CollegeID)
	if err != nil {
		h.err.Handle(w, r, err)
		return
	}
	defer rows.Close()
	items := []map[string]string{}
	for rows.Next() {
		var id, title, summary, severity, state, created, updated string
		if err = rows.Scan(&id, &title, &summary, &severity, &state, &created, &updated); err != nil {
			h.err.Handle(w, r, err)
			return
		}
		items = append(items, map[string]string{"id": id, "title": title, "summary": summary, "severity": severity, "state": state, "created_at": created, "updated_at": updated})
	}
	if err = rows.Err(); err != nil {
		h.err.Handle(w, r, err)
		return
	}
	_ = response.OK(w, map[string]any{"items": items})
}

func (h *Handler) createIncident(w http.ResponseWriter, r *http.Request) {
	s, ok := h.session(w, r, true, false)
	if !ok {
		return
	}
	in, err := request.Decode[struct {
		Title    string `json:"title"`
		Summary  string `json:"summary"`
		Severity string `json:"severity"`
		Reason   string `json:"reason"`
	}](r)
	if err != nil {
		h.err.Handle(w, r, err)
		return
	}
	in.Title, in.Summary, in.Reason = strings.TrimSpace(in.Title), strings.TrimSpace(in.Summary), strings.TrimSpace(in.Reason)
	if len(in.Title) < 3 || len(in.Title) > 160 || len(in.Summary) < 3 || len(in.Summary) > 2000 || len(in.Reason) < 3 || len(in.Reason) > 1000 || !oneOf(in.Severity, "low", "moderate", "high", "critical") {
		h.fail(w, r, http.StatusBadRequest, "incident_invalid", "incident fields are invalid", nil)
		return
	}
	var id string
	tx, err := h.pool.Begin(r.Context())
	if err != nil {
		h.err.Handle(w, r, err)
		return
	}
	defer tx.Rollback(r.Context())
	err = tx.QueryRow(r.Context(), `INSERT INTO campus_incidents(college_id,created_by,title,summary,severity) VALUES($1,$2,$3,$4,$5) RETURNING id::text`, s.CollegeID, s.UserID, in.Title, in.Summary, in.Severity).Scan(&id)
	if err == nil {
		_, err = tx.Exec(r.Context(), `INSERT INTO campus_incident_events(incident_id,college_id,actor_id,state,reason) VALUES($1,$2,$3,'open',$4)`, id, s.CollegeID, s.UserID, in.Reason)
	}
	if err == nil {
		var details []byte
		details, err = json.Marshal(map[string]string{"reason": in.Reason})
		if err == nil {
			err = audit.Append(r.Context(), tx, audit.Entry{TenantID: s.CollegeID, ActorID: s.UserID, Action: "campus.incident.created", ResourceType: "campus_incident", ResourceID: id, Details: details})
		}
	}
	if err == nil {
		err = tx.Commit(r.Context())
	}
	if err != nil {
		h.err.Handle(w, r, err)
		return
	}
	_ = response.Created(w, map[string]string{"id": id, "state": "open"})
}

func (h *Handler) updateIncident(w http.ResponseWriter, r *http.Request) {
	s, ok := h.session(w, r, true, false)
	if !ok {
		return
	}
	in, err := request.Decode[struct {
		State  string `json:"state"`
		Reason string `json:"reason"`
	}](r)
	if err != nil {
		h.err.Handle(w, r, err)
		return
	}
	in.Reason = strings.TrimSpace(in.Reason)
	if !oneOf(in.State, "mitigating", "resolved") || len(in.Reason) < 3 || len(in.Reason) > 1000 {
		h.fail(w, r, http.StatusBadRequest, "incident_state_invalid", "state must be mitigating or resolved and include a reason", nil)
		return
	}
	tx, err := h.pool.Begin(r.Context())
	if err != nil {
		h.err.Handle(w, r, err)
		return
	}
	defer tx.Rollback(r.Context())
	tag, err := tx.Exec(r.Context(), `UPDATE campus_incidents SET state=$2,resolved_at=CASE WHEN $2='resolved' THEN now() ELSE NULL END,updated_at=now() WHERE id=$1 AND college_id=$3 AND state<>'resolved'`, chi.URLParam(r, "id"), in.State, s.CollegeID)
	if err != nil {
		h.err.Handle(w, r, err)
		return
	}
	if tag.RowsAffected() != 1 {
		h.fail(w, r, http.StatusNotFound, "incident_not_found", "active incident was not found", nil)
		return
	}
	_, err = tx.Exec(r.Context(), `INSERT INTO campus_incident_events(incident_id,college_id,actor_id,state,reason) VALUES($1,$2,$3,$4,$5)`, chi.URLParam(r, "id"), s.CollegeID, s.UserID, in.State, in.Reason)
	if err == nil {
		var details []byte
		details, err = json.Marshal(map[string]string{"reason": in.Reason})
		if err == nil {
			err = audit.Append(r.Context(), tx, audit.Entry{TenantID: s.CollegeID, ActorID: s.UserID, Action: "campus.incident." + in.State, ResourceType: "campus_incident", ResourceID: chi.URLParam(r, "id"), Details: details})
		}
	}
	if err == nil {
		err = tx.Commit(r.Context())
	}
	if err != nil {
		h.err.Handle(w, r, err)
		return
	}
	_ = response.OK(w, map[string]string{"id": chi.URLParam(r, "id"), "state": in.State})
}

func (h *Handler) incidentEvents(w http.ResponseWriter, r *http.Request) {
	s, ok := h.session(w, r, true, false)
	if !ok {
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	rows, err := h.pool.Query(r.Context(), `SELECT e.state,e.reason,e.created_at::text,COALESCE(u.display_name,'Campus staff') FROM campus_incident_events e JOIN campus_incidents i ON i.id=e.incident_id AND i.college_id=e.college_id JOIN users u ON u.id=e.actor_id AND u.college_id=e.college_id WHERE e.incident_id=$1 AND e.college_id=$2 ORDER BY e.created_at,e.id`, chi.URLParam(r, "id"), s.CollegeID)
	if err != nil {
		h.err.Handle(w, r, err)
		return
	}
	defer rows.Close()
	items := []map[string]string{}
	for rows.Next() {
		var state, reason, created, actor string
		if err = rows.Scan(&state, &reason, &created, &actor); err != nil {
			h.err.Handle(w, r, err)
			return
		}
		items = append(items, map[string]string{"state": state, "reason": reason, "created_at": created, "actor": actor})
	}
	if err = rows.Err(); err != nil {
		h.err.Handle(w, r, err)
		return
	}
	_ = response.OK(w, map[string]any{"items": items})
}

func (h *Handler) requestExportGrant(w http.ResponseWriter, r *http.Request) {
	s, ok := h.session(w, r, true, false)
	if !ok {
		return
	}
	in, err := request.Decode[struct {
		ScopeID string `json:"scope_id"`
		Purpose string `json:"purpose"`
	}](r)
	if err != nil {
		h.err.Handle(w, r, err)
		return
	}
	in.Purpose = strings.TrimSpace(in.Purpose)
	if len(in.ScopeID) != 36 || len(in.Purpose) < 5 || len(in.Purpose) > 500 {
		h.fail(w, r, http.StatusBadRequest, "export_grant_invalid", "select a cohort and state the reporting purpose", nil)
		return
	}
	var authorized bool
	if err = h.pool.QueryRow(r.Context(), `SELECT EXISTS(SELECT 1 FROM academic_cohorts WHERE id=$1 AND college_id=$2)`, in.ScopeID, s.CollegeID).Scan(&authorized); err != nil {
		h.err.Handle(w, r, err)
		return
	}
	if !authorized {
		h.fail(w, r, http.StatusNotFound, "cohort_unavailable", "cohort was not found in this campus", nil)
		return
	}
	var id string
	tx, err := h.pool.Begin(r.Context())
	if err != nil {
		h.err.Handle(w, r, err)
		return
	}
	defer tx.Rollback(r.Context())
	err = tx.QueryRow(r.Context(), `INSERT INTO institutional_export_grants(college_id,requested_by,scope_type,scope_id,purpose) VALUES($1,$2,'cohort',$3,$4) RETURNING id::text`, s.CollegeID, s.UserID, in.ScopeID, in.Purpose).Scan(&id)
	if err == nil {
		err = audit.Append(r.Context(), tx, audit.Entry{TenantID: s.CollegeID, ActorID: s.UserID, Action: "campus.export.requested", ResourceType: "institutional_export", ResourceID: id})
	}
	if err == nil {
		err = tx.Commit(r.Context())
	}
	if err != nil {
		h.err.Handle(w, r, err)
		return
	}
	_ = response.Created(w, map[string]string{"id": id, "state": "pending"})
}

func (h *Handler) listExportGrants(w http.ResponseWriter, r *http.Request) {
	s, ok := h.session(w, r, true, false)
	if !ok {
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	rows, err := h.pool.Query(r.Context(), `SELECT id::text,scope_id::text,purpose,state,COALESCE(expires_at::text,''),requested_by=$2 FROM institutional_export_grants WHERE college_id=$1 ORDER BY created_at DESC,id DESC LIMIT 100`, s.CollegeID, s.UserID)
	if err != nil {
		h.err.Handle(w, r, err)
		return
	}
	defer rows.Close()
	items := []map[string]any{}
	for rows.Next() {
		var id, scope, purpose, state, expires string
		var requester bool
		if err = rows.Scan(&id, &scope, &purpose, &state, &expires, &requester); err != nil {
			h.err.Handle(w, r, err)
			return
		}
		items = append(items, map[string]any{"id": id, "scope_id": scope, "purpose": purpose, "state": state, "expires_at": expires, "requested_by_me": requester})
	}
	if err = rows.Err(); err != nil {
		h.err.Handle(w, r, err)
		return
	}
	_ = response.OK(w, map[string]any{"items": items})
}

func (h *Handler) decideExportGrant(w http.ResponseWriter, r *http.Request) {
	s, ok := h.session(w, r, true, false)
	if !ok {
		return
	}
	in, err := request.Decode[struct {
		Decision string `json:"decision"`
		Reason   string `json:"reason"`
	}](r)
	if err != nil {
		h.err.Handle(w, r, err)
		return
	}
	in.Reason = strings.TrimSpace(in.Reason)
	if !oneOf(in.Decision, "approved", "rejected") || len(in.Reason) < 5 || len(in.Reason) > 1000 {
		h.fail(w, r, http.StatusBadRequest, "export_decision_invalid", "provide an approval decision and reason", nil)
		return
	}
	var requester string
	err = h.pool.QueryRow(r.Context(), `SELECT requested_by::text FROM institutional_export_grants WHERE id=$1 AND college_id=$2 AND state='pending'`, chi.URLParam(r, "id"), s.CollegeID).Scan(&requester)
	if err != nil {
		h.fail(w, r, http.StatusNotFound, "export_request_not_found", "pending export request was not found", err)
		return
	}
	if requester == s.UserID {
		h.fail(w, r, http.StatusForbidden, "separation_of_duties_required", "a different administrator must review this export request", nil)
		return
	}
	state := in.Decision
	var expiry any
	if state == "approved" {
		expiry = time.Now().UTC().Add(24 * time.Hour)
	}
	tx, err := h.pool.Begin(r.Context())
	if err != nil {
		h.err.Handle(w, r, err)
		return
	}
	defer tx.Rollback(r.Context())
	tag, err := tx.Exec(r.Context(), `UPDATE institutional_export_grants SET state=$2,approved_by=$3,reviewed_at=now(),expires_at=$4 WHERE id=$1 AND college_id=$5 AND state='pending'`, chi.URLParam(r, "id"), state, s.UserID, expiry, s.CollegeID)
	if err == nil && tag.RowsAffected() != 1 {
		err = pgx.ErrNoRows
	}
	if err == nil {
		err = audit.Append(r.Context(), tx, audit.Entry{TenantID: s.CollegeID, ActorID: s.UserID, Action: "campus.export." + state, ResourceType: "institutional_export", ResourceID: chi.URLParam(r, "id")})
	}
	if err == nil {
		err = tx.Commit(r.Context())
	}
	if err != nil {
		h.err.Handle(w, r, err)
		return
	}
	_ = response.OK(w, map[string]string{"id": chi.URLParam(r, "id"), "state": state})
}

func (h *Handler) downloadCampusExport(w http.ResponseWriter, r *http.Request) {
	s, ok := h.session(w, r, true, false)
	if !ok {
		return
	}
	var scope string
	err := h.pool.QueryRow(r.Context(), `SELECT scope_id::text FROM institutional_export_grants WHERE id=$1 AND college_id=$2 AND state='approved' AND expires_at>now() AND (requested_by=$3 OR $4)`, chi.URLParam(r, "id"), s.CollegeID, s.UserID, s.CampusAdmin).Scan(&scope)
	if err != nil {
		h.fail(w, r, http.StatusNotFound, "export_unavailable", "approved export is unavailable or expired", nil)
		return
	}
	var cohort, term, course string
	var students, projects int
	err = h.pool.QueryRow(r.Context(), `SELECT c.label,t.label,co.course_code,count(DISTINCT e.user_id)::int,count(DISTINCT p.id)::int
		FROM academic_cohorts c JOIN academic_terms t ON t.id=c.term_id AND t.college_id=c.college_id JOIN academic_courses co ON co.id=c.course_id AND co.college_id=c.college_id
		LEFT JOIN academic_enrollments e ON e.cohort_id=c.id AND e.college_id=c.college_id AND e.status='active'
		LEFT JOIN project_members pm ON pm.user_id=e.user_id AND pm.college_id=c.college_id LEFT JOIN projects p ON p.id=pm.project_id AND p.college_id=pm.college_id
		WHERE c.id=$1 AND c.college_id=$2 GROUP BY c.id,t.label,co.course_code`, scope, s.CollegeID).Scan(&cohort, &term, &course, &students, &projects)
	if err != nil {
		h.err.Handle(w, r, err)
		return
	}
	if students < 5 {
		h.fail(w, r, http.StatusConflict, "aggregate_suppressed", "this cohort is below the minimum group size", nil)
		return
	}
	var out bytes.Buffer
	cw := csv.NewWriter(&out)
	_ = cw.Write([]string{"course", "term", "cohort", "active_students", "projects"})
	_ = cw.Write([]string{safeCSV(course), safeCSV(term), safeCSV(cohort), strconv.Itoa(students), strconv.Itoa(projects)})
	cw.Flush()
	if err = cw.Error(); err != nil {
		h.err.Handle(w, r, err)
		return
	}
	tx, err := h.pool.Begin(r.Context())
	if err != nil {
		h.err.Handle(w, r, err)
		return
	}
	defer tx.Rollback(r.Context())
	if err = audit.Append(r.Context(), tx, audit.Entry{TenantID: s.CollegeID, ActorID: s.UserID, Action: "campus.aggregate_export.downloaded", ResourceType: "institutional_export", ResourceID: chi.URLParam(r, "id")}); err == nil {
		err = tx.Commit(r.Context())
	}
	if err != nil {
		h.err.Handle(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="campus-summary.csv"`)
	_, _ = w.Write(out.Bytes())
}

func safeCSV(value string) string {
	trimmed := strings.TrimLeft(value, " \t\r\n")
	if strings.HasPrefix(trimmed, "=") || strings.HasPrefix(trimmed, "+") || strings.HasPrefix(trimmed, "-") || strings.HasPrefix(trimmed, "@") {
		return "'" + value
	}
	return value
}

func (h *Handler) createPrivacyRequest(w http.ResponseWriter, r *http.Request) {
	s, ok := identity.CurrentSession(r.Context())
	if !ok {
		h.fail(w, r, http.StatusUnauthorized, "authentication_required", "sign in is required", nil)
		return
	}
	in, err := request.Decode[struct {
		Type   string `json:"type"`
		Reason string `json:"reason"`
	}](r)
	if err != nil {
		h.err.Handle(w, r, err)
		return
	}
	in.Reason = strings.TrimSpace(in.Reason)
	if !oneOf(in.Type, "export", "deletion") || len(in.Reason) > 1000 {
		h.fail(w, r, http.StatusBadRequest, "privacy_request_invalid", "request type or reason is invalid", nil)
		return
	}
	var id string
	tx, err := h.pool.Begin(r.Context())
	if err != nil {
		h.err.Handle(w, r, err)
		return
	}
	defer tx.Rollback(r.Context())
	if in.Type == "export" {
		var data string
		err = h.pool.QueryRow(r.Context(), `SELECT jsonb_build_object('account',jsonb_build_object('id',u.id,'email',u.email_normalized,'display_name',u.display_name,'handle',u.handle,'profile',u.profile),'consents',COALESCE((SELECT jsonb_agg(jsonb_build_object('purpose',purpose,'policy_version',policy_version,'granted_at',granted_at,'revoked_at',revoked_at) ORDER BY granted_at) FROM consent_records WHERE user_id=u.id),'[]'::jsonb),'project_memberships',COALESCE((SELECT jsonb_agg(jsonb_build_object('project_id',p.id,'title',p.title,'role',pm.role,'joined_at',pm.joined_at) ORDER BY p.title) FROM project_members pm JOIN projects p ON p.id=pm.project_id AND p.college_id=pm.college_id WHERE pm.user_id=u.id),'[]'::jsonb),
			'campus_test_posts',COALESCE((SELECT jsonb_agg(jsonb_build_object('id',p.id,'title',p.title,'task',p.body,'demo_url',p.demo_url,'created_at',p.created_at) ORDER BY p.created_at) FROM project_discussions p WHERE p.is_test_post AND p.author_id=u.id),'[]'::jsonb),
			'campus_test_feedback',COALESCE((SELECT jsonb_agg(jsonb_build_object('id',f.id,'note',f.body,'outcome',f.testing_outcome,'created_at',f.created_at) ORDER BY f.created_at) FROM project_comments f WHERE f.test_kind='feedback' AND f.author_id=u.id),'[]'::jsonb),
			'campus_test_replies',COALESCE((SELECT jsonb_agg(jsonb_build_object('id',r.id,'body',r.body,'kind',r.testing_action,'created_at',r.created_at) ORDER BY r.created_at) FROM project_comments r WHERE r.test_kind='reply' AND r.author_id=u.id),'[]'::jsonb))::text FROM users u WHERE u.id=$1`, s.UserID).Scan(&data)
		if err != nil {
			h.err.Handle(w, r, err)
			return
		}
		err = tx.QueryRow(r.Context(), `INSERT INTO privacy_requests(college_id,user_id,request_type,state,reason,export_data,download_expires_at) VALUES(NULLIF($1,'')::uuid,$2,'export','completed',$3,$4::jsonb,now()+interval '7 days') RETURNING id::text`, s.CollegeID, s.UserID, in.Reason, data).Scan(&id)
	} else {
		err = tx.QueryRow(r.Context(), `INSERT INTO privacy_requests(college_id,user_id,request_type,reason) VALUES(NULLIF($1,'')::uuid,$2,'deletion',$3) RETURNING id::text`, s.CollegeID, s.UserID, in.Reason).Scan(&id)
	}
	if err == nil && s.CollegeID != "" {
		var details []byte
		details, err = json.Marshal(map[string]string{"type": in.Type, "reason": in.Reason})
		if err == nil {
			err = audit.Append(r.Context(), tx, audit.Entry{TenantID: s.CollegeID, ActorID: s.UserID, Action: "privacy.requested", ResourceType: "privacy_request", ResourceID: id, Details: details})
		}
	}
	if err == nil {
		err = tx.Commit(r.Context())
	}
	if err != nil {
		h.err.Handle(w, r, err)
		return
	}
	_ = response.Created(w, map[string]string{"id": id, "type": in.Type, "state": map[bool]string{true: "completed", false: "pending"}[in.Type == "export"]})
}

func (h *Handler) listPrivacyRequests(w http.ResponseWriter, r *http.Request) {
	s, ok := identity.CurrentSession(r.Context())
	if !ok {
		h.fail(w, r, http.StatusUnauthorized, "authentication_required", "sign in is required", nil)
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	rows, err := h.pool.Query(r.Context(), `SELECT id::text,request_type,state,created_at::text,COALESCE(download_expires_at::text,'') FROM privacy_requests WHERE user_id=$1 ORDER BY created_at DESC,id DESC LIMIT 50`, s.UserID)
	if err != nil {
		h.err.Handle(w, r, err)
		return
	}
	defer rows.Close()
	items := []map[string]string{}
	for rows.Next() {
		var id, kind, state, created, expires string
		if err = rows.Scan(&id, &kind, &state, &created, &expires); err != nil {
			h.err.Handle(w, r, err)
			return
		}
		items = append(items, map[string]string{"id": id, "type": kind, "state": state, "created_at": created, "download_expires_at": expires})
	}
	if err = rows.Err(); err != nil {
		h.err.Handle(w, r, err)
		return
	}
	_ = response.OK(w, map[string]any{"items": items})
}

func (h *Handler) downloadPrivacyExport(w http.ResponseWriter, r *http.Request) {
	s, ok := identity.CurrentSession(r.Context())
	if !ok {
		h.fail(w, r, http.StatusUnauthorized, "authentication_required", "sign in is required", nil)
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	var data string
	err := h.pool.QueryRow(r.Context(), `SELECT export_data::text FROM privacy_requests WHERE id=$1 AND user_id=$2 AND request_type='export' AND state='completed' AND download_expires_at>now()`, chi.URLParam(r, "id"), s.UserID).Scan(&data)
	if err != nil {
		h.fail(w, r, http.StatusNotFound, "privacy_export_unavailable", "your export is unavailable or expired", nil)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="peergit-data-export.json"`)
	_, _ = w.Write([]byte(data))
}

func (h *Handler) listDeletionRequests(w http.ResponseWriter, r *http.Request) {
	s, ok := h.session(w, r, true, false)
	if !ok {
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	rows, err := h.pool.Query(r.Context(), `SELECT id::text,user_id::text,state,reason,review_reason,created_at::text FROM privacy_requests WHERE college_id=$1 AND request_type='deletion' ORDER BY created_at,id LIMIT 100`, s.CollegeID)
	if err != nil {
		h.err.Handle(w, r, err)
		return
	}
	defer rows.Close()
	items := []map[string]string{}
	for rows.Next() {
		var id, user, state, reason, review, created string
		if err = rows.Scan(&id, &user, &state, &reason, &review, &created); err != nil {
			h.err.Handle(w, r, err)
			return
		}
		items = append(items, map[string]string{"id": id, "user_id": user, "state": state, "reason": reason, "review_reason": review, "created_at": created})
	}
	if err = rows.Err(); err != nil {
		h.err.Handle(w, r, err)
		return
	}
	_ = response.OK(w, map[string]any{"items": items})
}

func (h *Handler) decideDeletionRequest(w http.ResponseWriter, r *http.Request) {
	s, ok := h.session(w, r, true, false)
	if !ok {
		return
	}
	in, err := request.Decode[struct {
		Decision string `json:"decision"`
		Reason   string `json:"reason"`
	}](r)
	if err != nil {
		h.err.Handle(w, r, err)
		return
	}
	in.Reason = strings.TrimSpace(in.Reason)
	if !oneOf(in.Decision, "approved", "rejected") || len(in.Reason) < 5 || len(in.Reason) > 1000 {
		h.fail(w, r, http.StatusBadRequest, "privacy_decision_invalid", "provide an approval decision and reason", nil)
		return
	}
	tx, err := h.pool.Begin(r.Context())
	if err != nil {
		h.err.Handle(w, r, err)
		return
	}
	defer tx.Rollback(r.Context())
	var userID string
	err = tx.QueryRow(r.Context(), `UPDATE privacy_requests SET state=$2,reviewed_by=$3,review_reason=$4,updated_at=now() WHERE id=$1 AND college_id=$5 AND request_type='deletion' AND state='pending' RETURNING user_id::text`, chi.URLParam(r, "id"), in.Decision, s.UserID, in.Reason, s.CollegeID).Scan(&userID)
	if err != nil {
		h.fail(w, r, http.StatusNotFound, "privacy_request_not_found", "pending deletion request was not found", err)
		return
	}
	if userID == s.UserID {
		h.fail(w, r, http.StatusForbidden, "separation_of_duties_required", "a different administrator must review this deletion request", nil)
		return
	}
	if in.Decision == "approved" {
		_, err = tx.Exec(r.Context(), `INSERT INTO privacy_deletion_ledger(request_id,user_id,college_id,data_class,state,reason) SELECT $1,$2,$3,x,'pending',$4 FROM unnest($5::text[]) x`, chi.URLParam(r, "id"), userID, s.CollegeID, in.Reason, privacyDeletionClasses)
		if err == nil {
			_, err = tx.Exec(r.Context(), `UPDATE users SET status='deletion_pending',updated_at=now() WHERE id=$1 AND college_id=$2 AND status='active'`, userID, s.CollegeID)
		}
		if err == nil {
			_, err = tx.Exec(r.Context(), `DELETE FROM sessions WHERE user_id=$1`, userID)
		}
	}
	if err == nil {
		err = audit.Append(r.Context(), tx, audit.Entry{TenantID: s.CollegeID, ActorID: s.UserID, Action: "privacy.deletion." + in.Decision, ResourceType: "privacy_request", ResourceID: chi.URLParam(r, "id")})
	}
	if err == nil {
		err = tx.Commit(r.Context())
	}
	if err != nil {
		h.err.Handle(w, r, err)
		return
	}
	_ = response.OK(w, map[string]string{"id": chi.URLParam(r, "id"), "state": in.Decision})
}

func (h *Handler) executeDeletionRequest(w http.ResponseWriter, r *http.Request) {
	s, ok := h.session(w, r, true, false)
	if !ok {
		return
	}
	ctx := r.Context()
	tx, err := h.pool.Begin(ctx)
	if err != nil {
		h.err.Handle(w, r, err)
		return
	}
	defer tx.Rollback(ctx)
	var userID, state string
	err = tx.QueryRow(ctx, `UPDATE privacy_requests SET state='processing',execution_started_at=now(),updated_at=now() WHERE id=$1 AND college_id=$2 AND request_type='deletion' AND (state='approved' OR (state='processing' AND execution_started_at<now()-interval '5 minutes')) RETURNING user_id::text,state`, chi.URLParam(r, "id"), s.CollegeID).Scan(&userID, &state)
	if err != nil {
		h.fail(w, r, http.StatusNotFound, "privacy_request_not_found", "deletion request was not found", err)
		return
	}
	var ownerCount int
	err = tx.QueryRow(ctx, `SELECT (SELECT count(*) FROM project_members WHERE user_id=$1 AND role='owner')+(SELECT count(*) FROM organizations WHERE owner_user_id=$1)+(SELECT count(*) FROM campus_roles WHERE user_id=$1 AND role='campus_admin')`, userID).Scan(&ownerCount)
	if err != nil {
		h.err.Handle(w, r, err)
		return
	}
	if ownerCount > 0 {
		h.fail(w, r, http.StatusConflict, "ownership_transfer_required", "transfer project, organization, campus administration, and faculty responsibilities before account deletion", nil)
		return
	}
	if err = tx.Commit(ctx); err != nil {
		h.err.Handle(w, r, err)
		return
	}
	rows, err := h.pool.Query(ctx, `SELECT object_key FROM media WHERE owner_user_id=$1`, userID)
	if err != nil {
		h.err.Handle(w, r, err)
		return
	}
	keys := []string{}
	for rows.Next() {
		var key string
		if err = rows.Scan(&key); err != nil {
			rows.Close()
			h.err.Handle(w, r, err)
			return
		}
		keys = append(keys, key)
	}
	if err = rows.Err(); err != nil {
		rows.Close()
		h.err.Handle(w, r, err)
		return
	}
	rows.Close()
	if len(keys) > 0 && h.store == nil {
		h.fail(w, r, http.StatusServiceUnavailable, "media_storage_unavailable", "media cleanup cannot run until object storage is configured", nil)
		return
	}
	for _, key := range keys {
		if err = h.store.Delete(ctx, key); err != nil {
			h.err.Handle(w, r, err)
			return
		}
	}
	tx, err = h.pool.Begin(ctx)
	if err != nil {
		h.err.Handle(w, r, err)
		return
	}
	defer tx.Rollback(ctx)
	queries := []struct {
		sql  string
		args []any
	}{
		{`UPDATE project_updates SET body='[removed by account deletion]',deleted_at=COALESCE(deleted_at,now()),edited_at=now(),version=version+1 WHERE author_id=$1 AND college_id=$2`, []any{userID, s.CollegeID}},
		{`UPDATE project_comments SET body='[removed by account deletion]',deleted_at=COALESCE(deleted_at,now()),edited_at=now(),version=version+1 WHERE author_id=$1 AND college_id=$2 AND project_id IS NOT NULL`, []any{userID, s.CollegeID}},
		{`UPDATE project_discussions SET body='[removed by account deletion]',status='hidden',edited_at=now(),updated_at=now(),version=version+1 WHERE author_id=$1 AND college_id=$2 AND project_id IS NOT NULL`, []any{userID, s.CollegeID}},
		{`UPDATE project_tasks SET description='[removed by account deletion]',updated_at=now(),version=version+1 WHERE created_by=$1 AND college_id=$2`, []any{userID, s.CollegeID}},
		{`UPDATE conversation_messages SET body='[removed by account deletion]' WHERE sender_id=$1 AND college_id=$2`, []any{userID, s.CollegeID}},
		{`UPDATE project_discussions SET title='[removed]',body='[removed]',demo_url='https://example.invalid',testing_project_id=NULL,
			hidden_at=now(),version=version+1,updated_at=now() WHERE is_test_post AND author_id=$1 AND college_id=$2`, []any{userID, s.CollegeID}},
		{`UPDATE project_comments SET body='[removed]',provider_url=NULL,binding_id=NULL,deleted_at=now(),version=version+1,
			testing_updated_at=CASE WHEN test_kind='feedback' THEN now() END
			WHERE project_id IS NULL AND author_id=$1 AND college_id=$2`, []any{userID, s.CollegeID}},
		{`UPDATE project_content_reports SET details='[removed]' WHERE reporter_id=$1 AND college_id=$2 AND project_id IS NULL`, []any{userID, s.CollegeID}},
		{`DELETE FROM staff_credentials WHERE user_id=$1 AND NOT platform_admin`, []any{userID}},
		{`UPDATE projects SET visibility='private',version=version+1,updated_at=now() WHERE created_by=$1 AND college_id=$2 AND visibility='public'`, []any{userID, s.CollegeID}},
		{`DELETE FROM portfolio_share_grants WHERE user_id=$1 AND college_id=$2`, []any{userID, s.CollegeID}},
		{`DELETE FROM portfolio_items WHERE user_id=$1 AND college_id=$2`, []any{userID, s.CollegeID}},
		{`DELETE FROM media WHERE owner_user_id=$1`, []any{userID}},
		{`DELETE FROM media_upload_intents WHERE user_id=$1`, []any{userID}},
		{`DELETE FROM user_skills WHERE user_id=$1`, []any{userID}},
		{`DELETE FROM user_identities WHERE user_id=$1`, []any{userID}},
		{`UPDATE campus_verifications SET campus_email_id=NULL WHERE user_id=$1 AND college_id=$2`, []any{userID, s.CollegeID}},
		{`DELETE FROM campus_review_requests WHERE user_id=$1 AND college_id=$2`, []any{userID, s.CollegeID}},
		{`DELETE FROM campus_emails WHERE user_id=$1`, []any{userID}},
		{`DELETE FROM campus_email_challenges WHERE user_id=$1`, []any{userID}},
		{`DELETE FROM mfa_recovery_codes WHERE user_id=$1`, []any{userID}},
		{`DELETE FROM mfa_credentials WHERE user_id=$1`, []any{userID}},
		{`DELETE FROM notifications WHERE user_id=$1 AND college_id=$2`, []any{userID, s.CollegeID}},
		{`UPDATE consent_records SET revoked_at=COALESCE(revoked_at,now()) WHERE user_id=$1`, []any{userID}},
		{`UPDATE privacy_requests SET state='expired',export_data=NULL,updated_at=now() WHERE user_id=$1 AND request_type='export' AND state='completed'`, []any{userID}},
		{`DELETE FROM user_blocks WHERE college_id=$2 AND (blocker_id=$1 OR blocked_id=$1)`, []any{userID, s.CollegeID}},
		{`UPDATE users SET email='deleted+'||replace(id::text,'-','')||'@example.invalid',email_normalized='deleted+'||replace(id::text,'-','')||'@example.invalid',display_name='Deleted account',handle='deleted_'||left(replace(id::text,'-',''),22),profile='{}'::jsonb,course_of_study='',academic_year=NULL,semester=NULL,academic_section='',status='deleted',deleted_at=COALESCE(deleted_at,now()),updated_at=now() WHERE id=$1 AND college_id=$2 AND status='deletion_pending'`, []any{userID, s.CollegeID}},
		{`UPDATE privacy_deletion_ledger SET state='deleted',processed_at=now() WHERE request_id=$1 AND data_class IN ('profile','activity','media','portfolio') AND state='pending'`, []any{chi.URLParam(r, "id")}},
		{`UPDATE privacy_deletion_ledger SET state='retained_by_policy',reason='Existing backups expire by the approved backup schedule; replay the deletion ledger before restoring service.',processed_at=now() WHERE request_id=$1 AND data_class='backup' AND state='pending'`, []any{chi.URLParam(r, "id")}},
		{`UPDATE privacy_requests SET state='completed',updated_at=now() WHERE id=$1 AND state='processing'`, []any{chi.URLParam(r, "id")}},
	}
	for _, q := range queries {
		if _, err = tx.Exec(ctx, q.sql, q.args...); err != nil {
			h.err.Handle(w, r, err)
			return
		}
	}
	if err = audit.Append(ctx, tx, audit.Entry{TenantID: s.CollegeID, ActorID: s.UserID, Action: "privacy.deletion.executed", ResourceType: "privacy_request", ResourceID: chi.URLParam(r, "id")}); err == nil {
		err = tx.Commit(ctx)
	}
	if err != nil {
		h.err.Handle(w, r, err)
		return
	}
	_ = response.OK(w, map[string]string{"id": chi.URLParam(r, "id"), "state": "completed"})
}

func (h *Handler) replayDeletionRequest(w http.ResponseWriter, r *http.Request) {
	s, ok := h.session(w, r, true, false)
	if !ok {
		return
	}
	ctx := r.Context()
	tx, err := h.pool.Begin(ctx)
	if err != nil {
		h.err.Handle(w, r, err)
		return
	}
	defer tx.Rollback(ctx)
	var userID string
	err = tx.QueryRow(ctx, `UPDATE privacy_requests SET state='approved',execution_started_at=NULL,updated_at=now() WHERE id=$1 AND college_id=$2 AND request_type='deletion' AND state='completed' RETURNING user_id::text`, chi.URLParam(r, "id"), s.CollegeID).Scan(&userID)
	if err != nil {
		h.fail(w, r, http.StatusNotFound, "completed_deletion_not_found", "completed deletion ledger was not found", err)
		return
	}
	var ledgerCount int
	if err = tx.QueryRow(ctx, `SELECT count(DISTINCT data_class) FROM privacy_deletion_ledger WHERE request_id=$1`, chi.URLParam(r, "id")).Scan(&ledgerCount); err != nil {
		h.err.Handle(w, r, err)
		return
	}
	if ledgerCount != len(privacyDeletionClasses) {
		h.fail(w, r, http.StatusConflict, "deletion_ledger_incomplete", "the restored deletion ledger is incomplete; keep campus access closed", nil)
		return
	}
	if _, err = tx.Exec(ctx, `UPDATE privacy_deletion_ledger SET state='pending',reason='Replayed before restored service access',processed_at=NULL WHERE request_id=$1`, chi.URLParam(r, "id")); err != nil {
		h.err.Handle(w, r, err)
		return
	}
	if _, err = tx.Exec(ctx, `UPDATE users SET status='deletion_pending',deleted_at=NULL,updated_at=now() WHERE id=$1 AND college_id=$2`, userID, s.CollegeID); err != nil {
		h.err.Handle(w, r, err)
		return
	}
	if _, err = tx.Exec(ctx, `DELETE FROM sessions WHERE user_id=$1`, userID); err != nil {
		h.err.Handle(w, r, err)
		return
	}
	if err = audit.Append(ctx, tx, audit.Entry{TenantID: s.CollegeID, ActorID: s.UserID, Action: "privacy.deletion.ledger_replayed", ResourceType: "privacy_request", ResourceID: chi.URLParam(r, "id")}); err == nil {
		err = tx.Commit(ctx)
	}
	if err != nil {
		h.err.Handle(w, r, err)
		return
	}
	h.executeDeletionRequest(w, r)
}

func (h *Handler) requestSupportGrant(w http.ResponseWriter, r *http.Request) {
	s, ok := h.session(w, r, true, false)
	if !ok {
		return
	}
	in, err := request.Decode[struct {
		Type   string `json:"resource_type"`
		ID     string `json:"resource_id"`
		Reason string `json:"reason"`
	}](r)
	if err != nil {
		h.err.Handle(w, r, err)
		return
	}
	in.Reason = strings.TrimSpace(in.Reason)
	if !oneOf(in.Type, "case", "export", "incident", "account") || len(in.ID) != 36 || len(in.Reason) < 10 || len(in.Reason) > 1000 {
		h.fail(w, r, http.StatusBadRequest, "support_grant_invalid", "choose a bounded resource and explain the support need", nil)
		return
	}
	var id string
	tx, err := h.pool.Begin(r.Context())
	if err != nil {
		h.err.Handle(w, r, err)
		return
	}
	defer tx.Rollback(r.Context())
	err = tx.QueryRow(r.Context(), `INSERT INTO support_access_grants(college_id,requested_by,resource_type,resource_id,reason) VALUES($1,$2,$3,$4,$5) RETURNING id::text`, s.CollegeID, s.UserID, in.Type, in.ID, in.Reason).Scan(&id)
	if err == nil {
		err = audit.Append(r.Context(), tx, audit.Entry{TenantID: s.CollegeID, ActorID: s.UserID, Action: "support.access.requested", ResourceType: "support_access_grant", ResourceID: id})
	}
	if err == nil {
		err = tx.Commit(r.Context())
	}
	if err != nil {
		h.err.Handle(w, r, err)
		return
	}
	_ = response.Created(w, map[string]string{"id": id, "state": "pending"})
}

func (h *Handler) listSupportGrants(w http.ResponseWriter, r *http.Request) {
	s, ok := h.session(w, r, true, false)
	if !ok {
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	rows, err := h.pool.Query(r.Context(), `SELECT id::text,requested_by::text,resource_type,resource_id::text,reason,state,COALESCE(expires_at::text,''),review_reason,requested_by=$2 FROM support_access_grants WHERE college_id=$1 ORDER BY created_at DESC,id DESC LIMIT 100`, s.CollegeID, s.UserID)
	if err != nil {
		h.err.Handle(w, r, err)
		return
	}
	defer rows.Close()
	items := []map[string]any{}
	for rows.Next() {
		var id, user, kind, resID, reason, state, expires, review string
		var requestedByMe bool
		if err = rows.Scan(&id, &user, &kind, &resID, &reason, &state, &expires, &review, &requestedByMe); err != nil {
			h.err.Handle(w, r, err)
			return
		}
		items = append(items, map[string]any{"id": id, "requested_by": user, "resource_type": kind, "resource_id": resID, "reason": reason, "state": state, "expires_at": expires, "review_reason": review, "requested_by_me": requestedByMe})
	}
	if err = rows.Err(); err != nil {
		h.err.Handle(w, r, err)
		return
	}
	_ = response.OK(w, map[string]any{"items": items})
}

func (h *Handler) decideSupportGrant(w http.ResponseWriter, r *http.Request) {
	s, ok := h.session(w, r, true, false)
	if !ok {
		return
	}
	in, err := request.Decode[struct {
		Decision string `json:"decision"`
		Hours    int    `json:"hours"`
		Reason   string `json:"reason"`
	}](r)
	if err != nil {
		h.err.Handle(w, r, err)
		return
	}
	in.Reason = strings.TrimSpace(in.Reason)
	if !oneOf(in.Decision, "approved", "denied") || len(in.Reason) < 5 || len(in.Reason) > 1000 || (in.Decision == "approved" && (in.Hours < 1 || in.Hours > 24)) {
		h.fail(w, r, http.StatusBadRequest, "support_decision_invalid", "choose approved or denied, a reason, and an expiry of at most 24 hours", nil)
		return
	}
	var requester string
	err = h.pool.QueryRow(r.Context(), `SELECT requested_by::text FROM support_access_grants WHERE id=$1 AND college_id=$2 AND state='pending'`, chi.URLParam(r, "id"), s.CollegeID).Scan(&requester)
	if err != nil {
		h.fail(w, r, http.StatusNotFound, "support_grant_not_found", "pending support request was not found", err)
		return
	}
	if requester == s.UserID {
		h.fail(w, r, http.StatusForbidden, "separation_of_duties_required", "a different administrator must review this access", nil)
		return
	}
	var expires any
	if in.Decision == "approved" {
		expires = time.Now().UTC().Add(time.Duration(in.Hours) * time.Hour)
	}
	tx, err := h.pool.Begin(r.Context())
	if err != nil {
		h.err.Handle(w, r, err)
		return
	}
	defer tx.Rollback(r.Context())
	tag, err := tx.Exec(r.Context(), `UPDATE support_access_grants SET state=$2,approved_by=$3,review_reason=$4,reviewed_at=now(),expires_at=$5 WHERE id=$1 AND college_id=$6 AND state='pending'`, chi.URLParam(r, "id"), map[string]string{"approved": "active", "denied": "denied"}[in.Decision], s.UserID, in.Reason, expires, s.CollegeID)
	if err == nil && tag.RowsAffected() != 1 {
		err = pgx.ErrNoRows
	}
	if err == nil {
		err = audit.Append(r.Context(), tx, audit.Entry{TenantID: s.CollegeID, ActorID: s.UserID, Action: "support.access." + in.Decision, ResourceType: "support_access_grant", ResourceID: chi.URLParam(r, "id")})
	}
	if err == nil {
		err = tx.Commit(r.Context())
	}
	if err != nil {
		h.err.Handle(w, r, err)
		return
	}
	_ = response.OK(w, map[string]string{"id": chi.URLParam(r, "id"), "state": in.Decision})
}

func (h *Handler) readSupportResource(w http.ResponseWriter, r *http.Request) {
	s, ok := identity.CurrentSession(r.Context())
	if !ok {
		h.fail(w, r, http.StatusUnauthorized, "authentication_required", "sign in is required", nil)
		return
	}
	if s.CollegeID == "" || !s.TermsAccepted || !s.PrivacyAccepted {
		h.fail(w, r, http.StatusForbidden, "campus_access_required", "campus access is required", nil)
		return
	}
	var kind, resID string
	err := h.pool.QueryRow(r.Context(), `SELECT resource_type,resource_id::text FROM support_access_grants WHERE id=$1 AND college_id=$2 AND requested_by=$3 AND state='active' AND expires_at>now()`, chi.URLParam(r, "id"), s.CollegeID, s.UserID).Scan(&kind, &resID)
	if err != nil {
		h.fail(w, r, http.StatusForbidden, "support_access_unavailable", "an active approved support grant is required", nil)
		return
	}
	var result map[string]string
	switch kind {
	case "case":
		var id, state, reason string
		err = h.pool.QueryRow(r.Context(), `SELECT id::text,state,decision_reason FROM moderation_cases WHERE id=$1 AND college_id=$2`, resID, s.CollegeID).Scan(&id, &state, &reason)
		result = map[string]string{"id": id, "state": state, "decision_reason": reason}
	case "incident":
		var id, title, severity, state string
		err = h.pool.QueryRow(r.Context(), `SELECT id::text,title,severity,state FROM campus_incidents WHERE id=$1 AND college_id=$2`, resID, s.CollegeID).Scan(&id, &title, &severity, &state)
		result = map[string]string{"id": id, "title": title, "severity": severity, "state": state}
	case "export":
		var id, state, scope string
		err = h.pool.QueryRow(r.Context(), `SELECT id::text,state,scope_type FROM institutional_export_grants WHERE id=$1 AND college_id=$2`, resID, s.CollegeID).Scan(&id, &state, &scope)
		result = map[string]string{"id": id, "state": state, "scope_type": scope}
	case "account":
		var id, handle, status string
		err = h.pool.QueryRow(r.Context(), `SELECT id::text,handle,status FROM users WHERE id=$1 AND college_id=$2`, resID, s.CollegeID).Scan(&id, &handle, &status)
		result = map[string]string{"id": id, "handle": handle, "status": status}
	default:
		err = pgx.ErrNoRows
	}
	if err != nil {
		h.fail(w, r, http.StatusNotFound, "support_resource_unavailable", "the granted resource is no longer available", nil)
		return
	}
	tx, err := h.pool.Begin(r.Context())
	if err != nil {
		h.err.Handle(w, r, err)
		return
	}
	defer tx.Rollback(r.Context())
	if err = audit.Append(r.Context(), tx, audit.Entry{TenantID: s.CollegeID, ActorID: s.UserID, Action: "support.resource.read", ResourceType: kind, ResourceID: resID}); err == nil {
		err = tx.Commit(r.Context())
	}
	if err != nil {
		h.err.Handle(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	_ = response.OK(w, result)
}

func (h *Handler) fail(w http.ResponseWriter, r *http.Request, status int, code, message string, cause error) {
	h.err.Handle(w, r, errormanager.New(status, code, message, cause))
}

func oneOf(value string, choices ...string) bool {
	for _, choice := range choices {
		if value == choice {
			return true
		}
	}
	return false
}
