package academic

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"

	"peergit/internal/identity"
	"peergit/internal/platform/audit"
	"peergit/internal/platform/http/request"
	"peergit/internal/platform/http/response"
)

func (h *Handler) registerPBL(api chi.Router) {
	api.Get("/academic/pbl", h.pblWorkspace)
	api.Get("/academic/pbl/setup", h.pblSetupCatalog)
	api.Get("/academic/pbl/registrations", h.pblRegistrations)
	api.Get("/academic/pbl/teams/{team}/audit.csv", h.exportPBLAudit)
	write := api.With(h.auth.RequireCSRF)
	write.Post("/academic/pbl/courses", h.createCourseFor(true))
	write.Post("/academic/pbl/terms", h.createPBLTerm)
	write.Post("/academic/pbl/courses/{id}/cohorts", h.createCohortFor(true))
	write.Post("/academic/pbl/cohorts/{id}/enrollments", h.enrollStudentFor(true))
	write.Post("/academic/pbl/offerings", h.publishPBLOffering)
	write.Put("/academic/pbl/offerings/{offering}/audience", h.updatePBLOfferingAudience)
	write.Post("/academic/pbl/offerings/{offering}/teams", h.registerPBLTeam)
	write.Put("/academic/pbl/teams/{team}/confirm", h.confirmPBLRegistration)
	write.Put("/academic/pbl/teams/{team}/faculty", h.assignPBLFaculty)
	write.Post("/academic/pbl/teams/{team}/idea", h.submitPBLIdea)
	write.Put("/academic/pbl/teams/{team}/idea", h.reviewPBLIdea)
	write.Put("/academic/pbl/teams/{team}/attendance", h.recordPBLAttendance)
}

func (h *Handler) pblSession(w http.ResponseWriter, r *http.Request) (identity.Session, bool) {
	s, ok := h.session(w, r)
	if ok && s.AccountType != "campus" && !s.Faculty {
		h.fail(w, r, http.StatusForbidden, "campus_scope_required", "verified campus access is required", nil)
		return s, false
	}
	return s, ok
}

func canCoordinatePBL(s identity.Session) bool {
	return s.PBLCoordinator && s.MFAEnabled && s.MFAFresh
}

func (h *Handler) coordinator(w http.ResponseWriter, r *http.Request) (identity.Session, bool) {
	s, ok := h.pblSession(w, r)
	if ok && !canCoordinatePBL(s) {
		h.fail(w, r, http.StatusForbidden, "pbl_coordinator_required", "a PBL coordinator with a recently verified authenticator is required", nil)
		return s, false
	}
	return s, ok
}

func (h *Handler) createPBLTerm(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.coordinator(w, r); ok {
		h.createTerm(w, r)
	}
}

