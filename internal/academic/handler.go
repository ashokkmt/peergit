package academic

import (
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"peergit/internal/identity"
	"peergit/internal/platform/errormanager"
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
		api.With(h.auth.RequireCSRF).Post("/academic/terms", h.createTerm)
		api.Get("/academic/terms", h.listTerms)
		api.With(h.auth.RequireCSRF).Post("/academic/courses", h.createCourseFor(false))
		api.Get("/academic/courses", h.listCourses)
		api.Get("/academic/faculty", h.listFaculty)
		api.Get("/academic/projects", h.listProjects)
		api.With(h.auth.RequireCSRF).Post("/academic/courses/{id}/cohorts", h.createCohortFor(false))
		api.Get("/academic/cohorts", h.listCohorts)
		api.With(h.auth.RequireCSRF).Post("/academic/cohorts/{id}/enrollments", h.enrollStudentFor(false))
		api.With(h.auth.RequireCSRF).Post("/academic/cohorts/{id}/assignments", h.createAssignment)
		api.Get("/academic/assignments", h.listAssignments)
		api.With(h.auth.RequireCSRF).Post("/academic/projects/{id}/endorsements", h.endorseProject)
		api.Get("/academic/projects/{id}/endorsements", h.listEndorsements)
		api.With(h.auth.RequireCSRF).Post("/academic/endorsements/{id}/revoke", h.revokeEndorsement)
		api.Get("/academic/calls", h.listCalls)
		api.Get("/academic/program-cohorts", h.listProgramCohorts)
		api.With(h.auth.RequireCSRF).Post("/academic/calls/{id}/close", h.closeCall)
		api.Get("/academic/calls/{id}/applications", h.listApplications)
		api.With(h.auth.RequireCSRF).Post("/academic/calls", h.createCall)
		api.With(h.auth.RequireCSRF).Post("/academic/calls/{id}/applications", h.applyToCall)
		api.With(h.auth.RequireCSRF).Post("/academic/calls/{id}/reviewers", h.assignReviewer)
		api.With(h.auth.RequireCSRF).Post("/academic/applications/{id}/review", h.reviewApplication)
		api.With(h.auth.RequireCSRF).Post("/academic/applications/{id}/decision", h.decideApplication)
		api.With(h.auth.RequireCSRF).Post("/academic/calls/{id}/cohorts", h.createProgramCohort)
		api.With(h.auth.RequireCSRF).Post("/academic/cohorts/{id}/milestones", h.createMilestone)
		api.With(h.auth.RequireCSRF).Post("/academic/cohorts/{id}/outcomes", h.saveOutcome)
		api.With(h.auth.RequireCSRF).Post("/academic/exports", h.createExport)
		api.Get("/academic/exports/{id}", h.downloadExport)
		api.Get("/academic/digest", h.academicDigest)
		api.With(h.auth.RequireCSRF).Put("/me/academic-digest-preferences", h.saveDigestPreferences)
		h.registerPBL(api)
	})
}

func (h *Handler) session(w http.ResponseWriter, r *http.Request) (identity.Session, bool) {
	s, ok := identity.CurrentSession(r.Context())
	if !ok {
		h.fail(w, r, http.StatusUnauthorized, "authentication_required", "sign in is required", nil)
		return s, false
	}
	if s.CollegeID == "" || !s.TermsAccepted || !s.PrivacyAccepted {
		h.fail(w, r, http.StatusForbidden, "campus_scope_required", "verified campus access and policy consent are required", nil)
		return s, false
	}
	return s, true
}

func (h *Handler) admin(w http.ResponseWriter, r *http.Request) (identity.Session, bool) {
	s, ok := h.session(w, r)
	if !ok {
		return s, false
	}
	if !s.CampusAdmin || !s.MFAEnabled || !s.MFAFresh {
		h.fail(w, r, http.StatusForbidden, "campus_admin_required", "a recently verified campus administrator session is required", nil)
		return s, false
	}
	return s, true
}

func (h *Handler) faculty(w http.ResponseWriter, r *http.Request) (identity.Session, bool) {
	s, ok := h.session(w, r)
	if !ok {
		return s, false
	}
	if !s.Faculty && !(s.CampusAdmin && s.MFAEnabled && s.MFAFresh) {
		h.fail(w, r, http.StatusForbidden, "verified_faculty_required", "verified faculty access is required", nil)
		return s, false
	}
	return s, true
}

func (h *Handler) fail(w http.ResponseWriter, r *http.Request, status int, code, message string, cause error) {
	h.err.Handle(w, r, errormanager.New(status, code, message, cause))
}
