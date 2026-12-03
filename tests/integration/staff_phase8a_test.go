package integration_test

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha1"
	"encoding/base32"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"peergit/internal/academic"
	"peergit/internal/health"
	"peergit/internal/identity"
	"peergit/internal/platform/errormanager"
	httpserver "peergit/internal/platform/http"
	"peergit/internal/platform/jobs"
	"peergit/migrations"
)

func TestPhase8AUpgrade(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set TEST_DATABASE_URL for the Phase 8 upgrade proof")
	}
	ctx := t.Context()
	pool := testPool(t, ctx, dsn)
	before := fstest.MapFS{}
	files, err := fs.ReadDir(migrations.Files, ".")
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range files {
		if file.IsDir() || file.Name() >= "0018" {
			continue
		}
		data, err := fs.ReadFile(migrations.Files, file.Name())
		if err != nil {
			t.Fatal(err)
		}
		before[file.Name()] = &fstest.MapFile{Data: data}
	}
	if len(before) != 17 {
		t.Fatalf("expected Phase 8's 17 migrations, found %d", len(before))
	}
	if err := migrations.Apply(ctx, pool, before); err != nil {
		t.Fatal(err)
	}
	var student string
	err = pool.QueryRow(ctx, `WITH campus AS (
		INSERT INTO colleges(slug,name) VALUES('phase8-upgrade','Phase 8 Test Campus') RETURNING id
	) INSERT INTO users(college_id,email,email_normalized,display_name,handle,account_type)
		SELECT id,'student@fixture.test','student@fixture.test','Test Student','upgrade_student','campus' FROM campus RETURNING id::text`).Scan(&student)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = pool.Exec(ctx, `INSERT INTO user_identities(user_id,provider,subject) VALUES($1,'github','1200')`, student); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := migrations.Apply(ctx, pool, migrations.Files); err != nil {
			t.Fatal(err)
		}
	}
	var unchanged, retained bool
	err = pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM users u JOIN user_identities i ON i.user_id=u.id
		WHERE u.id=$1 AND u.account_type='campus' AND i.provider='github' AND i.subject='1200'),
		to_regclass('mentor_profiles') IS NOT NULL AND to_regclass('faculty_verification_requests') IS NOT NULL`, student).Scan(&unchanged, &retained)
	if err != nil || !unchanged || !retained {
		t.Fatalf("upgrade did not preserve the student or retained legacy tables: %t %t %v", unchanged, retained, err)
	}
}

func TestPhase8ACollegeAdminBootstrapQueuesSetup(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set TEST_DATABASE_URL for college-admin bootstrap coverage")
	}
	ctx := t.Context()
	pool := testPool(t, ctx, dsn)
	if err := migrations.Apply(ctx, pool, migrations.Files); err != nil {
		t.Fatal(err)
	}
	if err := identity.CreateCollege(ctx, pool, "admin-seed", "Admin Seed College"); err != nil {
		t.Fatalf("create college: %v", err)
	}
	var college string
	if err := pool.QueryRow(ctx, `SELECT id::text FROM colleges WHERE slug='admin-seed' AND status='active'`).Scan(&college); err != nil {
		t.Fatal(err)
	}
	var domains int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM college_domains WHERE college_id=$1`, college).Scan(&domains); err != nil || domains != 0 {
		t.Fatalf("college creation must not add domains: count=%d err=%v", domains, err)
	}
	if err := identity.CreateCollege(ctx, pool, "admin-seed", "Duplicate College"); err == nil {
		t.Fatal("duplicate college slug was accepted")
	}
	const email, key = "college-admin@fixture.test", "phase8a fixture staff email encryption key"
	created, err := identity.BootstrapCollegeAdmin(ctx, pool, "admin-seed", email, key)
	if err != nil || !created {
		t.Fatalf("college admin bootstrap: created=%t err=%v", created, err)
	}
	created, err = identity.BootstrapCollegeAdmin(ctx, pool, "admin-seed", email, key)
	if err != nil || !created {
		t.Fatalf("repeat bootstrap did not reissue pending setup: queued=%t err=%v", created, err)
	}
	var pending, queued bool
	var links, openLinks int
	err = pool.QueryRow(ctx, `SELECT u.email_verified_at IS NULL AND sc.campus_admin AND sc.password_hash IS NULL AND
		EXISTS(SELECT 1 FROM campus_roles r WHERE r.user_id=u.id AND r.college_id=u.college_id AND r.role='campus_admin'),
		EXISTS(SELECT 1 FROM staff_password_links l JOIN jobs j ON j.id=l.job_id WHERE l.user_id=u.id AND l.purpose='setup' AND l.closed_at IS NULL AND j.state='ready'),
		(SELECT count(*) FROM staff_password_links l WHERE l.user_id=u.id),
		(SELECT count(*) FROM staff_password_links l WHERE l.user_id=u.id AND l.closed_at IS NULL)
		FROM users u JOIN staff_credentials sc ON sc.user_id=u.id WHERE u.college_id=$1 AND u.email_normalized=$2`, college, email).Scan(&pending, &queued, &links, &openLinks)
	if err != nil || !pending || !queued || links != 2 || openLinks != 1 {
		t.Fatalf("expected pending account and one replacement setup link: pending=%t queued=%t links=%d open=%d err=%v", pending, queued, links, openLinks, err)
	}
	if _, err := pool.Exec(ctx, `UPDATE staff_credentials SET password_salt=decode(repeat('b',32),'hex'),password_hash=decode(repeat('a',64),'hex') WHERE user_id=(SELECT id FROM users WHERE college_id=$1 AND email_normalized=$2)`, college, email); err != nil {
		t.Fatal(err)
	}
	created, err = identity.BootstrapCollegeAdmin(ctx, pool, "admin-seed", email, key)
	if err != nil || created {
		t.Fatalf("completed setup must not queue another link: queued=%t err=%v", created, err)
	}
}

