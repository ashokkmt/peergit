package integration_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"peergit/internal/academic"
	"peergit/internal/health"
	"peergit/internal/identity"
	"peergit/internal/platform/errormanager"
	httpserver "peergit/internal/platform/http"
	"peergit/migrations"
)

func TestPhase6AcademicAccessAndPrograms(t *testing.T) {
	databaseURL := os.Getenv("TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("set TEST_DATABASE_URL to run Phase 6 academic access and program checks")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	pool := testPool(t, ctx, databaseURL)
	if err := migrations.Apply(ctx, pool, migrations.Files); err != nil {
		t.Fatal(err)
	}
	var retiredAcademicSchema int
	if err := pool.QueryRow(ctx, `SELECT
		(SELECT count(*) FROM information_schema.tables WHERE table_schema=current_schema() AND table_name IN ('academic_submissions','academic_evaluations','academic_assignment_evaluators'))+
		+ (SELECT count(*) FROM information_schema.columns WHERE table_schema=current_schema() AND table_name='academic_program_outcomes' AND column_name='evidence_submission_id')`).Scan(&retiredAcademicSchema); err != nil {
		t.Fatal(err)
	}
	if retiredAcademicSchema != 0 {
		t.Fatalf("obsolete non-PBL snapshot submission schema remains: %d objects", retiredAcademicSchema)
	}
	stamp := fmt.Sprintf("%d", time.Now().UnixNano())
	var college string
	if err := pool.QueryRow(ctx, `INSERT INTO colleges(slug,name) VALUES($1,$2) RETURNING id::text`, "phase6-"+stamp, "Phase 6 Test Campus").Scan(&college); err != nil {
		t.Fatal(err)
	}
	users := map[string]string{}
	tokens := map[string]string{}
	key := []byte("phase6 integration session signing key")
	for _, actor := range []string{"student", "admin", "reviewer"} {
		collegeID, accountType := college, "campus"
		if actor == "reviewer" {
			accountType = "faculty"
		}
		email := actor + "+" + stamp + "@phase6.test"
		var userID string
		if err := pool.QueryRow(ctx, `INSERT INTO users(college_id,email,email_normalized,display_name,handle,account_type,email_verified_at) VALUES(NULLIF($1,'')::uuid,$2,$2,$3,$4,$5,now()) RETURNING id::text`, collegeID, email, actor, "p6_"+actor+stamp[len(stamp)-8:], accountType).Scan(&userID); err != nil {
			t.Fatal(err)
		}
		users[actor] = userID
		if actor != "reviewer" {
			if _, err := pool.Exec(ctx, `INSERT INTO campus_verifications(college_id,user_id,source) VALUES($1,$2,'administrator_review')`, college, userID); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := pool.Exec(ctx, `INSERT INTO consent_records(user_id,purpose,policy_version) VALUES($1,'terms','draft-1'),($1,'privacy','draft-1')`, userID); err != nil {
			t.Fatal(err)
		}
		token := "phase6-session-" + actor + "-" + stamp
		tokens[actor] = token
		if _, err := pool.Exec(ctx, `INSERT INTO sessions(user_id,college_id,token_hash,csrf_hash,expires_at,mfa_verified_at) VALUES($1,NULLIF($2,'')::uuid,$3,$4,now()+interval '1 hour',CASE WHEN $5='admin' THEN now() ELSE NULL END)`, userID, collegeID, sessionHash(key, token), sessionCSRFHash(key, token), actor); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := pool.Exec(ctx, `INSERT INTO campus_roles(college_id,user_id,role) VALUES($1,$2,'campus_admin')`, college, users["admin"]); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO mfa_credentials(user_id,encrypted_secret,enabled_at) VALUES($1,decode(repeat('00',32),'hex'),now())`, users["admin"]); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO staff_credentials(user_id,password_salt,password_hash) VALUES($1,decode(repeat('aa',16),'hex'),decode(repeat('bb',32),'hex'))`, users["reviewer"]); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO faculty_profiles(college_id,user_id,title,status) VALUES($1,$2,'Reviewer','active')`, college, users["reviewer"]); err != nil {
		t.Fatal(err)
	}
	logger := slog.New(slog.NewTextHandler(os.Stderr, nil))
	errs := errormanager.NewManager(logger)
	auth := identity.NewHandler(pool, identity.Config{AppOrigin: "http://phase6.test", SessionHashKey: string(key), MFAEncryptionKey: "phase6 integration mfa encryption key"}, logger, errs)
	academicHandler := academic.NewHandler(pool, auth, errs)
	router := httpserver.NewRouter(health.NewHandler(errs, pool), logger, errs, auth.Register, academicHandler.Register)
	csrf := map[string]string{}
	for actor, token := range tokens {
		req := httptest.NewRequest(http.MethodGet, "http://phase6.test/api/v1/session", nil)
		req.AddCookie(&http.Cookie{Name: "peergit_session", Value: token})
		res := httptest.NewRecorder()
		router.ServeHTTP(res, req)
		if res.Code != http.StatusOK {
			t.Fatalf("session for %s status=%d body=%s", actor, res.Code, res.Body.String())
		}
		var envelope struct {
			Data struct {
				CSRF string `json:"csrf_token"`
			} `json:"data"`
		}
		if err := json.Unmarshal(res.Body.Bytes(), &envelope); err != nil {
			t.Fatal(err)
		}
		csrf[actor] = envelope.Data.CSRF
	}
	do := func(actor, method, path string, body any) *httptest.ResponseRecorder {
		t.Helper()
		data, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest(method, "http://phase6.test/api/v1"+path, bytes.NewReader(data))
		req.AddCookie(&http.Cookie{Name: "peergit_session", Value: tokens[actor]})
		req.Header.Set("Content-Type", "application/json")
		if method != http.MethodGet {
			req.Header.Set("Origin", "http://phase6.test")
			req.Header.Set("X-CSRF-Token", csrf[actor])
		}
		res := httptest.NewRecorder()
		router.ServeHTTP(res, req)
		return res
	}
	for _, route := range []string{"/mentors", "/me/mentor-profile", "/me/faculty-verification-requests", "/admin/faculty-verification-requests"} {
		if res := do("student", http.MethodGet, route, nil); res.Code != http.StatusNotFound {
			t.Fatalf("retired route %s: got %d", route, res.Code)
		}
	}
	term := do("admin", http.MethodPost, "/academic/terms", map[string]string{
		"label":     "Phase 6 " + stamp,
		"starts_at": time.Now().UTC().Format("2006-01-02"),
		"ends_at":   time.Now().AddDate(0, 4, 0).UTC().Format("2006-01-02"),
	})
	termID := phase6ResponseID(t, term)
	course := do("admin", http.MethodPost, "/academic/courses", map[string]string{
		"code":        "P6-" + stamp[len(stamp)-6:],
		"title":       "Phase 6 integration course",
		"description": "Snapshot-linked evaluation fixture.",
	})
	courseID := phase6ResponseID(t, course)
	if _, err := pool.Exec(ctx, `WITH legacy AS (
		INSERT INTO faculty_profiles(college_id,user_id,title,status) VALUES($1,$2,'Former faculty','active')
		RETURNING college_id,user_id
	) INSERT INTO academic_course_staff(college_id,course_id,user_id,role,assigned_by)
		SELECT college_id,$3,user_id,'evaluator',$4 FROM legacy`, college, users["student"], courseID, users["admin"]); err != nil {
		t.Fatal(err)
	}
	legacyCourseList := do("student", http.MethodGet, "/academic/courses", nil)
	if legacyCourseList.Code != http.StatusOK || strings.Contains(legacyCourseList.Body.String(), courseID) {
		t.Fatalf("legacy faculty profile retained course access: %d %s", legacyCourseList.Code, legacyCourseList.Body.String())
	}
	cohort := do("admin", http.MethodPost, "/academic/courses/"+courseID+"/cohorts", map[string]string{
		"term_id": termID,
		"label":   "Section " + stamp,
	})
	cohortID := phase6ResponseID(t, cohort)
	enrollment := do("admin", http.MethodPost, "/academic/cohorts/"+cohortID+"/enrollments", map[string]string{"user_id": users["student"]})
	if enrollment.Code != http.StatusNoContent {
		t.Fatalf("course enrollment status=%d body=%s", enrollment.Code, enrollment.Body.String())
	}
	assignment := do("admin", http.MethodPost, "/academic/cohorts/"+cohortID+"/assignments", map[string]any{
		"title":  "Course assignment",
		"brief":  "An assignment brief without Git snapshot submissions.",
		"due_at": time.Now().Add(24 * time.Hour).UTC(),
	})
	assignmentID := phase6ResponseID(t, assignment)
	if submission := do("student", http.MethodPost, "/academic/assignments/"+assignmentID+"/submissions", map[string]string{"project_id": users["student"]}); submission.Code != http.StatusNotFound {
		t.Fatalf("non-PBL submission route status=%d body=%s", submission.Code, submission.Body.String())
	}
	if evaluation := do("admin", http.MethodPost, "/academic/submissions/00000000-0000-7000-8000-000000000000/evaluation", map[string]string{"outcome": "revise"}); evaluation.Code != http.StatusNotFound {
		t.Fatalf("non-PBL evaluation route status=%d body=%s", evaluation.Code, evaluation.Body.String())
	}

	programProject := fmt.Sprintf("phase6-program-%s", stamp)
	var programProjectID string
	if err := pool.QueryRow(ctx, `INSERT INTO projects(college_id,slug,title,summary,project_type,visibility,lifecycle,created_by) VALUES($1,$2,'Program review project','A project submitted to an innovation program.','side_project','campus','active',$3) RETURNING id::text`, college, programProject, users["student"]).Scan(&programProjectID); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO project_members(college_id,project_id,user_id,role) VALUES($1,$2,$3,'owner')`, college, programProjectID, users["student"]); err != nil {
		t.Fatal(err)
	}
	programCall := do("admin", http.MethodPost, "/academic/calls", map[string]string{
		"kind": "program", "title": "Campus innovation program", "description": "A scoped review and cohort fixture.", "status": "open",
	})
	callID := phase6ResponseID(t, programCall)
	application := do("student", http.MethodPost, "/academic/calls/"+callID+"/applications", map[string]string{
		"project_id": programProjectID,
		"statement":  "Our campus team will build and evaluate a useful service.",
	})
	applicationID := phase6ResponseID(t, application)
	assigned := do("admin", http.MethodPost, "/academic/calls/"+callID+"/reviewers", map[string]string{"user_id": users["reviewer"]})
	if assigned.Code != http.StatusNoContent {
		t.Fatalf("program reviewer assignment status=%d body=%s", assigned.Code, assigned.Body.String())
	}
	if _, err := pool.Exec(ctx, `INSERT INTO project_members(college_id,project_id,user_id,role) VALUES($1,$2,$3,'member')`, college, programProjectID, users["reviewer"]); err != nil {
		t.Fatal(err)
	}
	conflict := do("reviewer", http.MethodPost, "/academic/applications/"+applicationID+"/review", map[string]string{"recommendation": "support", "notes": "Conflict fixture."})
	if conflict.Code != http.StatusForbidden {
		t.Fatalf("conflicted reviewer status=%d body=%s, want 403", conflict.Code, conflict.Body.String())
	}
	if _, err := pool.Exec(ctx, `DELETE FROM project_members WHERE project_id=$1 AND user_id=$2`, programProjectID, users["reviewer"]); err != nil {
		t.Fatal(err)
	}
	review := do("reviewer", http.MethodPost, "/academic/applications/"+applicationID+"/review", map[string]string{"recommendation": "support", "notes": "The scope and delivery plan fit the call."})
	if review.Code != http.StatusNoContent {
		t.Fatalf("program review status=%d body=%s", review.Code, review.Body.String())
	}
	decision := do("reviewer", http.MethodPost, "/academic/applications/"+applicationID+"/decision", map[string]string{"decision": "accepted"})
	if decision.Code != http.StatusOK {
		t.Fatalf("program acceptance status=%d body=%s", decision.Code, decision.Body.String())
	}
	programCohort := do("reviewer", http.MethodPost, "/academic/calls/"+callID+"/cohorts", map[string]string{"label": "Phase 6 cohort " + stamp})
	programCohortID := phase6ResponseID(t, programCohort)
	milestone := do("reviewer", http.MethodPost, "/academic/cohorts/"+programCohortID+"/milestones", map[string]string{"title": "Midpoint review", "description": "Check the prototype against its intended users."})
	if milestone.Code != http.StatusCreated {
		t.Fatalf("program milestone status=%d body=%s", milestone.Code, milestone.Body.String())
	}
	outcome := do("reviewer", http.MethodPost, "/academic/cohorts/"+programCohortID+"/outcomes", map[string]string{"project_id": programProjectID, "summary": "The team delivered the working prototype."})
	if outcome.Code != http.StatusOK {
		t.Fatalf("program outcome status=%d body=%s", outcome.Code, outcome.Body.String())
	}
	export := do("reviewer", http.MethodPost, "/academic/exports", map[string]string{"type": "call", "call_id": callID, "idempotency_key": "phase6-" + stamp})
	exportID := phase6ResponseID(t, export)
	downloaded := do("reviewer", http.MethodGet, "/academic/exports/"+exportID, nil)
	if downloaded.Code != http.StatusOK || !strings.Contains(downloaded.Body.String(), programProject) {
		t.Fatalf("authorized scoped export status=%d body=%s", downloaded.Code, downloaded.Body.String())
	}
	deniedFacultyAction := do("student", http.MethodPost, "/academic/calls", map[string]string{
		"kind": "research", "title": "Revoked access test", "description": "This must be denied.", "status": "open",
	})
	if deniedFacultyAction.Code != http.StatusForbidden {
		t.Fatalf("student could create a staff call: status=%d body=%s", deniedFacultyAction.Code, deniedFacultyAction.Body.String())
	}
}

func phase6ResponseID(t *testing.T, response *httptest.ResponseRecorder) string {
	t.Helper()
	if response.Code != http.StatusCreated && response.Code != http.StatusOK {
		t.Fatalf("request status=%d body=%s", response.Code, response.Body.String())
	}
	var envelope struct {
		Data struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &envelope); err != nil {
		t.Fatal(err)
	}
	if envelope.Data.ID == "" {
		t.Fatalf("response did not include an id: %s", response.Body.String())
	}
	return envelope.Data.ID
}
