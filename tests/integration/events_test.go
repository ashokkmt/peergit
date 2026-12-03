package integration_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"peergit/internal/events"
	"peergit/internal/github"
	"peergit/internal/health"
	"peergit/internal/identity"
	"peergit/internal/platform/errormanager"
	httpserver "peergit/internal/platform/http"
	"peergit/internal/platform/jobs"
	"peergit/internal/repository"
	"peergit/migrations"
)

func TestPhase7BasicEventWorkflow(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set TEST_DATABASE_URL for Phase 7 PostgreSQL event checks")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
	defer cancel()
	pool := testPool(t, ctx, dsn)
	if err := migrations.Apply(ctx, pool, migrations.Files); err != nil {
		t.Fatal(err)
	}
	stamp := fmt.Sprintf("%d", time.Now().UnixNano())
	var college string
	if err := pool.QueryRow(ctx, `INSERT INTO colleges(slug,name) VALUES($1,'Phase 7 Events') RETURNING id::text`, "events-"+stamp).Scan(&college); err != nil {
		t.Fatal(err)
	}
	var otherCollege string
	if err := pool.QueryRow(ctx, `INSERT INTO colleges(slug,name) VALUES($1,'Other Event Campus') RETURNING id::text`, "events-other-"+stamp).Scan(&otherCollege); err != nil {
		t.Fatal(err)
	}
	key := []byte("phase 7 event fixture signing key")
	users := map[string]string{}
	tokens := map[string]string{}
	csrf := map[string]string{}
	for _, actor := range []string{"manager", "one", "two", "outsider"} {
		email := actor + "+" + stamp + "@events.test"
		handle := "e7_" + actor + stamp[len(stamp)-8:]
		var userID string
		actorCollege := college
		if actor == "outsider" {
			actorCollege = otherCollege
		}
		if err := pool.QueryRow(ctx, `INSERT INTO users(college_id,email,email_normalized,display_name,handle,account_type) VALUES($1,$2,$2,$3,$4,'campus') RETURNING id::text`, actorCollege, email, actor, handle).Scan(&userID); err != nil {
			t.Fatal(err)
		}
		users[actor] = userID
		if _, err := pool.Exec(ctx, `INSERT INTO campus_verifications(college_id,user_id,source) VALUES($1,$2,'administrator_review')`, actorCollege, users[actor]); err != nil {
			t.Fatal(err)
		}
		if _, err := pool.Exec(ctx, `INSERT INTO consent_records(user_id,purpose,policy_version) VALUES($1,'terms','draft-1'),($1,'privacy','draft-1')`, users[actor]); err != nil {
			t.Fatal(err)
		}
		tokens[actor] = "phase7-" + actor + stamp
		if _, err := pool.Exec(ctx, `INSERT INTO sessions(user_id,college_id,token_hash,csrf_hash,expires_at) VALUES($1,$2,$3,$4,now()+interval '1 hour')`, users[actor], actorCollege, sessionHash(key, tokens[actor]), sessionCSRFHash(key, tokens[actor])); err != nil {
			t.Fatal(err)
		}
	}
	var org string
	if err := pool.QueryRow(ctx, `INSERT INTO organizations(college_id,kind,slug,name) VALUES($1,'club',$2,'Events Club') RETURNING id::text`, college, "events-"+stamp).Scan(&org); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO organization_members(college_id,organization_id,user_id,role) VALUES($1,$2,$3,'manager')`, college, org, users["manager"]); err != nil {
		t.Fatal(err)
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	errs := errormanager.NewManager(logger)
	auth := identity.NewHandler(pool, identity.Config{AppOrigin: "http://events.test", SessionHashKey: string(key)}, logger, errs)
	handler := events.NewHandler(pool, auth, errs)
	repositoryHandler := repository.NewHandler(pool, auth, github.New(), nil, repository.AppConfig{}, logger, errs)
	router := httpserver.NewRouter(health.NewHandler(errs, pool), logger, errs, auth.Register, handler.Register, repositoryHandler.Register)
	for actor, token := range tokens {
		req := httptest.NewRequest(http.MethodGet, "http://events.test/api/v1/session", nil)
		req.AddCookie(&http.Cookie{Name: "peergit_session", Value: token})
		res := httptest.NewRecorder()
		router.ServeHTTP(res, req)
		if res.Code != 200 {
			t.Fatalf("session %s: %d %s", actor, res.Code, res.Body.String())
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
		raw, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest(method, "http://events.test/api/v1"+path, bytes.NewReader(raw))
		req.AddCookie(&http.Cookie{Name: "peergit_session", Value: tokens[actor]})
		req.Header.Set("Content-Type", "application/json")
		if method != "GET" {
			req.Header.Set("Origin", "http://events.test")
			req.Header.Set("X-CSRF-Token", csrf[actor])
		}
		res := httptest.NewRecorder()
		router.ServeHTTP(res, req)
		return res
	}
	now := time.Now().UTC()
	start := now.Add(2 * time.Hour)
	end := now.Add(6 * time.Hour)
	create := do("manager", http.MethodPost, "/events", map[string]any{"organization_id": org, "title": "Event Fixture", "summary": "Synthetic event", "starts_at": start, "ends_at": end, "registration_opens_at": now.Add(-time.Hour), "registration_closes_at": now.Add(time.Hour), "team_deadline": now.Add(90 * time.Minute), "submission_deadline": now.Add(3 * time.Hour), "capacity": 1, "team_min": 1, "team_max": 2})
	if create.Code != http.StatusCreated {
		t.Fatalf("create event: %d %s", create.Code, create.Body.String())
	}
	var made struct {
		Data struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := json.Unmarshal(create.Body.Bytes(), &made); err != nil {
		t.Fatal(err)
	}
	eventID := made.Data.ID
	if got := do("manager", http.MethodPost, "/events/"+eventID+"/publish", map[string]any{}); got.Code != 200 {
		t.Fatalf("publish: %d %s", got.Code, got.Body.String())
	}
	if got := do("outsider", http.MethodGet, "/events/"+eventID, nil); got.Code != http.StatusNotFound {
		t.Fatalf("cross-campus event detail leaked: %d", got.Code)
	}
	if private := do("one", http.MethodGet, "/events/"+eventID, nil); private.Header().Get("Cache-Control") != "private, no-store" {
		t.Fatalf("private event response is cacheable: %q", private.Header().Get("Cache-Control"))
	}
	// The single campus seat is assigned exactly once even under concurrent requests.
	var wgDone = make(chan *httptest.ResponseRecorder, 2)
	for _, actor := range []string{"one", "two"} {
		go func(actor string) {
			wgDone <- do(actor, http.MethodPost, "/events/"+eventID+"/registrations", map[string]any{})
		}(actor)
	}
	first, second := <-wgDone, <-wgDone
	if first.Code != 201 || second.Code != 201 {
		t.Fatalf("registration statuses: %d, %d", first.Code, second.Code)
	}
	var registered, waitlisted string
	if err := pool.QueryRow(ctx, `SELECT user_id::text FROM event_registrations WHERE event_id=$1 AND state='registered'`, eventID).Scan(&registered); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `SELECT user_id::text FROM event_registrations WHERE event_id=$1 AND state='waitlisted'`, eventID).Scan(&waitlisted); err != nil {
		t.Fatal(err)
	}
	var total int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM event_registrations WHERE event_id=$1 AND state='registered'`, eventID).Scan(&total); err != nil || total != 1 {
		t.Fatalf("capacity oversubscribed: count=%d err=%v", total, err)
	}
	registeredActor := "one"
	if users[registeredActor] != registered {
		registeredActor = "two"
	}
	if got := do(registeredActor, http.MethodPost, "/events/"+eventID+"/registrations/cancel", map[string]any{}); got.Code != 200 {
		t.Fatalf("cancel: %d %s", got.Code, got.Body.String())
	}
	var promoted string
	if err := pool.QueryRow(ctx, `SELECT state FROM event_registrations WHERE event_id=$1 AND user_id=$2`, eventID, waitlisted).Scan(&promoted); err != nil || promoted != "registered" {
		t.Fatalf("waitlist promotion=%q err=%v", promoted, err)
	}
	registered = waitlisted
	team := do("manager", http.MethodPost, "/events/"+eventID+"/teams", map[string]any{})
	if team.Code != http.StatusConflict {
		t.Fatalf("unregistered manager created team: %d", team.Code)
	}
	team = do(actorForID(users, registered), http.MethodPost, "/events/"+eventID+"/teams", map[string]any{"name": "Team One"})
	if team.Code != http.StatusCreated {
		t.Fatalf("create team: %d %s", team.Code, team.Body.String())
	}
	var teamData struct {
		Data struct {
			ID       string `json:"id"`
			JoinCode string `json:"join_code"`
		} `json:"data"`
	}
	if err := json.Unmarshal(team.Body.Bytes(), &teamData); err != nil {
		t.Fatal(err)
	}
	if denied := do(actorForID(users, registered), http.MethodGet, "/academic/pbl/teams/"+teamData.Data.ID+"/repository", nil); denied.Code != http.StatusNotFound {
		t.Fatalf("event team received PBL repository access: %d %s", denied.Code, denied.Body.String())
	}
	// Join code is never stored as plaintext. The receipt stays outside repository snapshot storage.
	var storedCode string
	if err := pool.QueryRow(ctx, `SELECT encode(join_code_hash,'hex') FROM event_teams WHERE id=$1`, teamData.Data.ID).Scan(&storedCode); err != nil {
		t.Fatal(err)
	}
	if storedCode == teamData.Data.JoinCode || len(storedCode) != 64 {
		t.Fatalf("team join code was not hashed: %q", storedCode)
	}
	if _, err := pool.Exec(ctx, `UPDATE campus_events SET capacity=2 WHERE id=$1`, eventID); err != nil {
		t.Fatal(err)
	}
	if got := do(registeredActor, http.MethodPost, "/events/"+eventID+"/registrations", map[string]any{}); got.Code != 201 {
		t.Fatalf("re-register participant: %d %s", got.Code, got.Body.String())
	}
	joined := do(registeredActor, http.MethodPost, "/events/"+eventID+"/teams/join", map[string]any{"join_code": teamData.Data.JoinCode})
	if joined.Code != 200 {
		t.Fatalf("join team: %d %s", joined.Code, joined.Body.String())
	}
	student := actorForID(users, registered)
	submit := func(body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "http://events.test/api/v1/events/"+eventID+"/submissions", bytes.NewBufferString(body))
		req.AddCookie(&http.Cookie{Name: "peergit_session", Value: tokens[student]})
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Origin", "http://events.test")
		req.Header.Set("X-CSRF-Token", csrf[student])
		req.Header.Set("Idempotency-Key", "event-submit-1")
		res := httptest.NewRecorder()
		router.ServeHTTP(res, req)
		return res
	}
	subRes := submit(`{"summary":"A campus event project"}`)
	if subRes.Code != 201 {
		t.Fatalf("submit: %d %s", subRes.Code, subRes.Body.String())
	}
	var submitted struct {
		Data struct {
			ID     string `json:"id"`
			OnTime bool   `json:"on_time"`
		} `json:"data"`
	}
	if err := json.Unmarshal(subRes.Body.Bytes(), &submitted); err != nil {
		t.Fatal(err)
	}
	if !submitted.Data.OnTime {
		t.Fatal("early receipt marked late")
	}
	replayed := submit(`{"summary":"A campus event project"}`)
	var replay struct {
		Data struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if replayed.Code != http.StatusCreated || json.Unmarshal(replayed.Body.Bytes(), &replay) != nil || replay.Data.ID != submitted.Data.ID || replayed.Header().Get("Idempotent-Replay") != "true" {
		t.Fatalf("same-key retry did not replay receipt: %d %s", replayed.Code, replayed.Body.String())
	}
	if different := submit(`{"summary":"A changed project"}`); different.Code != http.StatusConflict {
		t.Fatalf("changed request reused idempotency key: %d", different.Code)
	}
	var jobID string
	if err := pool.QueryRow(ctx, `SELECT job_id::text FROM event_submissions WHERE id=$1`, submitted.Data.ID).Scan(&jobID); err != nil {
		t.Fatal(err)
	}
	if _, err := events.VerifyJob(pool)(ctx, jobs.Claim{ID: jobID, Payload: json.RawMessage(`{"submission_id":"` + submitted.Data.ID + `"}`)}); err != nil {
		t.Fatal(err)
	}
	var state string
	if err := pool.QueryRow(ctx, `SELECT verification_state FROM event_submissions WHERE id=$1`, submitted.Data.ID).Scan(&state); err != nil || state != "verified" {
		t.Fatalf("receipt verification=%q err=%v", state, err)
	}
	if _, err := pool.Exec(ctx, `UPDATE jobs SET state='dead',attempts=3,last_error_code='synthetic_failure' WHERE id=$1`, jobID); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `UPDATE event_submissions SET verification_state='failed',verified_at=NULL,failure_code='synthetic_failure' WHERE id=$1`, submitted.Data.ID); err != nil {
		t.Fatal(err)
	}
	if got := do("manager", http.MethodPost, "/events/"+eventID+"/submissions/"+submitted.Data.ID+"/retry", map[string]any{}); got.Code != 200 {
		t.Fatalf("retry receipt: %d %s", got.Code, got.Body.String())
	}
	if _, err := events.VerifyJob(pool)(ctx, jobs.Claim{ID: jobID, Payload: json.RawMessage(`{"submission_id":"` + submitted.Data.ID + `"}`)}); err != nil {
		t.Fatal(err)
	}
	if got := do("manager", http.MethodPost, "/events/"+eventID+"/submissions/"+submitted.Data.ID+"/result", map[string]any{"label": "Winner"}); got.Code != 200 {
		t.Fatalf("save result: %d %s", got.Code, got.Body.String())
	}
	hidden := do(student, http.MethodGet, "/events/"+eventID+"/submissions", nil)
	if bytes.Contains(hidden.Body.Bytes(), []byte("Winner")) {
		t.Fatalf("unpublished result leaked to student: %s", hidden.Body.String())
	}
	if got := do("manager", http.MethodPost, "/events/"+eventID+"/results/publish", map[string]any{}); got.Code != http.StatusConflict {
		t.Fatalf("results published before event end: %d", got.Code)
	}
	if _, err := pool.Exec(ctx, `UPDATE campus_events SET starts_at=clock_timestamp()-interval '6 hours',ends_at=clock_timestamp()-interval '1 minute',registration_opens_at=clock_timestamp()-interval '7 hours',registration_closes_at=clock_timestamp()-interval '5 hours',team_deadline=clock_timestamp()-interval '4 hours',submission_deadline=clock_timestamp()-interval '2 hours' WHERE id=$1`, eventID); err != nil {
		t.Fatal(err)
	}
	if got := do("manager", http.MethodPost, "/events/"+eventID+"/results/publish", map[string]any{}); got.Code != 200 {
		t.Fatalf("publish results: %d %s", got.Code, got.Body.String())
	}
	visible := do(student, http.MethodGet, "/events/"+eventID+"/submissions", nil)
	if !bytes.Contains(visible.Body.Bytes(), []byte("Winner")) {
		t.Fatalf("published result not visible: %s", visible.Body.String())
	}
	listed := do(student, http.MethodGet, "/events", nil)
	if listed.Code != http.StatusOK || !bytes.Contains(listed.Body.Bytes(), []byte(eventID)) {
		t.Fatalf("completed event/results not discoverable: %d %s", listed.Code, listed.Body.String())
	}
	lateCreate := do("manager", http.MethodPost, "/events", map[string]any{"organization_id": org, "title": "Late Event Fixture", "summary": "Synthetic late receipt", "starts_at": start, "ends_at": end, "registration_opens_at": now.Add(-time.Hour), "registration_closes_at": now.Add(time.Hour), "team_deadline": now.Add(90 * time.Minute), "submission_deadline": now.Add(3 * time.Hour), "capacity": 1, "team_min": 1, "team_max": 2})
	if lateCreate.Code != http.StatusCreated {
		t.Fatalf("late event create: %d %s", lateCreate.Code, lateCreate.Body.String())
	}
	var lateMade struct {
		Data struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := json.Unmarshal(lateCreate.Body.Bytes(), &lateMade); err != nil {
		t.Fatal(err)
	}
	lateID := lateMade.Data.ID
	if got := do("manager", http.MethodPost, "/events/"+lateID+"/publish", map[string]any{}); got.Code != 200 {
		t.Fatalf("publish late event: %d %s", got.Code, got.Body.String())
	}
	if got := do(student, http.MethodPost, "/events/"+lateID+"/registrations", map[string]any{}); got.Code != 201 {
		t.Fatalf("late event registration: %d %s", got.Code, got.Body.String())
	}
	if got := do(student, http.MethodPost, "/events/"+lateID+"/teams", map[string]any{"name": "Late Team"}); got.Code != 201 {
		t.Fatalf("late event team: %d %s", got.Code, got.Body.String())
	}
	if _, err := pool.Exec(ctx, `UPDATE campus_events SET registration_opens_at=clock_timestamp()-interval '6 minutes',registration_closes_at=clock_timestamp()-interval '5 minutes',team_deadline=clock_timestamp()-interval '2 minutes',submission_deadline=clock_timestamp()-interval '1 minute' WHERE id=$1`, lateID); err != nil {
		t.Fatal(err)
	}
	lateReq := httptest.NewRequest(http.MethodPost, "http://events.test/api/v1/events/"+lateID+"/submissions", bytes.NewBufferString(`{"summary":"Late but received"}`))
	lateReq.AddCookie(&http.Cookie{Name: "peergit_session", Value: tokens[student]})
	lateReq.Header.Set("Content-Type", "application/json")
	lateReq.Header.Set("Origin", "http://events.test")
	lateReq.Header.Set("X-CSRF-Token", csrf[student])
	lateReq.Header.Set("Idempotency-Key", "event-submit-late")
	lateRes := httptest.NewRecorder()
	router.ServeHTTP(lateRes, lateReq)
	if lateRes.Code != http.StatusCreated || !bytes.Contains(lateRes.Body.Bytes(), []byte(`"on_time":false`)) {
		t.Fatalf("late receipt was not retained independently: %d %s", lateRes.Code, lateRes.Body.String())
	}
	var snapshotFK int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM pg_constraint WHERE conrelid='event_submissions'::regclass AND confrelid='repository_snapshots'::regclass`).Scan(&snapshotFK); err != nil || snapshotFK != 0 {
		t.Fatalf("event submission snapshot coupling=%d err=%v", snapshotFK, err)
	}
	export := do("manager", http.MethodGet, "/events/"+eventID+"/exports/participants.csv", nil)
	if export.Code != http.StatusOK || !bytes.Contains(export.Body.Bytes(), []byte("registration,team")) {
		t.Fatalf("organizer CSV export: %d %s", export.Code, export.Body.String())
	}
	if denied := do(student, http.MethodGet, "/events/"+eventID+"/exports/participants.csv", nil); denied.Code != http.StatusForbidden {
		t.Fatalf("participant accessed organizer export: %d", denied.Code)
	}
}

func actorForID(users map[string]string, id string) string {
	if users["one"] == id {
		return "one"
	}
	return "two"
}
