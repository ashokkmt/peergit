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
	"testing"
	"time"

	"peergit/internal/governance"
	"peergit/internal/health"
	"peergit/internal/identity"
	"peergit/internal/platform/errormanager"
	httpserver "peergit/internal/platform/http"
	"peergit/migrations"
)

func TestPhase8GovernanceModerationAppealsAndIncidentScope(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set TEST_DATABASE_URL for Phase 8 governance integration checks")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
	defer cancel()
	pool := testPool(t, ctx, dsn)
	if err := migrations.Apply(ctx, pool, migrations.Files); err != nil {
		t.Fatal(err)
	}
	stamp := fmt.Sprintf("%d", time.Now().UnixNano())
	var college string
	if err := pool.QueryRow(ctx, `INSERT INTO colleges(slug,name) VALUES($1,'Phase 8 Governance') RETURNING id::text`, "gov-"+stamp).Scan(&college); err != nil {
		t.Fatal(err)
	}
	key := []byte("phase 8 governance fixture session signing key")
	actors, tokens, csrf := map[string]string{}, map[string]string{}, map[string]string{}
	for _, name := range []string{"admin", "reviewer", "subject", "outsider"} {
		actorCollege := college
		if name == "outsider" {
			if err := pool.QueryRow(ctx, `INSERT INTO colleges(slug,name) VALUES($1,'Unrelated Governance Campus') RETURNING id::text`, "gov-other-"+stamp).Scan(&actorCollege); err != nil {
				t.Fatal(err)
			}
		}
		email := name + "+" + stamp + "@governance.test"
		handle := "gov_" + name + stamp[len(stamp)-8:]
		var actorID string
		if err := pool.QueryRow(ctx, `INSERT INTO users(college_id,email,email_normalized,display_name,handle,account_type) VALUES($1,$2,$2,$3,$4,'campus') RETURNING id::text`, actorCollege, email, name, handle).Scan(&actorID); err != nil {
			t.Fatal(err)
		}
		actors[name] = actorID
		if _, err := pool.Exec(ctx, `INSERT INTO campus_verifications(college_id,user_id,source) VALUES($1,$2,'administrator_review')`, actorCollege, actors[name]); err != nil {
			t.Fatal(err)
		}
		if _, err := pool.Exec(ctx, `INSERT INTO consent_records(user_id,purpose,policy_version) VALUES($1,'terms','draft-1'),($1,'privacy','draft-1')`, actors[name]); err != nil {
			t.Fatal(err)
		}
		tokens[name] = "phase8-" + name + stamp
		if _, err := pool.Exec(ctx, `INSERT INTO sessions(user_id,college_id,token_hash,csrf_hash,mfa_verified_at,expires_at) VALUES($1,$2,$3,$4,now(),now()+interval '1 hour')`, actors[name], actorCollege, sessionHash(key, tokens[name]), sessionCSRFHash(key, tokens[name])); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := pool.Exec(ctx, `INSERT INTO campus_roles(college_id,user_id,role) VALUES($1,$2,'campus_admin'),($1,$2,'moderator')`, college, actors["admin"]); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO campus_roles(college_id,user_id,role) VALUES($1,$2,'campus_admin')`, college, actors["reviewer"]); err != nil {
		t.Fatal(err)
	}
	var termID, courseID, cohortID string
	if err := pool.QueryRow(ctx, `INSERT INTO academic_terms(college_id,label,starts_at,ends_at,created_by) VALUES($1,'Governance term',current_date,current_date+90,$2) RETURNING id::text`, college, actors["admin"]).Scan(&termID); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `INSERT INTO academic_courses(college_id,course_code,title,created_by) VALUES($1,'GOV-101','Governance course',$2) RETURNING id::text`, college, actors["admin"]).Scan(&courseID); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `INSERT INTO academic_cohorts(college_id,course_id,term_id,label,created_by) VALUES($1,$2,$3,'Governance cohort',$4) RETURNING id::text`, college, courseID, termID, actors["admin"]).Scan(&cohortID); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO academic_enrollments(college_id,cohort_id,user_id) VALUES($1,$2,$3),($1,$2,$4)`, college, cohortID, actors["admin"], actors["subject"]); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO mfa_credentials(user_id,encrypted_secret,enabled_at) VALUES($1,'fixture',now())`, actors["admin"]); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO mfa_credentials(user_id,encrypted_secret,enabled_at) VALUES($1,'fixture',now())`, actors["reviewer"]); err != nil {
		t.Fatal(err)
	}
	var project, update string
	if err := pool.QueryRow(ctx, `INSERT INTO projects(college_id,slug,title,summary,project_type,visibility,lifecycle,created_by) VALUES($1,$2,'Governance fixture','Synthetic reported project','side_project','campus','active',$3) RETURNING id::text`, college, "gov-project-"+stamp, actors["admin"]).Scan(&project); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO project_members(college_id,project_id,user_id,role) VALUES($1,$2,$3,'owner'),($1,$2,$4,'member')`, college, project, actors["admin"], actors["subject"]); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `INSERT INTO project_updates(college_id,project_id,author_id,body) VALUES($1,$2,$3,'synthetic reported text') RETURNING id::text`, college, project, actors["subject"]).Scan(&update); err != nil {
		t.Fatal(err)
	}
	var reportID, caseID string
	if err := pool.QueryRow(ctx, `INSERT INTO project_content_reports(college_id,project_id,update_id,reporter_id,reason,details) VALUES($1,$2,$3,$4,'spam','synthetic report detail') RETURNING id::text`, college, project, update, actors["admin"]).Scan(&reportID); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `SELECT id::text FROM moderation_cases WHERE college_id=$1 AND source_type='project' AND source_report_id=$2`, college, reportID).Scan(&caseID); err != nil {
		t.Fatal(err)
	}
	logger := slog.New(slog.NewTextHandler(os.Stderr, nil))
	errs := errormanager.NewManager(logger)
	auth := identity.NewHandler(pool, identity.Config{AppOrigin: "http://governance.test", SessionHashKey: string(key)}, logger, errs)
	gov := governance.NewHandler(pool, auth, nil, errs)
	router := httpserver.NewRouter(health.NewHandler(errs, pool), logger, errs, auth.Register, gov.Register)
	for actor, token := range tokens {
		req := httptest.NewRequest(http.MethodGet, "http://governance.test/api/v1/session", nil)
		req.AddCookie(&http.Cookie{Name: "peergit_session", Value: token})
		res := httptest.NewRecorder()
		router.ServeHTTP(res, req)
		if res.Code != http.StatusOK {
			t.Fatalf("session %s: %d %s", actor, res.Code, res.Body.String())
		}
		var env struct {
			Data struct {
				CSRF string `json:"csrf_token"`
			} `json:"data"`
		}
		if err := json.Unmarshal(res.Body.Bytes(), &env); err != nil {
			t.Fatal(err)
		}
		csrf[actor] = env.Data.CSRF
	}
	do := func(actor, method, path string, body any) *httptest.ResponseRecorder {
		t.Helper()
		data, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest(method, "http://governance.test/api/v1"+path, bytes.NewReader(data))
		req.AddCookie(&http.Cookie{Name: "peergit_session", Value: tokens[actor]})
		req.Header.Set("Content-Type", "application/json")
		if method != http.MethodGet {
			req.Header.Set("Origin", "http://governance.test")
			req.Header.Set("X-CSRF-Token", csrf[actor])
		}
		res := httptest.NewRecorder()
		router.ServeHTTP(res, req)
		return res
	}
	if got := do("outsider", http.MethodGet, "/admin/governance/cases", nil); got.Code != http.StatusForbidden {
		t.Fatalf("cross-campus queue access: %d", got.Code)
	}
	queue := do("admin", http.MethodGet, "/admin/governance/cases", nil)
	if queue.Code != http.StatusOK || !bytes.Contains(queue.Body.Bytes(), []byte(caseID)) {
		t.Fatalf("case queue: %d %s", queue.Code, queue.Body.String())
	}
	decision := do("admin", http.MethodPost, "/admin/governance/cases/"+caseID+"/decision", map[string]string{"decision": "hide_content", "reason": "Confirmed policy violation"})
	if decision.Code != http.StatusOK {
		t.Fatalf("case decision: %d %s", decision.Code, decision.Body.String())
	}
	var hiddenAt *time.Time
	if err := pool.QueryRow(ctx, `SELECT deleted_at FROM project_updates WHERE id=$1`, update).Scan(&hiddenAt); err != nil || hiddenAt == nil {
		t.Fatalf("reported update not hidden: %v %v", hiddenAt, err)
	}
	appeal := do("subject", http.MethodPost, "/governance/cases/"+caseID+"/appeals", map[string]string{"reason": "This update was project coordination and did not violate policy."})
	if appeal.Code != http.StatusCreated {
		t.Fatalf("appeal: %d %s", appeal.Code, appeal.Body.String())
	}
	var appealID string
	if err := pool.QueryRow(ctx, `SELECT id::text FROM moderation_appeals WHERE case_id=$1`, caseID).Scan(&appealID); err != nil {
		t.Fatal(err)
	}
	if got := do("admin", http.MethodPost, "/admin/governance/appeals/"+appealID+"/decision", map[string]string{"decision": "reversed", "reason": "Appeal evidence supports restoration"}); got.Code != http.StatusOK {
		t.Fatalf("appeal decision: %d %s", got.Code, got.Body.String())
	}
	var state string
	if err := pool.QueryRow(ctx, `SELECT state FROM moderation_cases WHERE id=$1`, caseID).Scan(&state); err != nil || state != "reviewing" {
		t.Fatalf("reversed case state=%q err=%v", state, err)
	}
	var restored bool
	if err := pool.QueryRow(ctx, `SELECT deleted_at IS NULL FROM project_updates WHERE id=$1`, update).Scan(&restored); err != nil || !restored {
		t.Fatalf("appeal did not restore the exact moderated content: restored=%v err=%v", restored, err)
	}
	privacyExport := do("subject", http.MethodPost, "/me/privacy-requests", map[string]string{"type": "export"})
	if privacyExport.Code != http.StatusCreated {
		t.Fatalf("privacy export request: %d %s", privacyExport.Code, privacyExport.Body.String())
	}
	var exportID string
	var exportEnvelope struct {
		Data struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := json.Unmarshal(privacyExport.Body.Bytes(), &exportEnvelope); err != nil {
		t.Fatal(err)
	}
	exportID = exportEnvelope.Data.ID
	if got := do("subject", http.MethodGet, "/me/privacy-requests/"+exportID+"/download", nil); got.Code != http.StatusOK || !bytes.Contains(got.Body.Bytes(), []byte(`"project_memberships"`)) {
		t.Fatalf("privacy export download: %d %s", got.Code, got.Body.String())
	}
	deletion := do("subject", http.MethodPost, "/me/privacy-requests", map[string]string{"type": "deletion", "reason": "I no longer want an active account."})
	if deletion.Code != http.StatusCreated {
		t.Fatalf("deletion request: %d %s", deletion.Code, deletion.Body.String())
	}
	var deletionEnvelope struct {
		Data struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := json.Unmarshal(deletion.Body.Bytes(), &deletionEnvelope); err != nil {
		t.Fatal(err)
	}
	if got := do("admin", http.MethodPost, "/admin/governance/privacy-requests/"+deletionEnvelope.Data.ID+"/decision", map[string]string{"decision": "approved", "reason": "Queue policy review and retention classification."}); got.Code != http.StatusOK {
		t.Fatalf("deletion review: %d %s", got.Code, got.Body.String())
	}
	var ledgerClasses string
	if err := pool.QueryRow(ctx, `SELECT string_agg(data_class, ',' ORDER BY data_class)
		FROM privacy_deletion_ledger WHERE request_id=$1 AND state='pending'`, deletionEnvelope.Data.ID).Scan(&ledgerClasses); err != nil ||
		ledgerClasses != "activity,backup,media,portfolio,profile" {
		t.Fatalf("deletion ledger classes=%q err=%v", ledgerClasses, err)
	}
	if got := do("admin", http.MethodPost, "/admin/governance/privacy-requests/"+deletionEnvelope.Data.ID+"/execute", map[string]any{}); got.Code != http.StatusOK {
		t.Fatalf("execute approved deletion: %d %s", got.Code, got.Body.String())
	}
	var accountStatus string
	if err := pool.QueryRow(ctx, `SELECT status FROM users WHERE id=$1`, actors["subject"]).Scan(&accountStatus); err != nil || accountStatus != "deleted" {
		t.Fatalf("deleted account status=%q err=%v", accountStatus, err)
	}
	var priorExportRemoved bool
	if err := pool.QueryRow(ctx, `SELECT state='expired' AND export_data IS NULL FROM privacy_requests WHERE id=$1`, exportID).Scan(&priorExportRemoved); err != nil || !priorExportRemoved {
		t.Fatalf("deleted account export payload removal=%v err=%v", priorExportRemoved, err)
	}
	if _, err := pool.Exec(ctx, `UPDATE users SET status='active',deleted_at=NULL,display_name='Stale restored identity',profile='{"bio":"stale restore"}' WHERE id=$1`, actors["subject"]); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `UPDATE consent_records SET revoked_at=NULL WHERE user_id=$1`, actors["subject"]); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `UPDATE project_updates SET body='stale restored activity',deleted_at=NULL WHERE id=$1`, update); err != nil {
		t.Fatal(err)
	}
	if got := do("admin", http.MethodPost, "/admin/governance/privacy-requests/"+deletionEnvelope.Data.ID+"/replay", map[string]any{}); got.Code != http.StatusOK {
		t.Fatalf("restore deletion replay: %d %s", got.Code, got.Body.String())
	}
	var restoredIdentity, restoredActivity bool
	if err := pool.QueryRow(ctx, `SELECT status='deleted' AND display_name='Deleted account' AND profile='{}'::jsonb FROM users WHERE id=$1`, actors["subject"]).Scan(&restoredIdentity); err != nil || !restoredIdentity {
		t.Fatalf("restored account privacy replay=%v err=%v", restoredIdentity, err)
	}
	if err := pool.QueryRow(ctx, `SELECT body='[removed by account deletion]' AND deleted_at IS NOT NULL FROM project_updates WHERE id=$1`, update).Scan(&restoredActivity); err != nil || !restoredActivity {
		t.Fatalf("restored activity privacy replay=%v err=%v", restoredActivity, err)
	}
	incident := do("admin", http.MethodPost, "/admin/governance/incidents", map[string]string{"title": "Synthetic outage", "summary": "Test degraded local notification delivery.", "severity": "moderate", "reason": "Record synthetic incident for governance coverage."})
	if incident.Code != http.StatusCreated {
		t.Fatalf("incident create: %d %s", incident.Code, incident.Body.String())
	}
	var incidentEnvelope struct {
		Data struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := json.Unmarshal(incident.Body.Bytes(), &incidentEnvelope); err != nil {
		t.Fatal(err)
	}
	incidentID := incidentEnvelope.Data.ID
	if got := do("admin", http.MethodPatch, "/admin/governance/incidents/"+incidentID, map[string]string{"state": "resolved", "reason": "Synthetic delivery recovered during test."}); got.Code != http.StatusOK {
		t.Fatalf("incident resolution: %d %s", got.Code, got.Body.String())
	}
	if got := do("outsider", http.MethodGet, "/admin/governance/incidents/"+incidentID+"/events", nil); got.Code != http.StatusForbidden {
		t.Fatalf("cross-campus incident history: %d", got.Code)
	}
	if got := do("admin", http.MethodGet, "/admin/governance/incidents/"+incidentID+"/events", nil); got.Code != http.StatusOK || !bytes.Contains(got.Body.Bytes(), []byte("Synthetic delivery recovered")) {
		t.Fatalf("incident history: %d %s", got.Code, got.Body.String())
	}
	supportRequest := do("admin", http.MethodPost, "/admin/governance/support-grants", map[string]string{"resource_type": "incident", "resource_id": incidentID, "reason": "Review incident metadata for a support request."})
	if supportRequest.Code != http.StatusCreated {
		t.Fatalf("support request: %d %s", supportRequest.Code, supportRequest.Body.String())
	}
	var supportEnvelope struct {
		Data struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := json.Unmarshal(supportRequest.Body.Bytes(), &supportEnvelope); err != nil {
		t.Fatal(err)
	}
	if got := do("reviewer", http.MethodPost, "/admin/governance/support-grants/"+supportEnvelope.Data.ID+"/decision", map[string]any{"decision": "approved", "hours": 2, "reason": "Independent approval for bounded metadata access."}); got.Code != http.StatusOK {
		t.Fatalf("support approval: %d %s", got.Code, got.Body.String())
	}
	if got := do("outsider", http.MethodGet, "/admin/governance/support-grants/"+supportEnvelope.Data.ID+"/resource", nil); got.Code != http.StatusForbidden {
		t.Fatalf("ungranted support metadata access: %d", got.Code)
	}
	if got := do("admin", http.MethodGet, "/admin/governance/support-grants/"+supportEnvelope.Data.ID+"/resource", nil); got.Code != http.StatusOK || bytes.Contains(got.Body.Bytes(), []byte("summary")) {
		t.Fatalf("scoped support metadata: %d %s", got.Code, got.Body.String())
	}
	if _, err := pool.Exec(ctx, `UPDATE support_access_grants SET expires_at=now()-interval '1 second' WHERE id=$1`, supportEnvelope.Data.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `UPDATE privacy_requests SET download_expires_at=now()-interval '1 second' WHERE id=$1`, exportID); err != nil {
		t.Fatal(err)
	}
	governance.CleanupExpired(ctx, pool, logger)
	var expiredGrant, expiredExport bool
	if err := pool.QueryRow(ctx, `SELECT state='expired' FROM support_access_grants WHERE id=$1`, supportEnvelope.Data.ID).Scan(&expiredGrant); err != nil || !expiredGrant {
		t.Fatalf("support grant expiry=%v err=%v", expiredGrant, err)
	}
	if err := pool.QueryRow(ctx, `SELECT state='expired' AND export_data IS NULL FROM privacy_requests WHERE id=$1`, exportID).Scan(&expiredExport); err != nil || !expiredExport {
		t.Fatalf("privacy export expiry=%v err=%v", expiredExport, err)
	}
	if got := do("admin", http.MethodGet, "/campus/reports/summary", nil); got.Code != http.StatusOK || !bytes.Contains(got.Body.Bytes(), []byte(`"suppression_threshold":5`)) || !bytes.Contains(got.Body.Bytes(), []byte(`"suppressed":true`)) || bytes.Contains(got.Body.Bytes(), []byte(`"students":2`)) {
		t.Fatalf("small cohort suppression: %d %s", got.Code, got.Body.String())
	}
	exportRequest := do("admin", http.MethodPost, "/campus/reports/export-grants", map[string]string{"scope_id": cohortID, "purpose": "Governance integration export check"})
	if exportRequest.Code != http.StatusCreated {
		t.Fatalf("export request: %d %s", exportRequest.Code, exportRequest.Body.String())
	}
	var exportGrantEnvelope struct {
		Data struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := json.Unmarshal(exportRequest.Body.Bytes(), &exportGrantEnvelope); err != nil {
		t.Fatal(err)
	}
	exportGrantID := exportGrantEnvelope.Data.ID
	if got := do("admin", http.MethodPost, "/admin/campus/reports/export-grants/"+exportGrantID+"/decision", map[string]string{"decision": "approved", "reason": "Self-approval must be denied."}); got.Code != http.StatusForbidden {
		t.Fatalf("export self-approval: %d %s", got.Code, got.Body.String())
	}
	if got := do("reviewer", http.MethodPost, "/admin/campus/reports/export-grants/"+exportGrantID+"/decision", map[string]string{"decision": "approved", "reason": "Independent review approves this scoped request."}); got.Code != http.StatusOK {
		t.Fatalf("export independent approval: %d %s", got.Code, got.Body.String())
	}
	if got := do("reviewer", http.MethodGet, "/campus/reports/export-grants/"+exportGrantID+".csv", nil); got.Code != http.StatusConflict || !bytes.Contains(got.Body.Bytes(), []byte("aggregate_suppressed")) {
		t.Fatalf("suppressed export download: %d %s", got.Code, got.Body.String())
	}
	if _, err := pool.Exec(ctx, `WITH added AS (
		INSERT INTO users(college_id,email,email_normalized,display_name,handle,account_type)
			SELECT $1,'report-'||n||'@fixture.test','report-'||n||'@fixture.test','Report Student '||n,'report_student_'||n,'campus'
			FROM generate_series(1,5) n RETURNING college_id,id
		)
		INSERT INTO academic_enrollments(college_id,cohort_id,user_id) SELECT college_id,$2,id FROM added`, college, cohortID); err != nil {
		t.Fatal(err)
	}
	if got := do("admin", http.MethodGet, "/campus/reports/summary", nil); got.Code != http.StatusOK ||
		!bytes.Contains(got.Body.Bytes(), []byte(`"projects":`)) || bytes.Contains(got.Body.Bytes(), []byte(`"pbl_teams":`)) {
		t.Fatalf("reportable cohort summary: %d %s", got.Code, got.Body.String())
	}
	if got := do("reviewer", http.MethodGet, "/campus/reports/export-grants/"+exportGrantID+".csv", nil); got.Code != http.StatusOK ||
		!bytes.HasPrefix(got.Body.Bytes(), []byte("course,term,cohort,active_students,projects\n")) {
		t.Fatalf("cohort export download: %d %s", got.Code, got.Body.String())
	}
	if _, err := pool.Exec(ctx, `UPDATE institutional_export_grants SET expires_at=now()-interval '1 second' WHERE id=$1`, exportGrantID); err != nil {
		t.Fatal(err)
	}
	governance.CleanupExpired(ctx, pool, logger)
	if err := pool.QueryRow(ctx, `SELECT state='expired' FROM institutional_export_grants WHERE id=$1`, exportGrantID).Scan(&expiredExport); err != nil || !expiredExport {
		t.Fatalf("institutional export expiry=%v err=%v", expiredExport, err)
	}
	var immutableEvents int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM moderation_case_events WHERE case_id=$1`, caseID).Scan(&immutableEvents); err != nil || immutableEvents < 3 {
		t.Fatalf("case event history count=%d err=%v", immutableEvents, err)
	}
}
