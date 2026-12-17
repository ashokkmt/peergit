package integration_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"

	"peergit/internal/collaboration"
	"peergit/internal/governance"
	"peergit/internal/health"
	"peergit/internal/identity"
	"peergit/internal/notification"
	"peergit/internal/platform/errormanager"
	httpserver "peergit/internal/platform/http"
	"peergit/internal/platform/outbox"
	"peergit/migrations"
)

func TestCampusTestingLifecycle(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set TEST_DATABASE_URL for campus testing")
	}
	ctx := t.Context()
	pool := testPool(t, ctx, dsn)
	if err := migrations.Apply(ctx, pool, migrations.Files); err != nil {
		t.Fatal(err)
	}

	var college, otherCollege string
	if err := pool.QueryRow(ctx, `INSERT INTO colleges(slug,name) VALUES('testing','Testing Campus') RETURNING id::text`).Scan(&college); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `INSERT INTO colleges(slug,name) VALUES('other','Other Campus') RETURNING id::text`).Scan(&otherCollege); err != nil {
		t.Fatal(err)
	}
	key := []byte("phase one b test session and cursor fixture key")
	actors, tokens, csrf := map[string]string{}, map[string]string{}, map[string]string{}
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	assert := func(query string, args ...any) {
		t.Helper()
		var ok bool
		if err := pool.QueryRow(ctx, query, args...).Scan(&ok); err != nil || !ok {
			t.Fatalf("storage assertion failed (%v): %s", err, query)
		}
	}
	wantForeignKeyViolation := func(query string, args ...any) {
		t.Helper()
		_, err := pool.Exec(ctx, query, args...)
		var pgErr *pgconn.PgError
		if !errors.As(err, &pgErr) || pgErr.Code != "23503" {
			t.Fatalf("expected foreign key violation, got %v", err)
		}
	}
	assert(`SELECT NOT EXISTS (SELECT 1 FROM information_schema.tables
		WHERE table_schema=current_schema() AND table_name LIKE 'campus_test_%')`)
	for _, actor := range []string{"author", "tester", "reviewer", "outsider"} {
		campus := college
		if actor == "outsider" {
			campus = otherCollege
		}
		var id string
		if err := pool.QueryRow(ctx, `INSERT INTO users(college_id,email,email_normalized,display_name,handle,account_type)
			VALUES($1,$2,$2,$3,$3,'campus') RETURNING id::text`, campus, actor+"@example.test", actor).Scan(&id); err != nil {
			t.Fatal(err)
		}
		actors[actor], tokens[actor] = id, "phase1b-"+actor
		exec(`INSERT INTO campus_verifications(college_id,user_id,source) VALUES($1,$2,'administrator_review')`, campus, id)
		exec(`INSERT INTO consent_records(user_id,purpose,policy_version) VALUES($1,'terms','draft-1'),($1,'privacy','draft-1')`, id)
		exec(`INSERT INTO sessions(user_id,college_id,token_hash,csrf_hash,mfa_verified_at,expires_at)
			VALUES($1,$2,$3,$4,now(),now()+interval '1 hour')`, id, campus, sessionHash(key, tokens[actor]), sessionCSRFHash(key, tokens[actor]))
	}
	exec(`INSERT INTO campus_roles(college_id,user_id,role) VALUES($1,$2,'campus_admin')`, college, actors["reviewer"])
	exec(`INSERT INTO mfa_credentials(user_id,encrypted_secret,enabled_at) VALUES($1,'fixture',now())`, actors["reviewer"])

	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	errs := errormanager.NewManager(logger)
	const origin = "http://testing.example.test"
	auth := identity.NewHandler(pool, identity.Config{AppOrigin: origin, SessionHashKey: string(key)}, logger, errs)
	gov := governance.NewHandler(pool, auth, nil, errs)
	discovery := collaboration.NewHandler(pool, auth, logger, errs, key)
	notices := notification.NewHandler(pool, auth)
	router := httpserver.NewRouter(health.NewHandler(errs, pool), logger, errs, auth.Register, gov.Register, discovery.Register, notices.Register)
	call := func(actor, method, path string, body any) *httptest.ResponseRecorder {
		t.Helper()
		var data []byte
		if body != nil {
			var err error
			data, err = json.Marshal(body)
			if err != nil {
				t.Fatal(err)
			}
		}
		req := httptest.NewRequest(method, origin+"/api/v1"+path, bytes.NewReader(data))
		req.Header.Set("Origin", origin)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-CSRF-Token", csrf[actor])
		if token := tokens[actor]; token != "" {
			req.AddCookie(&http.Cookie{Name: "peergit_session", Value: token})
		}
		result := httptest.NewRecorder()
		router.ServeHTTP(result, req)
		return result
	}
	want := func(actor, method, path string, body any, status int) map[string]any {
		t.Helper()
		result := call(actor, method, path, body)
		if result.Code != status {
			t.Fatalf("%s %s %s: %d want %d: %s", actor, method, path, result.Code, status, result.Body)
		}
		if status >= 400 || status == 204 {
			return nil
		}
		var envelope struct{ Data map[string]any }
		if err := json.Unmarshal(result.Body.Bytes(), &envelope); err != nil {
			t.Fatal(err)
		}
		return envelope.Data
	}
	for actor := range actors {
		csrf[actor] = want(actor, "GET", "/session", nil, 200)["csrf_token"].(string)
	}

	postInput := map[string]string{"title": "Workshop signup", "demo_url": "https://workshop.example.org/signup", "task": "Register using only a keyboard."}
	want("", "POST", "/app-posts", postInput, 401)
	savedCSRF := csrf["author"]
	csrf["author"] = "missing"
	want("author", "POST", "/app-posts", postInput, 403)
	csrf["author"] = savedCSRF
	id := want("author", "POST", "/app-posts", postInput, 201)["id"].(string)
	assert(`SELECT EXISTS (SELECT 1 FROM project_discussions WHERE id=$1 AND college_id=$2
		AND project_id IS NULL AND testing_project_id IS NULL AND demo_url=$3)`, id, college, postInput["demo_url"])
	post := "/app-posts/" + id
	want("outsider", "GET", post, nil, 404)
	if items := want("tester", "GET", "/feed", nil, 200)["items"].([]any); len(items) != 1 || items[0].(map[string]any)["kind"] != "test_post" {
		t.Fatalf("testing feed cards: %+v", items)
	}
	want("author", "POST", post+"/feedback", map[string]string{"outcome": "worked"}, 403)
	want("tester", "POST", post+"/feedback", map[string]string{"outcome": "got_stuck"}, 400)
	feedback := want("tester", "POST", post+"/feedback", map[string]string{"outcome": "got_stuck", "note": "The private fixture text should stay in the thread."}, 201)["id"].(string)
	assert(`SELECT EXISTS (SELECT 1 FROM project_comments WHERE id=$1 AND discussion_id=$2 AND project_id IS NULL AND test_kind='feedback')`, feedback, id)
	thread := post + "/feedback/" + feedback
	want("tester", "POST", post+"/feedback", map[string]string{"outcome": "worked"}, 409)
	want("outsider", "GET", thread+"/replies", nil, 404)

	queue := outbox.Queue{Pool: pool}
	delivery, err := queue.Claim(ctx, "project.activity", "phase1b-test", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	materialize := notification.OutboxHandler(pool, notification.Mail{})
	for range 2 {
		if err = materialize(ctx, delivery); err != nil {
			t.Fatal(err)
		}
	}
	if err = queue.Complete(ctx, delivery); err != nil {
		t.Fatal(err)
	}
	inbox := want("author", "GET", "/notifications", nil, 200)["items"].([]any)
	if len(inbox) != 1 || inbox[0].(map[string]any)["test_post_id"] != id ||
		strings.Contains(inbox[0].(map[string]any)["body"].(string), "private fixture") {
		t.Fatalf("feedback notification replay or visibility: %+v", inbox)
	}
	exec(`INSERT INTO user_blocks(college_id,blocker_id,blocked_id) VALUES($1,$2,$3)`, college, actors["author"], actors["tester"])
	want("tester", "GET", post, nil, 404)
	if items := want("author", "GET", "/notifications", nil, 200)["items"].([]any); len(items) != 0 {
		t.Fatalf("blocked notice: %+v", items)
	}
	exec(`DELETE FROM user_blocks WHERE blocker_id=$1 AND blocked_id=$2`, actors["author"], actors["tester"])

	var project, binding string
	if err = pool.QueryRow(ctx, `WITH p AS (
		INSERT INTO projects(college_id,slug,title,summary,project_type,visibility,lifecycle,created_by)
		VALUES($1,'workshop','Workshop project','Workshop app','side_project','campus','active',$2) RETURNING id
	), i AS (
		INSERT INTO github_installations(college_id,external_installation_id,account_external_id,account_login,target_type,repository_selection,permissions,added_by)
		VALUES($1,17,18,'fixture','User','selected','{}',$2) RETURNING id
	), r AS (
		INSERT INTO repositories(college_id,project_id,created_by) SELECT $1,p.id,$2 FROM p RETURNING id,project_id
	), m AS (
		INSERT INTO project_members(college_id,project_id,user_id,role) SELECT $1,p.id,$2,'owner' FROM p
	)
	INSERT INTO repository_bindings(college_id,repository_id,installation_id,external_repository_id,owner_login,repository_name,visibility,linked_by)
	SELECT $1,r.id,i.id,19,'fixture','workshop','public',$2 FROM r,i
	RETURNING (SELECT id::text FROM p),id::text`, college, actors["author"]).Scan(&project, &binding); err != nil {
		t.Fatal(err)
	}
	want("tester", "POST", "/app-posts", map[string]string{"title": "Unauthorized attachment", "task": "Use the keyboard", "demo_url": "https://workshop.example.org", "project_id": project}, 404)
	want("author", "PATCH", post+"/project", map[string]any{"project_id": project, "version": 1}, 200)
	want("author", "PATCH", post+"/project", map[string]any{"project_id": "", "version": 1}, 409)
	if data := want("tester", "GET", post, nil, 200); data["project_id"] != project {
		t.Fatalf("attachment missing: %+v", data)
	}
	assert(`SELECT EXISTS (SELECT 1 FROM project_discussions WHERE id=$1 AND testing_project_id=$2 AND project_id IS NULL)`, id, project)
	discussions := "/projects/" + project + "/discussions"
	discussion := want("author", "POST", discussions, map[string]string{"title": "Project discussion", "body": "Ordinary project collaboration."}, 201)["id"]
	if items := want("tester", "GET", discussions, nil, 200)["items"].([]any); len(items) != 1 || items[0].(map[string]any)["id"] != discussion {
		t.Fatalf("project discussion list mixed testing and ordinary content: %+v", items)
	}
	want("author", "GET", "/app-posts/"+discussion.(string), nil, 404)
	wantForeignKeyViolation(`UPDATE project_comments SET discussion_id=$2 WHERE id=$1`, feedback, discussion)
	want("author", "POST", post+"/close", map[string]int{"version": 2}, 200)
	want("reviewer", "POST", post+"/feedback", map[string]string{"outcome": "worked"}, 409)

	retest := map[string]any{"client_reply_id": "00000000-0000-4000-8000-000000000001", "version": 1, "body": "Fixed the button focus.", "provider_url": "https://github.com/fixture/workshop/pull/42"}
	want("tester", "POST", thread+"/retest", retest, 404)
	replyID := want("author", "POST", thread+"/retest", retest, 201)["id"]
	assert(`SELECT EXISTS (SELECT 1 FROM project_comments WHERE id=$1 AND discussion_id=$2 AND parent_comment_id=$3
		AND project_id IS NULL AND testing_action='request_retest' AND testing_round=1)`, replyID, id, feedback)
	wantForeignKeyViolation(`UPDATE project_comments SET parent_comment_id=id WHERE id=$1`, replyID)
	if replay := want("author", "POST", thread+"/retest", retest, 201)["id"]; replay != replyID {
		t.Fatalf("retest replay added a reply: %s", replay)
	}
	verdict := map[string]any{"client_reply_id": "00000000-0000-4000-8000-000000000002", "version": 2, "verdict": "fixed"}
	want("reviewer", "POST", thread+"/verdict", verdict, 404)
	want("tester", "POST", thread+"/verdict", verdict, 201)
	verdict["client_reply_id"] = "00000000-0000-4000-8000-000000000003"
	want("tester", "POST", thread+"/verdict", verdict, 409)
	items := want("tester", "GET", thread+"/replies", nil, 200)["items"].([]any)
	if len(items) != 2 || items[0].(map[string]any)["provider_url"] != retest["provider_url"] {
		t.Fatalf("retest replies: %+v", items)
	}
	exec(`UPDATE repository_bindings SET visibility='private' WHERE id=$1`, binding)
	if got := want("tester", "GET", thread+"/replies", nil, 200)["items"].([]any)[0].(map[string]any)["provider_url"]; got != nil {
		t.Fatalf("private PR projected: %s", got)
	}
	exec(`UPDATE repository_bindings SET access_state='permission_lost' WHERE id=$1`, binding)
	if data := want("tester", "GET", post, nil, 200); data["project_id"] != nil || data["title"] != postInput["title"] {
		t.Fatalf("standalone post lost with attachment: %+v", data)
	}
	if got := want("tester", "GET", thread+"/replies", nil, 200)["items"].([]any)[0].(map[string]any)["provider_url"]; got != nil {
		t.Fatalf("revoked provider reference: %s", got)
	}

	reportInput := map[string]any{"feedback_id": feedback, "reply_id": replyID, "reason": "Please review this testing reply."}
	report := want("tester", "POST", post+"/reports", reportInput, 201)["id"].(string)
	if replay := want("tester", "POST", post+"/reports", reportInput, 201)["id"]; replay != report {
		t.Fatalf("report replay added a report: %s", replay)
	}
	assert(`SELECT EXISTS (SELECT 1 FROM project_content_reports WHERE id=$1 AND project_id IS NULL AND comment_id=$2
		AND test_comment_kind='reply' AND details=$3)`, report, replyID, reportInput["reason"])
	wantForeignKeyViolation(`UPDATE project_content_reports SET test_comment_kind='feedback' WHERE id=$1`, report)
	var caseID string
	if err = pool.QueryRow(ctx, `SELECT id::text FROM moderation_cases WHERE college_id=$1 AND source_type='campus_test' AND source_report_id=$2`, college, report).Scan(&caseID); err != nil {
		t.Fatal(err)
	}
	want("reviewer", "POST", "/admin/governance/cases/"+caseID+"/decision", map[string]string{"decision": "hide_content", "reason": "Hide this reported reply."}, 200)
	if items := want("tester", "GET", thread+"/replies", nil, 200)["items"].([]any); len(items) != 1 {
		t.Fatalf("moderated reply visible: %+v", items)
	}
	appeal := want("author", "POST", "/governance/cases/"+caseID+"/appeals", map[string]string{"reason": "Please restore the documentation in this reply."}, 201)["id"].(string)
	want("reviewer", "POST", "/admin/governance/appeals/"+appeal+"/decision", map[string]string{"decision": "reversed", "reason": "The reply can be restored."}, 200)
	if items := want("tester", "GET", thread+"/replies", nil, 200)["items"].([]any); len(items) != 2 {
		t.Fatalf("appeal did not restore reply: %+v", items)
	}

	// Both transactions lock the same post, so a submission can win the race but cannot follow closure.
	racingID := want("author", "POST", "/app-posts", postInput, 201)["id"].(string)
	racingPost := "/app-posts/" + racingID
	start := make(chan struct{})
	result := make(chan int, 2)
	go func() {
		<-start
		result <- call("author", "POST", racingPost+"/close", map[string]int{"version": 1}).Code
	}()
	go func() {
		<-start
		result <- call("tester", "POST", racingPost+"/feedback", map[string]string{"outcome": "worked"}).Code
	}()
	close(start)
	first, second := <-result, <-result
	if first != 200 {
		first, second = second, first
	}
	if first != 200 || (second != 201 && second != 409) {
		t.Fatalf("close and feedback race: %d, %d", first, second)
	}
	want("reviewer", "POST", racingPost+"/feedback", map[string]string{"outcome": "worked"}, 409)

	for range 21 {
		want("author", "POST", "/app-posts", postInput, 201)
	}
	firstPage := want("author", "GET", "/app-posts", nil, 200)
	next, _ := firstPage["next_cursor"].(string)
	if len(firstPage["items"].([]any)) != 20 || next == "" {
		t.Fatalf("expected a signed next page: %+v", firstPage)
	}
	secondPage := want("author", "GET", "/app-posts?cursor="+next, nil, 200)
	if len(secondPage["items"].([]any)) != 1 {
		t.Fatalf("unexpected second page: %+v", secondPage)
	}
	want("outsider", "GET", "/app-posts?cursor="+next, nil, 400)

	deletion := want("tester", "POST", "/me/privacy-requests", map[string]string{"type": "deletion"}, 201)["id"].(string)
	want("reviewer", "POST", "/admin/governance/privacy-requests/"+deletion+"/decision", map[string]string{"decision": "approved", "reason": "Approved synthetic privacy deletion."}, 200)
	want("reviewer", "POST", "/admin/governance/privacy-requests/"+deletion+"/execute", map[string]string{}, 200)
	if items := want("author", "GET", post+"/feedback", nil, 200)["items"].([]any); len(items) != 0 {
		t.Fatalf("deleted feedback still visible: %+v", items)
	}
	if items := want("author", "GET", "/notifications", nil, 200)["items"].([]any); len(items) != 0 {
		t.Fatalf("deleted feedback notice still visible: %+v", items)
	}
}