func TestPhase8AStaffLifecycle(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set TEST_DATABASE_URL for the Phase 8A staff and email checks")
	}
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	pool := testPool(t, ctx, dsn)
	if err := migrations.Apply(ctx, pool, migrations.Files); err != nil {
		t.Fatal(err)
	}
	const operator = "operator@fixture.test"
	const staffEmailKey = "phase8a fixture staff email encryption key"
	const password = "a synthetic fixture passphrase"
	const replacement = "a second synthetic fixture passphrase"
	const sessionKey = "phase8a fixture session signing key"
	const origin = "http://student.test"
	const facultyOrigin = "http://faculty.test"
	const adminOrigin = "http://admin.test"
	readPassword := func() (string, error) { return password, nil }
	type bootstrapResult struct {
		created bool
		err     error
	}
	results := make(chan bootstrapResult, 2)
	for range 2 {
		go func() {
			created, err := identity.BootstrapAdmin(ctx, pool, operator, readPassword)
			results <- bootstrapResult{created, err}
		}()
	}
	first, second := <-results, <-results
	if first.err != nil || second.err != nil || first.created == second.created {
		t.Fatalf("concurrent bootstrap returned %+v and %+v", first, second)
	}
	if _, err := identity.BootstrapAdmin(ctx, pool, "other@fixture.test", readPassword); err == nil {
		t.Fatal("bootstrapped a second administrator")
	}
	var college string
	if err := pool.QueryRow(ctx, `INSERT INTO colleges(slug,name) VALUES('staff','Staff Test Campus') RETURNING id::text`).Scan(&college); err != nil {
		t.Fatal(err)
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	errs := errormanager.NewManager(logger)
	auth := identity.NewHandler(pool, identity.Config{AppOrigin: origin, FacultyOrigin: facultyOrigin, AdminOrigin: adminOrigin, SessionHashKey: sessionKey, StaffEmailKey: staffEmailKey,
		MFAEncryptionKey: "phase8a fixture authenticator encryption key"}, logger, errs)
	router := httpserver.NewRouter(health.NewHandler(errs, pool), logger, errs, auth.Register, academic.NewHandler(pool, auth, errs).Register)

	cookies := map[string]*http.Cookie{}
	csrf := map[string]string{}
	do := func(actor, method, route string, body any, want int) map[string]any {
		t.Helper()
		data, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		requestOrigin := origin
		if actor == "admin" || strings.Contains(route, "/auth/admin/") {
			requestOrigin = adminOrigin
		}
		if actor == "faculty" || strings.Contains(route, "/auth/faculty/") {
			requestOrigin = facultyOrigin
		}
		req := httptest.NewRequest(method, requestOrigin+"/api/v1"+route, bytes.NewReader(data))
		if cookies[actor] != nil {
			req.AddCookie(cookies[actor])
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Origin", requestOrigin)
		req.Header.Set("X-CSRF-Token", csrf[actor])
		response := httptest.NewRecorder()
		router.ServeHTTP(response, req)
		if response.Code != want {
			t.Fatalf("%s %s as %s: got %d want %d: %s", method, route, actor, response.Code, want, response.Body.String())
		}
		if issue := response.Result().Cookies(); len(issue) > 0 {
			cookies[actor] = issue[0]
		}
		var envelope struct{ Data map[string]any }
		_ = json.Unmarshal(response.Body.Bytes(), &envelope)
		return envelope.Data
	}
	readSession := func(actor string) map[string]any {
		data := do(actor, "GET", "/session", nil, 200)
		csrf[actor], _ = data["csrf_token"].(string)
		return data
	}
	enrollMFA := func(actor string) {
		data := do(actor, "POST", "/auth/mfa/enroll", map[string]string{}, 200)
		do(actor, "POST", "/auth/mfa/confirm", map[string]string{"code": phase8AuthenticatorCode(t, data["secret"].(string))}, 200)
	}
	challenge := do("admin", "POST", "/auth/admin/login", map[string]string{"email": operator, "password": password}, 202)
	queue := jobs.Queue{Pool: pool}
	claim, err := queue.ClaimTypes(ctx, "phase8a-admin-otp-test", time.Minute, []string{identity.AdminLoginOTPJob})
	if err != nil {
		t.Fatal(err)
	}
	var loginCode string
	mailer := identity.AdminLoginOTPHandler(pool, staffEmailKey, func(_ context.Context, _, _, _, message, _ string) error {
		fields := strings.Fields(message)
		if len(fields) > 6 {
			loginCode = strings.TrimSuffix(fields[6], ".")
		}
		return nil
	})
	if _, err = mailer(ctx, claim); err != nil || len(loginCode) != 6 {
		t.Fatalf("deliver admin OTP: code=%q err=%v", loginCode, err)
	}
	do("admin", "POST", "/auth/admin/login/verify", map[string]string{"challenge_id": challenge["challenge_id"].(string), "code": loginCode}, 204)
	if err = queue.Complete(ctx, claim, ""); err != nil {
		t.Fatal(err)
	}
	readSession("admin")
	do("admin", "GET", "/admin/faculty/catalog", nil, 200)
	enrollMFA("admin")
	do("admin", "GET", "/admin/faculty/catalog", nil, 200)
	department := do("admin", "POST", "/admin/departments", map[string]string{"college_id": college, "name": "Computer Science", "slug": "computer-science"}, 201)["id"].(string)
	if len(do("admin", "GET", "/admin/departments?college_id="+college, nil, 200)["items"].([]any)) != 1 {
		t.Fatal("department catalog did not return the created department")
	}
	do("admin", "POST", "/admin/departments", map[string]string{"college_id": college, "name": "Duplicate", "slug": "computer-science"}, 409)
	var otherCollege string
	if err := pool.QueryRow(ctx, `INSERT INTO colleges(slug,name) VALUES('staff-other','Other Staff Campus') RETURNING id::text`).Scan(&otherCollege); err != nil {
		t.Fatal(err)
	}
	do("admin", "POST", "/admin/domains", map[string]string{"college_id": otherCollege, "domain": "other-staff.test"}, 201)
	otherDepartment := do("admin", "POST", "/admin/departments", map[string]string{"college_id": otherCollege, "name": "Other Department", "slug": "other-department"}, 201)["id"].(string)
	do("admin", "POST", "/admin/faculty", map[string]string{"college_id": college, "department_id": otherDepartment,
		"email": "foreign-department@staff.test", "display_name": "Foreign Department", "title": "Lecturer"}, 400)
	do("admin", "POST", "/admin/faculty", map[string]string{"college_id": college, "email": "blocked@off-campus.test",
		"display_name": "Blocked Faculty", "title": "Lecturer"}, 400)
	do("admin", "POST", "/admin/domains", map[string]string{"college_id": college, "domain": "staff.test"}, 201)
	do("admin", "GET", "/academic/pbl/setup", nil, 403)
	do("guest", "POST", "/auth/faculty/login", map[string]string{"email": operator, "password": password}, 401)

	const facultyEmail = "coordinator@off-campus.test"
	faculty := do("admin", "POST", "/admin/faculty", map[string]string{"college_id": college, "email": facultyEmail,
		"display_name": "Faculty Coordinator", "title": "Lecturer", "department_id": department}, 201)["id"].(string)
	actionPath := "/admin/faculty/" + faculty + "/actions"
	do("admin", "POST", actionPath, map[string]string{"action": "grant_coordinator"}, 204)
	do("faculty", "POST", "/auth/faculty/login", map[string]string{"email": facultyEmail, "password": password}, 401)
	deliver := func(fail bool) string {
		t.Helper()
		claim, err := queue.ClaimTypes(ctx, "phase8a-test", time.Minute, []string{identity.StaffEmailJob})
		if err != nil {
			t.Fatal(err)
		}
		var token string
		send := identity.StaffEmailHandler(pool, staffEmailKey, facultyOrigin, adminOrigin, func(_ context.Context, _, to, _, _, link string) error {
			parsed, err := url.Parse(link)
			if err != nil || parsed.Host != "faculty.test" || parsed.Path != "/faculty/password" || parsed.Fragment == "" || to != facultyEmail {
				t.Fatalf("invalid faculty mail delivery")
			}
			token = parsed.Fragment
			if fail {
				return &jobs.PermanentError{Code: "fixture_failure"}
			}
			return nil
		})
		_, err = send(ctx, claim)
		if fail {
			if err == nil {
				t.Fatal("expected a delivery failure")
			}
			_, err = pool.Exec(ctx, `UPDATE jobs SET state='dead',lease_until=NULL,worker=NULL WHERE id=$1`, claim.ID)
		} else if err == nil {
			err = queue.Complete(ctx, claim, "")
		}
		if err != nil {
			t.Fatal(err)
		}
		return token
	}
	failedLink := deliver(true)
	items := do("admin", "GET", "/admin/faculty?college_id="+college, nil, 200)["items"].([]any)
	if items[0].(map[string]any)["delivery"] != "failed" {
		t.Fatal("console did not show failed delivery")
	}
	do("admin", "POST", actionPath, map[string]string{"action": "resend_setup"}, 204)
	link := deliver(false)
	do("guest", "POST", "/auth/faculty/password", map[string]string{"token": failedLink, "password": password}, 400)
	do("guest", "POST", "/auth/faculty/password", map[string]string{"token": link, "password": password}, 204)
	do("guest", "POST", "/auth/faculty/password", map[string]string{"token": link, "password": password}, 400)
	do("faculty", "POST", "/auth/faculty/login", map[string]string{"email": facultyEmail, "password": password}, 204)
	readSession("faculty")
	do("faculty", "GET", "/me", nil, 403)
	do("faculty", "PATCH", "/me/profile", map[string]string{"display_name": "Should not change"}, 403)
	if data := do("faculty", "GET", "/faculty/me", nil, 200); data["title"] != "Lecturer" {
		t.Fatalf("faculty profile was not available: %+v", data)
	}
	do("faculty", "GET", "/admin/departments", nil, 403)
	do("admin", "GET", "/faculty/me", nil, 403)
	do("faculty", "GET", "/academic/pbl/setup", nil, 403)
	for _, purpose := range []string{"terms", "privacy"} {
		do("faculty", "PUT", "/me/consent", map[string]any{"purpose": purpose, "policy_version": "draft-1", "granted": true}, 200)
	}
	do("faculty", "GET", "/academic/projects", nil, 200)
	do("faculty", "POST", "/academic/pbl/courses", map[string]string{"code": "PBL-OS", "title": "Operating Systems"}, 403)
	enrollMFA("faculty")
	do("faculty", "GET", "/academic/pbl/setup", nil, 200)
	do("faculty", "POST", "/academic/pbl/courses", map[string]string{"code": "PBL-OS", "title": "Operating Systems"}, 201)
	do("faculty", "POST", actionPath, map[string]string{"action": "revoke_coordinator"}, 403)
	do("admin", "POST", actionPath, map[string]string{"action": "revoke_coordinator"}, 204)
	do("faculty", "GET", "/academic/pbl/setup", nil, 403)

	do("admin", "POST", actionPath, map[string]string{"action": "reset_password"}, 204)
	if data := readSession("faculty"); data["authenticated"] != false {
		t.Fatal("password reset did not invalidate faculty sessions")
	}
	do("faculty", "POST", "/auth/faculty/login", map[string]string{"email": facultyEmail, "password": password}, 401)
	reset := deliver(false)
	do("guest", "POST", "/auth/faculty/password", map[string]string{"token": reset, "password": replacement}, 204)
	do("guest", "POST", "/auth/faculty/password", map[string]string{"token": reset, "password": replacement}, 400)
	do("faculty", "POST", "/auth/faculty/login", map[string]string{"email": facultyEmail, "password": replacement}, 204)
	const studentToken = "phase8b-student-session"
	var studentID string
	if err := pool.QueryRow(ctx, `INSERT INTO users(email,email_normalized,display_name,handle,account_type,email_verified_at)
		VALUES('student@phase8b.test','student@phase8b.test','Student Example','phase8b_student','external',now()) RETURNING id::text`).Scan(&studentID); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO sessions(user_id,portal,token_hash,csrf_hash,expires_at)
		VALUES($1,'student',$2,$3,now()+interval '1 hour')`, studentID, sessionHash([]byte(sessionKey), studentToken), sessionCSRFHash([]byte(sessionKey), studentToken)); err != nil {
		t.Fatal(err)
	}
	cookies["student"] = &http.Cookie{Name: "peergit_session", Value: studentToken}
	do("student", "GET", "/me", nil, 200)
	do("student", "GET", "/faculty/me", nil, 403)
	do("student", "GET", "/admin/departments", nil, 403)
	do("admin", "POST", actionPath, map[string]string{"action": "suspend"}, 204)
	if data := readSession("faculty"); data["authenticated"] != false {
		t.Fatal("suspension did not invalidate faculty sessions")
	}
	do("admin", "POST", actionPath, map[string]string{"action": "reactivate"}, 204)
	do("faculty", "POST", "/auth/faculty/login", map[string]string{"email": facultyEmail, "password": replacement}, 204)

	const collegeAdminEmail = "college-admin@staff.test"
	if created, err := identity.BootstrapCollegeAdmin(ctx, pool, "staff", collegeAdminEmail, staffEmailKey); err != nil || !created {
		t.Fatalf("bootstrap college admin: created=%v, err=%v", created, err)
	}
	claim, err := queue.ClaimTypes(ctx, "phase8a-admin-mail-test", time.Minute, []string{identity.StaffEmailJob})
	if err != nil {
		t.Fatal(err)
	}
	adminMail := identity.StaffEmailHandler(pool, staffEmailKey, facultyOrigin, adminOrigin, func(_ context.Context, _, to, _, _, link string) error {
		parsed, err := url.Parse(link)
		if err != nil || parsed.Host != "admin.test" || parsed.Path != "/admin/password" || parsed.Fragment == "" || to != collegeAdminEmail {
			t.Fatalf("invalid administrator setup delivery: %q", link)
		}
		return nil
	})
	if _, err = adminMail(ctx, claim); err == nil {
		err = queue.Complete(ctx, claim, "")
	}
	if err != nil {
		t.Fatalf("deliver administrator setup email: %v", err)
	}
}

func phase8AuthenticatorCode(t *testing.T, secret string) string {
	t.Helper()
	key, err := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(secret)
	if err != nil {
		t.Fatal(err)
	}
	var counter [8]byte
	binary.BigEndian.PutUint64(counter[:], uint64(time.Now().Unix()/30))
	mac := hmac.New(sha1.New, key)
	_, _ = mac.Write(counter[:])
	sum := mac.Sum(nil)
	offset := int(sum[len(sum)-1] & 15)
	return fmt.Sprintf("%06d", (binary.BigEndian.Uint32(sum[offset:offset+4])&0x7fffffff)%1_000_000)
}
