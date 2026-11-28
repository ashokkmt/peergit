package events

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"peergit/internal/identity"
	"peergit/internal/platform/errormanager"
	"peergit/internal/platform/http/request"
	"peergit/internal/platform/http/response"
	"peergit/internal/platform/idempotency"
	"peergit/internal/platform/jobs"
)

type Handler struct {
	pool *pgxpool.Pool
	auth *identity.Handler
	err  *errormanager.Manager
}

func NewHandler(pool *pgxpool.Pool, auth *identity.Handler, errors *errormanager.Manager) *Handler {
	return &Handler{pool: pool, auth: auth, err: errors}
}

func (h *Handler) Register(r chi.Router) {
	r.Group(func(api chi.Router) {
		api.Use(h.auth.Middleware)
		api.Use(func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Cache-Control", "private, no-store")
				next.ServeHTTP(w, r)
			})
		})
		api.Get("/events", h.list)
		api.Get("/events/manage", h.managed)
		api.Get("/events/organizations", h.organizerOrgs)
		api.With(h.auth.RequireCSRF).Post("/events", h.create)
		api.Get("/events/{id}", h.detail)
		api.With(h.auth.RequireCSRF).Post("/events/{id}/publish", h.publish)
		api.With(h.auth.RequireCSRF).Post("/events/{id}/tracks", h.addTrack)
		api.Get("/events/{id}/tracks", h.listTracks)
		api.With(h.auth.RequireCSRF).Post("/events/{id}/registrations", h.registerEvent)
		api.With(h.auth.RequireCSRF).Post("/events/{id}/registrations/cancel", h.cancelRegistration)
		api.With(h.auth.RequireCSRF).Post("/events/{id}/teams", h.createTeam)
		api.With(h.auth.RequireCSRF).Post("/events/{id}/teams/join", h.joinTeam)
		api.With(h.auth.RequireCSRF).Post("/events/{id}/teams/leave", h.leaveTeam)
		api.With(h.auth.RequireCSRF).Post("/events/{id}/submissions", h.submit)
		api.Get("/events/{id}/submissions", h.submissions)
		api.With(h.auth.RequireCSRF).Post("/events/{id}/submissions/{submissionID}/retry", h.retry)
		api.With(h.auth.RequireCSRF).Post("/events/{id}/submissions/{submissionID}/result", h.saveResult)
		api.With(h.auth.RequireCSRF).Post("/events/{id}/results/publish", h.publishResults)
		api.Get("/events/{id}/exports/participants.csv", h.exportCSV)
	})
}