func (h *Handler) pblSetupCatalog(w http.ResponseWriter, r *http.Request) {
	s, ok := h.coordinator(w, r)
	if !ok {
		return
	}
	var data json.RawMessage
	err := h.pool.QueryRow(r.Context(), `SELECT jsonb_build_object(
		'courses',COALESCE((SELECT jsonb_agg(jsonb_build_object('id',id,'label',course_code||' · '||title) ORDER BY course_code)
			FROM academic_courses WHERE college_id=$1 AND is_pbl AND status='active'),'[]'::jsonb),
		'terms',COALESCE((SELECT jsonb_agg(jsonb_build_object('id',id,'label',label) ORDER BY starts_at DESC)
			FROM academic_terms WHERE college_id=$1),'[]'::jsonb),
		'cohorts',COALESCE((SELECT jsonb_agg(jsonb_build_object('id',co.id,'label',c.course_code||' · '||t.label||' · '||co.label) ORDER BY c.course_code,t.starts_at DESC,co.label)
			FROM academic_cohorts co JOIN academic_courses c ON c.id=co.course_id AND c.college_id=co.college_id
			JOIN academic_terms t ON t.id=co.term_id AND t.college_id=co.college_id
			WHERE co.college_id=$1 AND c.is_pbl AND c.status='active'),'[]'::jsonb),
		'faculty',COALESCE((SELECT jsonb_agg(jsonb_build_object('id',user_id,'label',display_name) ORDER BY display_name)
			FROM active_faculty_accounts WHERE college_id=$1),'[]'::jsonb))`, s.CollegeID).Scan(&data)
	if err != nil {
		h.err.Handle(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	_ = response.OK(w, data)
}

func (h *Handler) pblRegistrations(w http.ResponseWriter, r *http.Request) {
	s, ok := h.coordinator(w, r)
	if !ok {
		return
	}
	q := r.URL.Query()
	course, term, search := q.Get("course_id"), q.Get("term_id"), strings.TrimSpace(q.Get("q"))
	if (course != "" && !pblID(course)) || (term != "" && !pblID(term)) || len(search) > 100 {
		h.fail(w, r, 400, "pbl_filter_invalid", "check the registration filters", nil)
		return
	}
	parseFilter := func(key string, max int) (int16, error) {
		value := q.Get(key)
		if value == "" {
			return 0, nil
		}
		n, err := strconv.ParseInt(value, 10, 16)
		if err != nil || n < 1 || n > int64(max) {
			return 0, errors.New("invalid filter")
		}
		return int16(n), nil
	}
	year, err := parseFilter("year", 12)
	if err != nil {
		h.fail(w, r, 400, "pbl_filter_invalid", "check the academic year filter", nil)
		return
	}
	semester, err := parseFilter("semester", 24)
	if err != nil {
		h.fail(w, r, 400, "pbl_filter_invalid", "check the semester filter", nil)
		return
	}
	limit, offset := int64(50), int64(0)
	if raw := q.Get("limit"); raw != "" {
		if n, e := strconv.ParseInt(raw, 10, 32); e == nil && n >= 1 && n <= 100 {
			limit = n
		} else {
			h.fail(w, r, 400, "pbl_filter_invalid", "check the page size", nil)
			return
		}
	}
	if raw := q.Get("offset"); raw != "" {
		if n, e := strconv.ParseInt(raw, 10, 32); e == nil && n >= 0 {
			offset = n
		} else {
			h.fail(w, r, 400, "pbl_filter_invalid", "check the page", nil)
			return
		}
	}
	var total int
	err = h.pool.QueryRow(r.Context(), `SELECT count(*) FROM pbl_teams t
		JOIN pbl_offerings o ON o.id=t.offering_id AND o.college_id=t.college_id
		JOIN academic_courses c ON c.id=o.course_id AND c.college_id=o.college_id
		JOIN academic_terms tr ON tr.id=o.term_id AND tr.college_id=o.college_id
		WHERE t.college_id=$1 AND ($2='' OR c.id::text=$2) AND ($3='' OR tr.id::text=$3)
		AND ($4=0 OR o.eligible_academic_year=$4) AND ($5=0 OR o.eligible_semester=$5)
		AND ($6='' OR EXISTS(SELECT 1 FROM pbl_team_members m WHERE m.team_id=t.id
			AND (position(lower($6) in lower(m.student_name))>0 OR position(lower($6) in lower(m.roll_number))>0)))`,
		s.CollegeID, course, term, year, semester, search).Scan(&total)
	if err != nil {
		h.err.Handle(w, r, err)
		return
	}
	var items json.RawMessage
	err = h.pool.QueryRow(r.Context(), `SELECT COALESCE(jsonb_agg(item ORDER BY submitted_at DESC,team_id),'[]'::jsonb) FROM (
		SELECT t.id::text AS team_id,t.title,t.confirmed_at IS NOT NULL AS confirmed,t.created_at AS submitted_at,
			c.id::text AS course_id,c.course_code,c.title AS course,tr.id::text AS term_id,tr.label AS term,
			o.eligible_course_of_study,o.eligible_academic_year,o.eligible_semester,
			COALESCE((SELECT jsonb_agg(jsonb_build_object('name',m.student_name,'roll_number',m.roll_number,'section',m.section)
				ORDER BY m.id) FROM pbl_team_members m WHERE m.team_id=t.id),'[]'::jsonb) AS members
		FROM pbl_teams t JOIN pbl_offerings o ON o.id=t.offering_id AND o.college_id=t.college_id
		JOIN academic_courses c ON c.id=o.course_id AND c.college_id=o.college_id
		JOIN academic_terms tr ON tr.id=o.term_id AND tr.college_id=o.college_id
		WHERE t.college_id=$1 AND ($2='' OR c.id::text=$2) AND ($3='' OR tr.id::text=$3)
		AND ($4=0 OR o.eligible_academic_year=$4) AND ($5=0 OR o.eligible_semester=$5)
		AND ($6='' OR EXISTS(SELECT 1 FROM pbl_team_members m WHERE m.team_id=t.id
			AND (position(lower($6) in lower(m.student_name))>0 OR position(lower($6) in lower(m.roll_number))>0)))
		ORDER BY t.created_at DESC,t.id LIMIT $7 OFFSET $8
	) item`, s.CollegeID, course, term, year, semester, search, limit, offset).Scan(&items)
	if err != nil {
		h.err.Handle(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	_ = response.OK(w, map[string]any{"items": items, "total": total, "limit": limit, "offset": offset})
}

func pblID(value string) bool {
	var id pgtype.UUID
	return value != "" && id.Scan(value) == nil && id.Valid
}

func (h *Handler) pblFailure(w http.ResponseWriter, r *http.Request, err error) {
	var databaseErr *pgconn.PgError
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		h.fail(w, r, http.StatusNotFound, "pbl_resource_unavailable", "the requested PBL resource is unavailable", nil)
	case errors.As(err, &databaseErr) && databaseErr.Code == "23505":
		h.fail(w, r, http.StatusConflict, "pbl_duplicate", "this roster or offering conflicts with an existing PBL record", nil)
	case errors.As(err, &databaseErr) && (strings.HasPrefix(databaseErr.Code, "22") || strings.HasPrefix(databaseErr.Code, "23")):
		h.fail(w, r, http.StatusBadRequest, "pbl_invalid", "check the PBL fields and their campus scope", nil)
	default:
		h.err.Handle(w, r, err)
	}
}

func (h *Handler) pblWorkspace(w http.ResponseWriter, r *http.Request) {
	s, ok := h.pblSession(w, r)
	if !ok {
		return
	}
	coordinator := canCoordinatePBL(s)
	auditAccess := s.CampusAdmin && s.MFAFresh
	var offerings, teams json.RawMessage
	err := h.pool.QueryRow(r.Context(), `
		WITH visible_offerings AS (
			SELECT o.id,o.course_id,o.term_id,c.course_code,c.title as course,t.label AS term,o.closes_at,o.phase_one_due,o.phase_two_due,o.phase_three_due,
				COALESCE(o.eligible_course_of_study,c.title) AS eligible_course_of_study,o.eligible_academic_year,o.eligible_semester,
				$3 AND NOT EXISTS(SELECT 1 FROM pbl_teams pt WHERE pt.offering_id=o.id) AS can_change_audience,
				EXISTS(SELECT 1 FROM users u JOIN campus_verifications v ON v.user_id=u.id AND v.college_id=u.college_id AND v.revoked_at IS NULL
					WHERE u.id=$2 AND u.college_id=$1 AND u.account_type='campus' AND u.status='active'
					AND ((o.eligible_course_of_study IS NULL AND lower(btrim(u.course_of_study)) IN (lower(btrim(c.course_code)),lower(btrim(c.title))))
						OR (o.eligible_course_of_study IS NOT NULL AND lower(btrim(u.course_of_study))=lower(btrim(o.eligible_course_of_study))
							AND u.academic_year=o.eligible_academic_year AND (o.eligible_semester IS NULL OR u.semester=o.eligible_semester)))) AS eligible
			FROM pbl_offerings o JOIN academic_courses c ON c.id=o.course_id JOIN academic_terms t ON t.id=o.term_id
			WHERE o.college_id=$1
		), accessible_teams AS (
			SELECT team.*,f.user_id IS NOT NULL AS can_review,COALESCE(u.display_name,'') AS faculty_name,
				EXISTS(SELECT 1 FROM pbl_active_team_members m WHERE m.team_id=team.id AND m.user_id=$2) AS is_member
			FROM pbl_teams team
			LEFT JOIN pbl_active_faculty f ON f.team_id=team.id AND f.user_id=$2
			LEFT JOIN users u ON u.id=team.faculty_id
			WHERE team.college_id=$1 AND ($3 OR $4 OR f.user_id IS NOT NULL
				OR (team.confirmed_at IS NULL AND team.leader_id=$2)
				OR EXISTS(SELECT 1 FROM pbl_active_team_members m WHERE m.team_id=team.id AND m.user_id=$2))
			ORDER BY team.created_at DESC,team.id LIMIT 100
		)
		SELECT COALESCE((SELECT jsonb_agg(to_jsonb(o)) FROM (
			SELECT * FROM visible_offerings v WHERE $3 OR $4 OR v.eligible OR EXISTS(SELECT 1 FROM accessible_teams t WHERE t.offering_id=v.id)
			ORDER BY v.closes_at DESC,v.id LIMIT 100) o),'[]'),
		COALESCE((SELECT jsonb_agg(jsonb_build_object(
			'id',t.id,'offering_id',t.offering_id,'title',t.title,'confirmed',t.confirmed_at IS NOT NULL,
			'is_leader',t.leader_id=$2,'can_review',t.can_review,'is_member',t.is_member,'faculty_name',t.faculty_name,
			'project_id',CASE WHEN $4 OR t.can_review OR t.is_member THEN t.project_id END,
			'idea',CASE WHEN $4 OR t.can_review OR t.is_member OR t.leader_id=$2 THEN t.idea ELSE '' END,
			'idea_state',t.idea_state,
			'idea_feedback',CASE WHEN $4 OR t.can_review OR t.is_member OR t.leader_id=$2 THEN t.idea_feedback ELSE '' END,
			'members',COALESCE((SELECT jsonb_agg(jsonb_strip_nulls(jsonb_build_object(
				'id',m.id,'name',m.student_name,'section',m.section,'user_id',m.user_id,
				'roll_number',CASE WHEN $3 OR $4 OR (t.confirmed_at IS NULL AND t.leader_id=$2) THEN m.roll_number END
			)) ORDER BY m.id) FROM pbl_team_members m WHERE m.team_id=t.id),'[]'),
			'attendance',COALESCE((SELECT jsonb_agg(jsonb_build_object('student_id',a.student_id,'stage',a.stage,'present',a.present) ORDER BY a.stage,a.student_id)
				FROM pbl_attendance a WHERE a.team_id=t.id AND ($4 OR t.can_review OR a.student_id=$2)),'[]'),
			'checkpoints',COALESCE((SELECT jsonb_agg(jsonb_build_object(
				'stage',p.stage,'snapshot_id',p.snapshot_id,'deadline',p.deadline,'feedback',p.feedback,
				'sha',s.commit_sha,'receipt_at',s.receipt_at,'capture_state',s.state,'archive_sha256',s.archive_sha256) ORDER BY p.stage)
				FROM pbl_checkpoints p JOIN repository_snapshots s ON s.id=p.snapshot_id
				WHERE p.team_id=t.id AND ($4 OR t.can_review OR t.is_member)),'[]')
		) ORDER BY t.created_at DESC,t.id) FROM accessible_teams t),'[]')`, s.CollegeID, s.UserID, coordinator, auditAccess).Scan(&offerings, &teams)
	if err != nil {
		h.err.Handle(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	_ = response.OK(w, map[string]any{"coordinator": coordinator, "audit_access": auditAccess, "offerings": offerings, "teams": teams})
}

func (h *Handler) publishPBLOffering(w http.ResponseWriter, r *http.Request) {
	s, ok := h.coordinator(w, r)
	if !ok {
		return
	}
	in, err := request.Decode[struct {
		CourseID       string    `json:"course_id"`
		TermID         string    `json:"term_id"`
		EligibleCourse string    `json:"eligible_course_of_study"`
		EligibleYear   *int16    `json:"eligible_academic_year"`
		EligibleSem    *int16    `json:"eligible_semester"`
		ClosesAt       time.Time `json:"closes_at"`
		FirstDue       time.Time `json:"phase_one_due"`
		SecondDue      time.Time `json:"phase_two_due"`
		ThirdDue       time.Time `json:"phase_three_due"`
	}](r)
	if err != nil {
		h.err.Handle(w, r, err)
		return
	}
	in.EligibleCourse = strings.TrimSpace(in.EligibleCourse)
	if !pblID(in.CourseID) || !pblID(in.TermID) || len(in.EligibleCourse) < 1 || len(in.EligibleCourse) > 120 ||
		in.EligibleYear == nil || *in.EligibleYear < 1 || *in.EligibleYear > 12 ||
		(in.EligibleSem != nil && (*in.EligibleSem < 1 || *in.EligibleSem > 24)) || !time.Now().Before(in.ClosesAt) ||
		!in.ClosesAt.Before(in.FirstDue) || !in.FirstDue.Before(in.SecondDue) || !in.SecondDue.Before(in.ThirdDue) {
		h.fail(w, r, 400, "pbl_offering_invalid", "choose a subject, term, eligible program and year, and increasing future deadlines", nil)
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
	err = tx.QueryRow(ctx, `INSERT INTO pbl_offerings(college_id,course_id,term_id,published_by,closes_at,phase_one_due,phase_two_due,phase_three_due,eligible_course_of_study,eligible_academic_year,eligible_semester)
		SELECT $1,c.id,t.id,$4,$5,$6,$7,$8,$9,$10,$11 FROM academic_courses c JOIN academic_terms t ON t.college_id=c.college_id
		WHERE c.college_id=$1 AND c.id=$2 AND c.is_pbl AND c.status='active' AND t.id=$3 RETURNING id::text`,
		s.CollegeID, in.CourseID, in.TermID, s.UserID, in.ClosesAt, in.FirstDue, in.SecondDue, in.ThirdDue,
		in.EligibleCourse, in.EligibleYear, in.EligibleSem).Scan(&id)
	h.finishPBL(w, r, tx, s, id, "pbl.offering_published", err)
}

func (h *Handler) updatePBLOfferingAudience(w http.ResponseWriter, r *http.Request) {
	s, ok := h.coordinator(w, r)
	if !ok {
		return
	}
	in, err := request.Decode[struct {
		Course string `json:"eligible_course_of_study"`
		Year   *int16 `json:"eligible_academic_year"`
		Sem    *int16 `json:"eligible_semester"`
	}](r)
	if err != nil {
		h.err.Handle(w, r, err)
		return
	}
	in.Course = strings.TrimSpace(in.Course)
	if len(in.Course) < 1 || len(in.Course) > 120 || in.Year == nil || *in.Year < 1 || *in.Year > 12 ||
		(in.Sem != nil && (*in.Sem < 1 || *in.Sem > 24)) {
		h.fail(w, r, 400, "pbl_audience_invalid", "enter a program, year from 1 to 12, and optional semester from 1 to 24", nil)
		return
	}
	ctx := r.Context()
	tx, err := h.pool.Begin(ctx)
	if err != nil {
		h.err.Handle(w, r, err)
		return
	}
	defer tx.Rollback(ctx)
	id := chi.URLParam(r, "offering")
	if !pblID(id) {
		h.fail(w, r, 404, "pbl_resource_unavailable", "the requested PBL resource is unavailable", nil)
		return
	}
	if err = tx.QueryRow(ctx, `SELECT id::text FROM pbl_offerings WHERE id=$1 AND college_id=$2 FOR UPDATE`, id, s.CollegeID).Scan(&id); err != nil {
		h.pblFailure(w, r, err)
		return
	}
	var hasTeams bool
	if err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM pbl_teams WHERE offering_id=$1 AND college_id=$2)`, id, s.CollegeID).Scan(&hasTeams); err != nil {
		h.err.Handle(w, r, err)
		return
	}
	if hasTeams {
		h.fail(w, r, 409, "pbl_audience_locked", "the audience cannot change after a team has registered", nil)
		return
	}
	_, err = tx.Exec(ctx, `UPDATE pbl_offerings SET eligible_course_of_study=$3,eligible_academic_year=$4,eligible_semester=$5 WHERE id=$1 AND college_id=$2`, id, s.CollegeID, in.Course, in.Year, in.Sem)
	h.finishPBL(w, r, tx, s, id, "pbl.offering_audience_updated", err)
}

type pblRosterEntry struct {
	Name    string `json:"name"`
	Roll    string `json:"roll_number"`
	Section string `json:"section"`
}

func (h *Handler) registerPBLTeam(w http.ResponseWriter, r *http.Request) {
	s, ok := h.pblSession(w, r)
	if !ok {
		return
	}
	if s.AccountType != "campus" {
		h.fail(w, r, http.StatusForbidden, "student_required", "only enrolled students may register a team", nil)
		return
	}
	in, err := request.Decode[struct {
		Title   string           `json:"title"`
		Members []pblRosterEntry `json:"members"`
	}](r)
	if err != nil {
		h.err.Handle(w, r, err)
		return
	}
	in.Title = strings.TrimSpace(in.Title)
	offering := chi.URLParam(r, "offering")
	if !pblID(offering) || len(in.Title) < 3 || len(in.Title) > 120 || len(in.Members) < 1 || len(in.Members) > 12 {
		h.fail(w, r, 400, "pbl_roster_invalid", "enter a team name and up to 12 roster entries, including the leader first", nil)
		return
	}
	rolls := make(map[string]bool, len(in.Members))
	for i := range in.Members {
		member := &in.Members[i]
		member.Name = strings.TrimSpace(member.Name)
		member.Roll = strings.ToUpper(strings.TrimSpace(member.Roll))
		member.Section = strings.TrimSpace(member.Section)
		if len(member.Name) < 1 || len(member.Name) > 120 || len(member.Roll) < 1 || len(member.Roll) > 40 ||
			len(member.Section) < 1 || len(member.Section) > 40 || rolls[member.Roll] {
			h.fail(w, r, 400, "pbl_roster_invalid", "enter names, unique roll numbers and sections for each member", nil)
			return
		}
		rolls[member.Roll] = true
	}
	ctx := r.Context()
	tx, err := h.pool.Begin(ctx)
	if err != nil {
		h.err.Handle(w, r, err)
		return
	}
	defer tx.Rollback(ctx)
	var id string
	err = tx.QueryRow(ctx, `INSERT INTO pbl_teams(college_id,offering_id,leader_id,title)
		SELECT o.college_id,o.id,$3,$4 FROM pbl_offerings o WHERE o.id=$1 AND o.college_id=$2
		AND o.closes_at>clock_timestamp() AND EXISTS(SELECT 1 FROM users u
			JOIN campus_verifications v ON v.user_id=u.id AND v.college_id=u.college_id AND v.revoked_at IS NULL
			JOIN academic_courses c ON c.id=o.course_id AND c.college_id=o.college_id
			WHERE u.id=$3 AND u.college_id=$2 AND u.account_type='campus' AND u.status='active'
			AND ((o.eligible_course_of_study IS NULL AND lower(btrim(u.course_of_study)) IN (lower(btrim(c.course_code)),lower(btrim(c.title))))
				OR (o.eligible_course_of_study IS NOT NULL AND lower(btrim(u.course_of_study))=lower(btrim(o.eligible_course_of_study))
					AND u.academic_year=o.eligible_academic_year AND (o.eligible_semester IS NULL OR u.semester=o.eligible_semester))))
		FOR UPDATE OF o RETURNING id::text`, offering, s.CollegeID, s.UserID, in.Title).Scan(&id)
	if err == nil {
		payload, _ := json.Marshal(in.Members)
		// shortcut: roster rows do not bind teammate accounts; add member claims before granting their repository access.
		_, err = tx.Exec(ctx, `INSERT INTO pbl_team_members(college_id,team_id,offering_id,user_id,student_name,roll_number,section)
			SELECT $1,$2,$3,CASE WHEN entry.ordinality=1 THEN $5::uuid END,
			entry.item->>'name',entry.item->>'roll_number',entry.item->>'section'
			FROM jsonb_array_elements($4::jsonb) WITH ORDINALITY AS entry(item,ordinality)`,
			s.CollegeID, id, offering, payload, s.UserID)
	}
	h.finishPBL(w, r, tx, s, id, "pbl.team_registered", err)
}

func (h *Handler) confirmPBLRegistration(w http.ResponseWriter, r *http.Request) {
	s, ok := h.coordinator(w, r)
	if !ok {
		return
	}
	id := chi.URLParam(r, "team")
	if !pblID(id) {
		h.fail(w, r, 400, "pbl_team_invalid", "choose a submitted registration", nil)
		return
	}
	ctx := r.Context()
	tx, err := h.pool.Begin(ctx)
	if err != nil {
		h.err.Handle(w, r, err)
		return
	}
	defer tx.Rollback(ctx)
	err = tx.QueryRow(ctx, `UPDATE pbl_teams t SET confirmed_at=clock_timestamp() WHERE t.id=$1 AND t.college_id=$2
		AND t.confirmed_at IS NULL AND EXISTS(SELECT 1 FROM pbl_team_members m WHERE m.team_id=t.id AND m.user_id=t.leader_id)
		RETURNING t.id::text`, id, s.CollegeID).Scan(&id)
	h.finishPBL(w, r, tx, s, id, "pbl.registration_confirmed", err)
}

func (h *Handler) assignPBLFaculty(w http.ResponseWriter, r *http.Request) {
	s, ok := h.coordinator(w, r)
	if !ok {
		return
	}
	in, err := request.Decode[struct {
		FacultyID string `json:"faculty_id"`
	}](r)
	if err != nil {
		h.err.Handle(w, r, err)
		return
	}
	id := chi.URLParam(r, "team")
	if !pblID(id) || !pblID(in.FacultyID) {
		h.fail(w, r, 400, "pbl_faculty_invalid", "choose an active faculty member", nil)
		return
	}
	ctx := r.Context()
	tx, err := h.pool.Begin(ctx)
	if err != nil {
		h.err.Handle(w, r, err)
		return
	}
	defer tx.Rollback(ctx)
	err = tx.QueryRow(ctx, `UPDATE pbl_teams t SET faculty_id=$3 WHERE t.id=$1 AND t.college_id=$2 AND t.confirmed_at IS NOT NULL
		AND EXISTS(SELECT 1 FROM active_faculty_accounts f WHERE f.college_id=$2 AND f.user_id=$3)
		RETURNING id::text`,
		id, s.CollegeID, in.FacultyID).Scan(&id)
	h.finishPBL(w, r, tx, s, id, "pbl.faculty_assigned", err)
}

func (h *Handler) submitPBLIdea(w http.ResponseWriter, r *http.Request) {
	h.changePBLIdea(w, r, false)
}

func (h *Handler) reviewPBLIdea(w http.ResponseWriter, r *http.Request) {
	h.changePBLIdea(w, r, true)
}

func (h *Handler) changePBLIdea(w http.ResponseWriter, r *http.Request, review bool) {
	s, ok := h.pblSession(w, r)
	if !ok {
		return
	}
	in, err := request.Decode[struct {
		Idea     string `json:"idea"`
		Decision string `json:"decision"`
		Feedback string `json:"feedback"`
	}](r)
	if err != nil {
		h.err.Handle(w, r, err)
		return
	}
	id := chi.URLParam(r, "team")
	in.Idea = strings.TrimSpace(in.Idea)
	in.Feedback = strings.TrimSpace(in.Feedback)
	if !pblID(id) || (!review && (len(in.Idea) < 1 || len(in.Idea) > 4000)) ||
		(review && ((in.Decision != "approved" && in.Decision != "revise") || len(in.Feedback) > 2000)) {
		h.fail(w, r, 400, "pbl_idea_invalid", "check the idea or review decision", nil)
		return
	}
	ctx := r.Context()
	tx, err := h.pool.Begin(ctx)
	if err != nil {
		h.err.Handle(w, r, err)
		return
	}
	defer tx.Rollback(ctx)
	action := "pbl.idea_submitted"
	if review {
		action = "pbl.idea_reviewed"
		err = tx.QueryRow(ctx, `UPDATE pbl_teams t SET idea_state=$4,idea_feedback=$5 WHERE t.id=$1 AND t.college_id=$2
			AND t.idea_state='submitted' AND t.faculty_id=$3 AND EXISTS(SELECT 1 FROM pbl_active_faculty f WHERE f.team_id=t.id AND f.user_id=$3)
			RETURNING id::text`, id, s.CollegeID, s.UserID, in.Decision, in.Feedback).Scan(&id)
	} else {
		err = tx.QueryRow(ctx, `UPDATE pbl_teams t SET idea=$4,idea_state='submitted',idea_feedback='' WHERE t.id=$1 AND t.college_id=$2
			AND t.leader_id=$3 AND t.idea_state IN ('draft','revise') AND EXISTS(SELECT 1 FROM pbl_active_team_members m WHERE m.team_id=t.id AND m.user_id=$3)
			RETURNING id::text`, id, s.CollegeID, s.UserID, in.Idea).Scan(&id)
	}
	h.finishPBL(w, r, tx, s, id, action, err)
}

func (h *Handler) recordPBLAttendance(w http.ResponseWriter, r *http.Request) {
	s, ok := h.pblSession(w, r)
	if !ok {
		return
	}
	in, err := request.Decode[struct {
		Student string `json:"student_id"`
		Stage   *int16 `json:"stage"`
		Present *bool  `json:"present"`
	}](r)
	if err != nil {
		h.err.Handle(w, r, err)
		return
	}
	id := chi.URLParam(r, "team")
	if !pblID(id) || !pblID(in.Student) || in.Stage == nil || *in.Stage < 0 || *in.Stage > 3 || in.Present == nil {
		h.fail(w, r, 400, "pbl_attendance_invalid", "choose a roster member, stage and attendance", nil)
		return
	}
	ctx := r.Context()
	tx, err := h.pool.Begin(ctx)
	if err != nil {
		h.err.Handle(w, r, err)
		return
	}
	defer tx.Rollback(ctx)
	err = tx.QueryRow(ctx, `SELECT t.id::text FROM pbl_teams t WHERE t.id=$1 AND t.college_id=$2 AND t.faculty_id=$3
		AND EXISTS(SELECT 1 FROM pbl_active_faculty f WHERE f.team_id=t.id AND f.user_id=$3)
		AND EXISTS(SELECT 1 FROM pbl_team_members m WHERE m.team_id=t.id AND m.user_id=$4) FOR UPDATE`, id, s.CollegeID, s.UserID, in.Student).Scan(&id)
	if err == nil {
		_, err = tx.Exec(ctx, `INSERT INTO pbl_attendance(college_id,team_id,student_id,stage,present,recorded_by)
			VALUES($1,$2,$3,$4,$5,$6) ON CONFLICT(team_id,student_id,stage) DO UPDATE
			SET present=EXCLUDED.present,recorded_by=EXCLUDED.recorded_by,recorded_at=clock_timestamp()`,
			s.CollegeID, id, in.Student, in.Stage, in.Present, s.UserID)
	}
	h.finishPBL(w, r, tx, s, id, "pbl.attendance_recorded", err)
}

func (h *Handler) finishPBL(w http.ResponseWriter, r *http.Request, tx pgx.Tx, s identity.Session, id, action string, err error) {
	if err == nil {
		err = audit.Append(r.Context(), tx, audit.Entry{TenantID: s.CollegeID, ActorID: s.UserID, Action: action, ResourceType: "pbl", ResourceID: id})
	}
	if err == nil {
		err = tx.Commit(r.Context())
	}
	if err != nil {
		h.pblFailure(w, r, err)
		return
	}
	_ = response.OK(w, map[string]string{"id": id})
}