func (h *Handler) session(w http.ResponseWriter, r *http.Request) (identity.Session, bool) {
	s, ok := identity.CurrentSession(r.Context())
	if !ok {
		h.fail(w, r, 401, "authentication_required", "sign in is required", nil)
		return s, false
	}
	if s.CollegeID == "" || !s.TermsAccepted || !s.PrivacyAccepted {
		h.fail(w, r, 403, "campus_scope_required", "verified campus access and policy consent are required", nil)
		return s, false
	}
	return s, true
}
func (h *Handler) manager(r *http.Request, s identity.Session, eventID string) bool {
	var ok bool
	return h.pool.QueryRow(r.Context(), `SELECT EXISTS(SELECT 1 FROM campus_events e JOIN organization_members m ON m.organization_id=e.organization_id AND m.college_id=e.college_id WHERE e.id=$1 AND e.college_id=$2 AND m.user_id=$3 AND m.role='manager') OR $4`, eventID, s.CollegeID, s.UserID, s.CampusAdmin).Scan(&ok) == nil && ok
}
func (h *Handler) list(w http.ResponseWriter, r *http.Request) {
	s, ok := h.session(w, r)
	if !ok {
		return
	}
	rows, err := h.pool.Query(r.Context(), `SELECT id::text,title,summary,starts_at,ends_at,registration_closes_at,submission_deadline,capacity,team_min,team_max FROM campus_events WHERE college_id=$1 AND state='published' ORDER BY (ends_at>=clock_timestamp()) DESC,starts_at,id LIMIT 100`, s.CollegeID)
	if err != nil {
		h.err.Handle(w, r, err)
		return
	}
	defer rows.Close()
	items := []map[string]any{}
	for rows.Next() {
		var id, title, summary string
		var starts, ends, reg, sub time.Time
		var cap, min, max int
		if err = rows.Scan(&id, &title, &summary, &starts, &ends, &reg, &sub, &cap, &min, &max); err != nil {
			h.err.Handle(w, r, err)
			return
		}
		items = append(items, map[string]any{"id": id, "title": title, "summary": summary, "starts_at": starts, "ends_at": ends, "registration_closes_at": reg, "submission_deadline": sub, "capacity": cap, "team_min": min, "team_max": max})
	}
	if err = rows.Err(); err != nil {
		h.err.Handle(w, r, err)
		return
	}
	_ = response.OK(w, map[string]any{"items": items})
}
func (h *Handler) create(w http.ResponseWriter, r *http.Request) {
	s, ok := h.session(w, r)
	if !ok {
		return
	}
	in, err := request.Decode[struct {
		OrganizationID       string    `json:"organization_id"`
		Title                string    `json:"title"`
		Summary              string    `json:"summary"`
		Description          string    `json:"description"`
		StartsAt             time.Time `json:"starts_at"`
		EndsAt               time.Time `json:"ends_at"`
		RegistrationOpensAt  time.Time `json:"registration_opens_at"`
		RegistrationClosesAt time.Time `json:"registration_closes_at"`
		TeamDeadline         time.Time `json:"team_deadline"`
		SubmissionDeadline   time.Time `json:"submission_deadline"`
		Capacity             int       `json:"capacity"`
		TeamMin              int       `json:"team_min"`
		TeamMax              int       `json:"team_max"`
	}](r)
	if err != nil {
		h.err.Handle(w, r, err)
		return
	}
	var allowed bool
	err = h.pool.QueryRow(r.Context(), `SELECT EXISTS(SELECT 1 FROM organization_members WHERE organization_id=$1 AND college_id=$2 AND user_id=$3 AND role='manager') OR $4`, in.OrganizationID, s.CollegeID, s.UserID, s.CampusAdmin).Scan(&allowed)
	if err != nil {
		h.err.Handle(w, r, err)
		return
	}
	if !allowed {
		h.fail(w, r, 403, "organizer_required", "organization manager access is required", nil)
		return
	}
	if len(strings.TrimSpace(in.Title)) < 3 || len(strings.TrimSpace(in.Summary)) < 1 || in.Capacity < 1 || in.Capacity > 5000 || in.TeamMin < 1 || in.TeamMin > in.TeamMax || in.TeamMax > 20 {
		h.fail(w, r, 422, "event_invalid", "event details or limits are invalid", nil)
		return
	}
	var id string
	err = h.pool.QueryRow(r.Context(), `INSERT INTO campus_events(college_id,organization_id,created_by,title,summary,description,starts_at,ends_at,registration_opens_at,registration_closes_at,team_deadline,submission_deadline,capacity,team_min,team_max) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15) RETURNING id::text`, s.CollegeID, in.OrganizationID, s.UserID, strings.TrimSpace(in.Title), strings.TrimSpace(in.Summary), strings.TrimSpace(in.Description), in.StartsAt, in.EndsAt, in.RegistrationOpensAt, in.RegistrationClosesAt, in.TeamDeadline, in.SubmissionDeadline, in.Capacity, in.TeamMin, in.TeamMax).Scan(&id)
	if err != nil {
		h.err.Handle(w, r, err)
		return
	}
	_ = response.Created(w, map[string]string{"id": id, "state": "draft"})
}
func (h *Handler) managed(w http.ResponseWriter, r *http.Request) {
	s, ok := h.session(w, r)
	if !ok {
		return
	}
	rows, err := h.pool.Query(r.Context(), `SELECT e.id::text,e.title,e.state,e.starts_at,o.name FROM campus_events e JOIN organizations o ON o.id=e.organization_id AND o.college_id=e.college_id WHERE e.college_id=$1 AND (EXISTS(SELECT 1 FROM organization_members m WHERE m.organization_id=e.organization_id AND m.user_id=$2 AND m.role='manager') OR $3) ORDER BY e.created_at DESC LIMIT 100`, s.CollegeID, s.UserID, s.CampusAdmin)
	if err != nil {
		h.err.Handle(w, r, err)
		return
	}
	defer rows.Close()
	items := []map[string]any{}
	for rows.Next() {
		var id, title, state, org string
		var starts time.Time
		if err = rows.Scan(&id, &title, &state, &starts, &org); err != nil {
			h.err.Handle(w, r, err)
			return
		}
		items = append(items, map[string]any{"id": id, "title": title, "state": state, "starts_at": starts, "organization": org})
	}
	_ = response.OK(w, map[string]any{"items": items})
}
func (h *Handler) organizerOrgs(w http.ResponseWriter, r *http.Request) {
	s, ok := h.session(w, r)
	if !ok {
		return
	}
	rows, err := h.pool.Query(r.Context(), `SELECT o.id::text,o.name FROM organizations o WHERE o.college_id=$1 AND (EXISTS(SELECT 1 FROM organization_members m WHERE m.organization_id=o.id AND m.college_id=o.college_id AND m.user_id=$2 AND m.role='manager') OR $3) AND o.kind IN ('club','event_body','innovation_cell') ORDER BY o.name,o.id`, s.CollegeID, s.UserID, s.CampusAdmin)
	if err != nil {
		h.err.Handle(w, r, err)
		return
	}
	defer rows.Close()
	items := []map[string]string{}
	for rows.Next() {
		var id, name string
		if err = rows.Scan(&id, &name); err != nil {
			h.err.Handle(w, r, err)
			return
		}
		items = append(items, map[string]string{"id": id, "name": name})
	}
	_ = response.OK(w, map[string]any{"items": items})
}
func (h *Handler) detail(w http.ResponseWriter, r *http.Request) {
	s, ok := h.session(w, r)
	if !ok {
		return
	}
	var out map[string]any
	var id, title, summary, description, state string
	var starts, ends, opens, closes, team, submission time.Time
	var capacity, min, max int
	var published *time.Time
	err := h.pool.QueryRow(r.Context(), `SELECT id::text,title,summary,description,state,starts_at,ends_at,registration_opens_at,registration_closes_at,team_deadline,submission_deadline,capacity,team_min,team_max,results_published_at FROM campus_events WHERE id=$1 AND college_id=$2 AND (state='published' OR EXISTS(SELECT 1 FROM organization_members m WHERE m.organization_id=campus_events.organization_id AND m.user_id=$3 AND m.role='manager') OR $4)`, chi.URLParam(r, "id"), s.CollegeID, s.UserID, s.CampusAdmin).Scan(&id, &title, &summary, &description, &state, &starts, &ends, &opens, &closes, &team, &submission, &capacity, &min, &max, &published)
	if err != nil {
		h.fail(w, r, 404, "event_not_found", "event was not found", err)
		return
	}
	var teamID string
	var regState string
	var registeredCount int
	_ = h.pool.QueryRow(r.Context(), `SELECT state FROM event_registrations WHERE event_id=$1 AND user_id=$2`, id, s.UserID).Scan(&regState)
	_ = h.pool.QueryRow(r.Context(), `SELECT team_id::text FROM event_team_members WHERE event_id=$1 AND user_id=$2`, id, s.UserID).Scan(&teamID)
	if err = h.pool.QueryRow(r.Context(), `SELECT count(*) FROM event_registrations WHERE event_id=$1 AND state='registered'`, id).Scan(&registeredCount); err != nil {
		h.err.Handle(w, r, err)
		return
	}
	out = map[string]any{"id": id, "title": title, "summary": summary, "description": description, "state": state, "starts_at": starts, "ends_at": ends, "registration_opens_at": opens, "registration_closes_at": closes, "team_deadline": team, "submission_deadline": submission, "capacity": capacity, "registered_count": registeredCount, "team_min": min, "team_max": max, "is_organizer": h.manager(r, s, id), "registration_state": registrationOrEmpty(regState), "team_id": teamID}
	if published != nil {
		out["results_published_at"] = published
	}
	_ = response.OK(w, out)
}
func registrationOrEmpty(v string) string {
	if v == "" {
		return "none"
	}
	return v
}
func (h *Handler) publish(w http.ResponseWriter, r *http.Request) {
	s, ok := h.session(w, r)
	if !ok {
		return
	}
	id := chi.URLParam(r, "id")
	if !h.manager(r, s, id) {
		h.fail(w, r, 403, "organizer_required", "event manager access is required", nil)
		return
	}
	tag, err := h.pool.Exec(r.Context(), `UPDATE campus_events SET state='published',version=version+1,updated_at=clock_timestamp() WHERE id=$1 AND college_id=$2 AND state='draft'`, id, s.CollegeID)
	if err != nil {
		h.err.Handle(w, r, err)
		return
	}
	if tag.RowsAffected() != 1 {
		h.fail(w, r, 409, "event_state_conflict", "only a draft event can be published", nil)
		return
	}
	_ = response.OK(w, map[string]string{"state": "published"})
}
func (h *Handler) addTrack(w http.ResponseWriter, r *http.Request) {
	s, ok := h.session(w, r)
	if !ok {
		return
	}
	id := chi.URLParam(r, "id")
	if !h.manager(r, s, id) {
		h.fail(w, r, 403, "organizer_required", "event manager access is required", nil)
		return
	}
	in, err := request.Decode[struct {
		Name        string `json:"name"`
		Description string `json:"description"`
		Capacity    *int   `json:"capacity"`
	}](r)
	if err != nil {
		h.err.Handle(w, r, err)
		return
	}
	var track string
	err = h.pool.QueryRow(r.Context(), `INSERT INTO event_tracks(college_id,event_id,name,description,capacity) SELECT $1,id,$3,$4,$5 FROM campus_events WHERE id=$2 AND college_id=$1 AND state='draft' RETURNING id::text`, s.CollegeID, id, strings.TrimSpace(in.Name), strings.TrimSpace(in.Description), in.Capacity).Scan(&track)
	if err != nil {
		h.err.Handle(w, r, err)
		return
	}
	_ = response.Created(w, map[string]string{"id": track})
}
func (h *Handler) listTracks(w http.ResponseWriter, r *http.Request) {
	s, ok := h.session(w, r)
	if !ok {
		return
	}
	id := chi.URLParam(r, "id")
	var visible bool
	if err := h.pool.QueryRow(r.Context(), `SELECT EXISTS(SELECT 1 FROM campus_events WHERE id=$1 AND college_id=$2 AND (state='published' OR EXISTS(SELECT 1 FROM organization_members m WHERE m.organization_id=campus_events.organization_id AND m.user_id=$3 AND m.role='manager') OR $4))`, id, s.CollegeID, s.UserID, s.CampusAdmin).Scan(&visible); err != nil {
		h.err.Handle(w, r, err)
		return
	}
	if !visible {
		h.fail(w, r, 404, "event_not_found", "event was not found", nil)
		return
	}
	rows, err := h.pool.Query(r.Context(), `SELECT id::text,name,description,capacity FROM event_tracks WHERE event_id=$1 AND college_id=$2 ORDER BY name,id`, id, s.CollegeID)
	if err != nil {
		h.err.Handle(w, r, err)
		return
	}
	defer rows.Close()
	items := []map[string]any{}
	for rows.Next() {
		var track, name, description string
		var capacity *int
		if err = rows.Scan(&track, &name, &description, &capacity); err != nil {
			h.err.Handle(w, r, err)
			return
		}
		items = append(items, map[string]any{"id": track, "name": name, "description": description, "capacity": capacity})
	}
	_ = response.OK(w, map[string]any{"items": items})
}
func (h *Handler) registerEvent(w http.ResponseWriter, r *http.Request) {
	s, ok := h.session(w, r)
	if !ok {
		return
	}
	id := chi.URLParam(r, "id")
	in, err := request.Decode[struct {
		TrackID string `json:"track_id"`
	}](r)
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
	var capacity int
	var state string
	var open bool
	err = tx.QueryRow(r.Context(), `SELECT capacity,state,registration_opens_at<=clock_timestamp() AND registration_closes_at>clock_timestamp() FROM campus_events WHERE id=$1 AND college_id=$2 FOR UPDATE`, id, s.CollegeID).Scan(&capacity, &state, &open)
	if err != nil {
		h.fail(w, r, 404, "event_not_found", "event was not found", err)
		return
	}
	if state != "published" || !open {
		h.fail(w, r, 409, "registration_closed", "registration is not open", nil)
		return
	}
	var current string
	if err = tx.QueryRow(r.Context(), `SELECT state FROM event_registrations WHERE event_id=$1 AND user_id=$2`, id, s.UserID).Scan(&current); err == nil && current != "cancelled" {
		h.fail(w, r, 409, "already_registered", "registration already exists", nil)
		return
	}
	var trackCapacity *int
	if in.TrackID != "" {
		if err = tx.QueryRow(r.Context(), `SELECT capacity FROM event_tracks WHERE id=$1 AND event_id=$2 AND college_id=$3`, in.TrackID, id, s.CollegeID).Scan(&trackCapacity); err != nil {
			h.fail(w, r, 422, "event_track_invalid", "event track was not found", err)
			return
		}
	}
	var count int
	if err = tx.QueryRow(r.Context(), `SELECT count(*) FROM event_registrations WHERE event_id=$1 AND state='registered'`, id).Scan(&count); err != nil {
		h.err.Handle(w, r, err)
		return
	}
	next := "registered"
	if count >= capacity {
		next = "waitlisted"
	}
	if trackCapacity != nil {
		var trackCount int
		if err = tx.QueryRow(r.Context(), `SELECT count(*) FROM event_registrations WHERE event_id=$1 AND track_id=$2 AND state='registered'`, id, in.TrackID).Scan(&trackCount); err != nil {
			h.err.Handle(w, r, err)
			return
		}
		if trackCount >= *trackCapacity {
			next = "waitlisted"
		}
	}
	_, err = tx.Exec(r.Context(), `INSERT INTO event_registrations(college_id,event_id,user_id,track_id,state) VALUES($1,$2,$3,NULLIF($4,'')::uuid,$5) ON CONFLICT(event_id,user_id) DO UPDATE SET track_id=EXCLUDED.track_id,state=EXCLUDED.state,registered_at=clock_timestamp(),updated_at=clock_timestamp()`, s.CollegeID, id, s.UserID, in.TrackID, next)
	if err == nil {
		err = tx.Commit(r.Context())
	}
	if err != nil {
		h.err.Handle(w, r, err)
		return
	}
	_ = response.Created(w, map[string]string{"state": next})
}
func (h *Handler) cancelRegistration(w http.ResponseWriter, r *http.Request) {
	s, ok := h.session(w, r)
	if !ok {
		return
	}
	id := chi.URLParam(r, "id")
	tx, err := h.pool.Begin(r.Context())
	if err != nil {
		h.err.Handle(w, r, err)
		return
	}
	defer tx.Rollback(r.Context())
	if _, err = tx.Exec(r.Context(), `SELECT id FROM campus_events WHERE id=$1 AND college_id=$2 FOR UPDATE`, id, s.CollegeID); err != nil {
		h.fail(w, r, 404, "event_not_found", "event was not found", err)
		return
	}
	var was string
	if err = tx.QueryRow(r.Context(), `SELECT state FROM event_registrations WHERE event_id=$1 AND user_id=$2 AND college_id=$3 FOR UPDATE`, id, s.UserID, s.CollegeID).Scan(&was); err != nil {
		h.fail(w, r, 404, "registration_not_found", "registration was not found", err)
		return
	}
	var onTeam bool
	if err = tx.QueryRow(r.Context(), `SELECT EXISTS(SELECT 1 FROM event_team_members WHERE event_id=$1 AND user_id=$2)`, id, s.UserID).Scan(&onTeam); err != nil {
		h.err.Handle(w, r, err)
		return
	}
	if onTeam {
		h.fail(w, r, 409, "leave_team_first", "leave the event team before cancelling registration", nil)
		return
	}
	if _, err = tx.Exec(r.Context(), `UPDATE event_registrations SET state='cancelled',updated_at=clock_timestamp() WHERE event_id=$1 AND user_id=$2`, id, s.UserID); err == nil && was == "registered" {
		_, err = tx.Exec(r.Context(), `WITH event AS (SELECT capacity FROM campus_events WHERE id=$1), next AS (SELECT r.id FROM event_registrations r CROSS JOIN event e LEFT JOIN event_tracks t ON t.id=r.track_id AND t.event_id=r.event_id WHERE r.event_id=$1 AND r.state='waitlisted' AND (SELECT count(*) FROM event_registrations WHERE event_id=$1 AND state='registered')<e.capacity AND (t.capacity IS NULL OR (SELECT count(*) FROM event_registrations WHERE event_id=$1 AND track_id=r.track_id AND state='registered')<t.capacity) ORDER BY r.registered_at,r.id FOR UPDATE OF r SKIP LOCKED LIMIT 1) UPDATE event_registrations SET state='registered',updated_at=clock_timestamp() WHERE id=(SELECT id FROM next)`, id)
	}
	if err == nil {
		err = tx.Commit(r.Context())
	}
	if err != nil {
		h.err.Handle(w, r, err)
		return
	}
	_ = response.OK(w, map[string]string{"state": "cancelled"})
}
func (h *Handler) createTeam(w http.ResponseWriter, r *http.Request) {
	s, ok := h.session(w, r)
	if !ok {
		return
	}
	in, err := request.Decode[struct {
		Name    string `json:"name"`
		TrackID string `json:"track_id"`
	}](r)
	if err != nil {
		h.err.Handle(w, r, err)
		return
	}
	id := chi.URLParam(r, "id")
	var codeBytes [32]byte
	if _, err = rand.Read(codeBytes[:]); err != nil {
		h.err.Handle(w, r, err)
		return
	}
	code := hex.EncodeToString(codeBytes[:])
	hash := sha256.Sum256([]byte(code))
	tx, err := h.pool.Begin(r.Context())
	if err != nil {
		h.err.Handle(w, r, err)
		return
	}
	defer tx.Rollback(r.Context())
	var deadline time.Time
	err = tx.QueryRow(r.Context(), `SELECT e.team_deadline FROM campus_events e JOIN event_registrations r ON r.event_id=e.id AND r.user_id=$3 AND r.state='registered' WHERE e.id=$1 AND e.college_id=$2 AND e.state='published' AND e.team_deadline>clock_timestamp() FOR UPDATE OF e`, id, s.CollegeID, s.UserID).Scan(&deadline)
	if err != nil {
		h.fail(w, r, 409, "team_unavailable", "registered participant and open team formation are required", err)
		return
	}
	var team string
	err = tx.QueryRow(r.Context(), `INSERT INTO event_teams(college_id,event_id,track_id,name,leader_id,join_code_hash) VALUES($1,$2,NULLIF($3,'')::uuid,$4,$5,$6) RETURNING id::text`, s.CollegeID, id, in.TrackID, strings.TrimSpace(in.Name), s.UserID, hash[:]).Scan(&team)
	if err == nil {
		_, err = tx.Exec(r.Context(), `INSERT INTO event_team_members(college_id,event_id,team_id,user_id) VALUES($1,$2,$3,$4)`, s.CollegeID, id, team, s.UserID)
	}
	if err == nil {
		err = tx.Commit(r.Context())
	}
	if err != nil {
		h.err.Handle(w, r, err)
		return
	}
	_ = response.Created(w, map[string]string{"id": team, "join_code": code})
}
func (h *Handler) joinTeam(w http.ResponseWriter, r *http.Request) {
	s, ok := h.session(w, r)
	if !ok {
		return
	}
	in, err := request.Decode[struct {
		JoinCode string `json:"join_code"`
	}](r)
	if err != nil {
		h.err.Handle(w, r, err)
		return
	}
	hash := sha256.Sum256([]byte(strings.TrimSpace(in.JoinCode)))
	id := chi.URLParam(r, "id")
	tx, err := h.pool.Begin(r.Context())
	if err != nil {
		h.err.Handle(w, r, err)
		return
	}
	defer tx.Rollback(r.Context())
	var team, college string
	err = tx.QueryRow(r.Context(), `SELECT t.id::text,t.college_id::text FROM event_teams t JOIN campus_events e ON e.id=t.event_id JOIN event_registrations r ON r.event_id=e.id AND r.user_id=$3 AND r.state='registered' AND t.track_id IS NOT DISTINCT FROM r.track_id WHERE t.event_id=$1 AND t.join_code_hash=$4 AND e.college_id=$2 AND e.state='published' AND e.team_deadline>clock_timestamp() FOR UPDATE OF t`, id, s.CollegeID, s.UserID, hash[:]).Scan(&team, &college)
	if err != nil {
		h.fail(w, r, 404, "team_unavailable", "team could not be joined", err)
		return
	}
	var size, max int
	if err = tx.QueryRow(r.Context(), `SELECT count(m.user_id),e.team_max FROM event_team_members m JOIN campus_events e ON e.id=m.event_id WHERE m.team_id=$1 GROUP BY e.team_max`, team).Scan(&size, &max); err != nil || size >= max {
		h.fail(w, r, 409, "team_full", "team is full", err)
		return
	}
	_, err = tx.Exec(r.Context(), `INSERT INTO event_team_members(college_id,event_id,team_id,user_id) VALUES($1,$2,$3,$4)`, college, id, team, s.UserID)
	if err == nil {
		err = tx.Commit(r.Context())
	}
	if err != nil {
		h.fail(w, r, 409, "already_on_team", "participant is already assigned to a team", err)
		return
	}
	_ = response.OK(w, map[string]string{"team_id": team})
}
func (h *Handler) leaveTeam(w http.ResponseWriter, r *http.Request) {
	s, ok := h.session(w, r)
	if !ok {
		return
	}
	tx, err := h.pool.Begin(r.Context())
	if err != nil {
		h.err.Handle(w, r, err)
		return
	}
	defer tx.Rollback(r.Context())
	eventID := chi.URLParam(r, "id")
	var teamID, leader string
	if err = tx.QueryRow(r.Context(), `SELECT t.id::text,t.leader_id::text FROM event_team_members m JOIN event_teams t ON t.id=m.team_id JOIN campus_events e ON e.id=m.event_id WHERE m.event_id=$1 AND m.user_id=$2 AND e.college_id=$3 AND e.team_deadline>clock_timestamp() FOR UPDATE OF t`, eventID, s.UserID, s.CollegeID).Scan(&teamID, &leader); err != nil {
		h.fail(w, r, 409, "team_unavailable", "team membership could not be changed", err)
		return
	}
	if leader == s.UserID {
		var successor string
		err = tx.QueryRow(r.Context(), `SELECT user_id::text FROM event_team_members WHERE team_id=$1 AND user_id<>$2 ORDER BY joined_at,user_id LIMIT 1`, teamID, s.UserID).Scan(&successor)
		if err == nil {
			_, err = tx.Exec(r.Context(), `UPDATE event_teams SET leader_id=$2 WHERE id=$1`, teamID, successor)
		} else if errors.Is(err, pgx.ErrNoRows) {
			err = nil
			_, err = tx.Exec(r.Context(), `DELETE FROM event_teams WHERE id=$1`, teamID)
		}
	}
	if err == nil {
		_, err = tx.Exec(r.Context(), `DELETE FROM event_team_members WHERE team_id=$1 AND user_id=$2`, teamID, s.UserID)
	}
	if err == nil {
		err = tx.Commit(r.Context())
	}
	if err != nil {
		h.err.Handle(w, r, err)
		return
	}
	_ = response.OK(w, map[string]bool{"left": true})
}

func (h *Handler) submit(w http.ResponseWriter, r *http.Request) {
	s, ok := h.session(w, r)
	if !ok {
		return
	}
	in, err := request.Decode[struct {
		Summary    string `json:"summary"`
		ProjectURL string `json:"project_url"`
		DemoURL    string `json:"demo_url"`
	}](r)
	if err != nil {
		h.err.Handle(w, r, err)
		return
	}
	if strings.TrimSpace(in.Summary) == "" || len(in.Summary) > 4000 {
		h.fail(w, r, 422, "submission_invalid", "submission summary is required and must be under 4000 characters", nil)
		return
	}
	key := r.Header.Get("Idempotency-Key")
	if key == "" {
		h.fail(w, r, 400, "idempotency_key_required", "Idempotency-Key is required", nil)
		return
	}
	id := chi.URLParam(r, "id")
	payload, _ := json.Marshal(in)
	hash := sha256.Sum256(payload)
	receipt := sha256.Sum256(append([]byte("peergit-event-receipt-v1\x00"), payload...))
	tx, err := h.pool.Begin(r.Context())
	if err != nil {
		h.err.Handle(w, r, err)
		return
	}
	defer tx.Rollback(r.Context())
	var team string
	err = tx.QueryRow(r.Context(), `SELECT m.team_id::text FROM event_team_members m JOIN event_registrations reg ON reg.event_id=m.event_id AND reg.user_id=m.user_id AND reg.state='registered' JOIN campus_events e ON e.id=m.event_id WHERE e.id=$1 AND e.college_id=$2 AND e.state='published' AND e.ends_at>clock_timestamp() AND m.user_id=$3`, id, s.CollegeID, s.UserID).Scan(&team)
	if err != nil {
		h.fail(w, r, 403, "team_required", "an active event team is required", err)
		return
	}
	var size, min int
	if err = tx.QueryRow(r.Context(), `SELECT count(*),e.team_min FROM event_team_members m JOIN campus_events e ON e.id=m.event_id WHERE m.team_id=$1 GROUP BY e.team_min`, team).Scan(&size, &min); err != nil || size < min {
		h.fail(w, r, 409, "team_incomplete", "team does not meet the event minimum size", err)
		return
	}
	scope := idempotency.Scope{TenantID: s.CollegeID, ActorID: s.UserID, Operation: "event_submission/" + id, Key: key}
	reserved, err := idempotency.Reserve(r.Context(), tx, scope, hash)
	if err != nil {
		h.fail(w, r, 409, "idempotency_conflict", "submission key conflicts with an earlier request", err)
		return
	}
	if reserved.Replay {
		_ = tx.Commit(r.Context())
		w.Header().Set("Idempotent-Replay", "true")
		var envelope map[string]any
		if err = json.Unmarshal(reserved.Body, &envelope); err != nil {
			h.err.Handle(w, r, err)
			return
		}
		envelope["request_id"] = r.Header.Get("X-Request-ID")
		replayBody, marshalErr := json.Marshal(envelope)
		if marshalErr != nil {
			h.err.Handle(w, r, marshalErr)
			return
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.WriteHeader(reserved.Status)
		_, _ = w.Write(append(replayBody, '\n'))
		return
	}
	var submission string
	var onTime bool
	var received time.Time
	err = tx.QueryRow(r.Context(), `INSERT INTO event_submissions(college_id,event_id,team_id,submitted_by,idempotency_key,request_hash,payload,receipt_sha256,on_time,received_at) SELECT $1,$2,$3,$4,$5,$6,$7,$8,clock_timestamp()<=submission_deadline,clock_timestamp() FROM campus_events WHERE id=$2 AND college_id=$1 AND state='published' AND ends_at>clock_timestamp() RETURNING id::text,on_time,received_at`, s.CollegeID, id, team, s.UserID, key, hash[:], payload, receipt[:]).Scan(&submission, &onTime, &received)
	if err != nil {
		h.fail(w, r, 409, "submission_closed", "submission deadline has passed or team already submitted", err)
		return
	}
	jobPayload, _ := json.Marshal(map[string]string{"submission_id": submission})
	jobID, err := jobs.EnqueueTx(r.Context(), tx, s.CollegeID, s.UserID, "event_submission_verify", "event-submission:"+submission, jobPayload, nil)
	if err == nil {
		_, err = tx.Exec(r.Context(), `UPDATE event_submissions SET job_id=$2 WHERE id=$1`, submission, jobID)
	}
	receiptData := map[string]any{"id": submission, "received_at": received, "on_time": onTime, "verification_state": "pending", "receipt_sha256": hex.EncodeToString(receipt[:])}
	resultBody, _ := json.Marshal(map[string]any{"data": receiptData, "error": nil, "request_id": r.Header.Get("X-Request-ID")})
	if err == nil {
		err = idempotency.Complete(r.Context(), tx, scope, http.StatusCreated, resultBody)
	}
	if err == nil {
		err = tx.Commit(r.Context())
	}
	if err != nil {
		h.err.Handle(w, r, err)
		return
	}
	_ = response.Created(w, receiptData)
}
func (h *Handler) submissions(w http.ResponseWriter, r *http.Request) {
	s, ok := h.session(w, r)
	if !ok {
		return
	}
	id := chi.URLParam(r, "id")
	manager := h.manager(r, s, id)
	rows, err := h.pool.Query(r.Context(), `SELECT s.id::text,s.team_id::text,s.submitted_by::text,s.received_at,s.on_time,s.verification_state,encode(s.receipt_sha256,'hex'),CASE WHEN $3 OR e.results_published_at IS NOT NULL THEN COALESCE(s.result_label,'') ELSE '' END,CASE WHEN $3 OR e.results_published_at IS NOT NULL THEN s.result_feedback ELSE '' END FROM event_submissions s JOIN campus_events e ON e.id=s.event_id AND e.college_id=s.college_id WHERE s.event_id=$1 AND s.college_id=$2 AND ($3 OR EXISTS(SELECT 1 FROM event_team_members m WHERE m.team_id=s.team_id AND m.user_id=$4)) ORDER BY s.received_at,s.id`, id, s.CollegeID, manager, s.UserID)
	if err != nil {
		h.err.Handle(w, r, err)
		return
	}
	defer rows.Close()
	items := []map[string]any{}
	for rows.Next() {
		var sid, team, submitter, state, receipt, label, feedback string
		var received time.Time
		var ontime bool
		if err = rows.Scan(&sid, &team, &submitter, &received, &ontime, &state, &receipt, &label, &feedback); err != nil {
			h.err.Handle(w, r, err)
			return
		}
		items = append(items, map[string]any{"id": sid, "team_id": team, "submitted_by": submitter, "received_at": received, "on_time": ontime, "verification_state": state, "receipt_sha256": receipt, "result_label": label, "result_feedback": feedback})
	}
	_ = response.OK(w, map[string]any{"items": items})
}
func (h *Handler) retry(w http.ResponseWriter, r *http.Request) {
	s, ok := h.session(w, r)
	if !ok {
		return
	}
	eventID, submissionID := chi.URLParam(r, "id"), chi.URLParam(r, "submissionID")
	if !h.manager(r, s, eventID) {
		h.fail(w, r, 403, "organizer_required", "event manager access is required", nil)
		return
	}
	var jobID, actor string
	err := h.pool.QueryRow(r.Context(), `SELECT job_id::text,submitted_by::text FROM event_submissions WHERE id=$1 AND event_id=$2 AND college_id=$3 AND verification_state='failed'`, submissionID, eventID, s.CollegeID).Scan(&jobID, &actor)
	if err != nil {
		h.fail(w, r, 404, "submission_not_retryable", "failed submission was not found", err)
		return
	}
	if err = (jobs.Queue{Pool: h.pool}).RequeueDead(r.Context(), jobID); err != nil {
		h.err.Handle(w, r, err)
		return
	}
	_, err = h.pool.Exec(r.Context(), `UPDATE event_submissions SET verification_state='pending',failure_code=NULL WHERE id=$1`, submissionID)
	if err != nil {
		h.err.Handle(w, r, err)
		return
	}
	_ = response.OK(w, map[string]string{"verification_state": "pending"})
	_ = actor
}
func (h *Handler) saveResult(w http.ResponseWriter, r *http.Request) {
	s, ok := h.session(w, r)
	if !ok {
		return
	}
	eventID, submissionID := chi.URLParam(r, "id"), chi.URLParam(r, "submissionID")
	if !h.manager(r, s, eventID) {
		h.fail(w, r, 403, "organizer_required", "event manager access is required", nil)
		return
	}
	in, err := request.Decode[struct {
		Label    string `json:"label"`
		Feedback string `json:"feedback"`
	}](r)
	if err != nil {
		h.err.Handle(w, r, err)
		return
	}
	tag, err := h.pool.Exec(r.Context(), `UPDATE event_submissions SET result_label=$3,result_feedback=$4,reviewed_by=$5,reviewed_at=clock_timestamp() WHERE id=$1 AND event_id=$2 AND verification_state='verified' AND EXISTS(SELECT 1 FROM campus_events WHERE id=$2 AND results_published_at IS NULL)`, submissionID, eventID, strings.TrimSpace(in.Label), strings.TrimSpace(in.Feedback), s.UserID)
	if err != nil {
		h.err.Handle(w, r, err)
		return
	}
	if tag.RowsAffected() != 1 {
		h.fail(w, r, 409, "result_unavailable", "verified submission could not be updated", nil)
		return
	}
	_ = response.OK(w, map[string]bool{"saved": true})
}
func (h *Handler) publishResults(w http.ResponseWriter, r *http.Request) {
	s, ok := h.session(w, r)
	if !ok {
		return
	}
	id := chi.URLParam(r, "id")
	if !h.manager(r, s, id) {
		h.fail(w, r, 403, "organizer_required", "event manager access is required", nil)
		return
	}
	tag, err := h.pool.Exec(r.Context(), `UPDATE campus_events SET results_published_at=clock_timestamp(),version=version+1 WHERE id=$1 AND college_id=$2 AND results_published_at IS NULL AND ends_at<=clock_timestamp()`, id, s.CollegeID)
	if err != nil {
		h.err.Handle(w, r, err)
		return
	}
	if tag.RowsAffected() != 1 {
		h.fail(w, r, 409, "results_not_publishable", "event must have ended and results must be unpublished", nil)
		return
	}
	_ = response.OK(w, map[string]bool{"published": true})
}
func (h *Handler) exportCSV(w http.ResponseWriter, r *http.Request) {
	s, ok := h.session(w, r)
	if !ok {
		return
	}
	id := chi.URLParam(r, "id")
	if !h.manager(r, s, id) {
		h.fail(w, r, 403, "organizer_required", "event manager access is required", nil)
		return
	}
	rows, err := h.pool.Query(r.Context(), `SELECT r.user_id::text,r.state,COALESCE(t.name,''),COALESCE(to_char(sub.received_at,'YYYY-MM-DD"T"HH24:MI:SSOF'),''),COALESCE(sub.on_time::text,''),COALESCE(sub.verification_state,''),COALESCE(sub.result_label,'') FROM event_registrations r LEFT JOIN event_team_members m ON m.event_id=r.event_id AND m.user_id=r.user_id LEFT JOIN event_teams t ON t.id=m.team_id LEFT JOIN event_submissions sub ON sub.team_id=t.id WHERE r.event_id=$1 AND r.college_id=$2 ORDER BY r.registered_at,r.user_id`, id, s.CollegeID)
	if err != nil {
		h.err.Handle(w, r, err)
		return
	}
	defer rows.Close()
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=event-%s.csv", id))
	_, _ = w.Write([]byte("user_id,registration,team,received_at,on_time,verification,result\r\n"))
	for rows.Next() {
		var fields [7]string
		if err = rows.Scan(&fields[0], &fields[1], &fields[2], &fields[3], &fields[4], &fields[5], &fields[6]); err != nil {
			h.err.Handle(w, r, err)
			return
		}
		for i, v := range fields {
			fields[i] = csv(v)
		}
		_, _ = fmt.Fprintf(w, "%s\r\n", strings.Join(fields[:], ","))
	}
}
func csv(s string) string {
	if strings.HasPrefix(strings.TrimSpace(s), "=") || strings.HasPrefix(strings.TrimSpace(s), "+") || strings.HasPrefix(strings.TrimSpace(s), "-") || strings.HasPrefix(strings.TrimSpace(s), "@") {
		s = "'" + s
	}
	return `"` + strings.ReplaceAll(s, `"`, `""`) + `"`
}
func (h *Handler) fail(w http.ResponseWriter, r *http.Request, status int, code, message string, cause error) {
	h.err.Handle(w, r, errormanager.New(status, code, message, cause))
}

func VerifyJob(pool *pgxpool.Pool) jobs.Handler {
	return func(ctx context.Context, c jobs.Claim) (string, error) {
		var id string
		var payload, stored []byte
		err := pool.QueryRow(ctx, `SELECT id::text,payload,receipt_sha256 FROM event_submissions WHERE id=$1 AND job_id=$2`, jsonID(c.Payload), c.ID).Scan(&id, &payload, &stored)
		if err != nil {
			return "", err
		}
		var content struct {
			Summary    string `json:"summary"`
			ProjectURL string `json:"project_url"`
			DemoURL    string `json:"demo_url"`
		}
		if err = json.Unmarshal(payload, &content); err != nil {
			return "", &jobs.PermanentError{Code: "receipt_payload_invalid", Err: err}
		}
		canonical, _ := json.Marshal(content)
		sum := sha256.Sum256(append([]byte("peergit-event-receipt-v1\x00"), canonical...))
		if !equal(sum[:], stored) {
			_, _ = pool.Exec(ctx, `UPDATE event_submissions SET verification_state='failed',failure_code='receipt_hash_mismatch',verification_attempts=verification_attempts+1 WHERE id=$1`, id)
			return "", &jobs.PermanentError{Code: "receipt_hash_mismatch", Err: fmt.Errorf("receipt hash mismatch")}
		}
		_, err = pool.Exec(ctx, `UPDATE event_submissions SET verification_state='verified',verified_at=clock_timestamp(),failure_code=NULL,verification_attempts=verification_attempts+1 WHERE id=$1`, id)
		if c.Attempt >= 3 {
			_, _ = pool.Exec(ctx, `UPDATE event_submissions SET verification_state='failed',failure_code='verification_failed',verification_attempts=verification_attempts+1 WHERE id=$1 AND verification_state='pending'`, id)
		}
		return "", err
	}
}
func jsonID(b []byte) string {
	var v struct {
		ID string `json:"submission_id"`
	}
	_ = json.Unmarshal(b, &v)
	return v.ID
}
func equal(a, b []byte) bool { return string(a) == string(b) }
