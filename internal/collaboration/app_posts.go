package collaboration

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"

	"peergit/internal/identity"
	"peergit/internal/platform/errormanager"
	"peergit/internal/platform/http/cursor"
	"peergit/internal/platform/http/request"
	"peergit/internal/platform/http/response"
	"peergit/internal/platform/outbox"
)

func (h *Handler) registerAppPosts(r chi.Router) {
	r.Route("/app-posts", func(r chi.Router) {
		r.Use(h.auth.Middleware, h.auth.StudentOnly)
		r.Get("/", h.listAppPosts)
		r.Get("/projects", h.attachableProjects)
		r.With(h.auth.RequireCSRF).Post("/", h.createAppPost)
		r.Route("/{post}", func(r chi.Router) {
			r.Get("/", h.getAppPost)
			r.Get("/feedback", h.feedbackPage)
			r.Get("/feedback/{feedback}/replies", h.replyPage)
			r.Group(func(r chi.Router) {
				r.Use(h.auth.RequireCSRF)
				r.Patch("/project", h.changePost(false))
				r.Post("/close", h.changePost(true))
				r.Post("/feedback", h.submitFeedback)
				r.Post("/reports", h.reportAppPostContent)
				r.Post("/feedback/{feedback}/replies", h.reply("reply"))
				r.Post("/feedback/{feedback}/retest", h.reply("request_retest"))
				r.Post("/feedback/{feedback}/verdict", h.reply("verdict"))
				r.Post("/feedback/{feedback}/close", h.reply("close"))
			})
		})
	})
}

var uuid = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

func problem(status int, code, message string) error {
	return errormanager.New(status, code, message, nil)
}

func unavailable() error {
	return problem(http.StatusNotFound, "test_content_unavailable", "This campus testing content is unavailable.")
}

func conflict() error {
	return problem(http.StatusConflict, "test_content_changed", "This testing request changed. Refresh and try again.")
}

func invalid() error {
	return problem(http.StatusBadRequest, "test_input_invalid", "Check the testing form and try again.")
}

func (h *Handler) appPostSession(w http.ResponseWriter, r *http.Request) (identity.Session, bool) {
	w.Header().Set("Cache-Control", "private, no-store")
	s, ok := identity.CurrentSession(r.Context())
	if !ok {
		h.err.Handle(w, r, problem(http.StatusUnauthorized, "authentication_required", "Sign in to use campus testing."))
		return s, false
	}
	if s.CollegeID == "" || s.AccountType != "campus" || !s.TermsAccepted || !s.PrivacyAccepted {
		h.err.Handle(w, r, problem(http.StatusForbidden, "campus_access_required", "Campus verification and current consent are required."))
		return s, false
	}
	for _, key := range []string{"post", "feedback"} {
		if value := chi.URLParam(r, key); value != "" && !uuid.MatchString(value) {
			h.err.Handle(w, r, unavailable())
			return s, false
		}
	}
	return s, true
}

const postProjection = `jsonb_build_object('id',p.id,'title',p.title,'task',p.body,'demo_url',p.demo_url,
	'author',u.display_name,'is_author',p.author_id=$2,'closed',p.closed_at IS NOT NULL,'created_at',p.created_at,
	'version',p.version,'has_feedback',EXISTS(SELECT 1 FROM project_comments f WHERE f.test_kind='feedback' AND f.discussion_id=p.id AND f.author_id=$2),'project_id',cp.id,'project_title',cp.title,'has_attachment',p.testing_project_id IS NOT NULL AND p.author_id=$2)`

const postSource = ` FROM project_discussions p JOIN users u ON u.id=p.author_id AND u.college_id=p.college_id
	LEFT JOIN campus_shared_repositories cp ON cp.id=p.testing_project_id AND cp.college_id=p.college_id
	WHERE p.is_test_post AND p.college_id=$1 AND campus_test_visible($1,$2,p.id,NULL,NULL)`

func (h *Handler) listAppPosts(w http.ResponseWriter, r *http.Request) {
	s, ok := h.appPostSession(w, r)
	if !ok {
		return
	}
	project := r.URL.Query().Get("project_id")
	if project != "" && !uuid.MatchString(project) {
		h.err.Handle(w, r, invalid())
		return
	}
	h.appPostPage(w, r, s, "posts:"+project, `SELECT p.id::text,`+postProjection+postSource+`
		AND (NULLIF($4,'')::uuid IS NULL AND p.closed_at IS NULL OR cp.id=NULLIF($4,'')::uuid)
		AND (NULLIF($3,'')::uuid IS NULL OR p.id<NULLIF($3,'')::uuid) ORDER BY p.id DESC LIMIT 21`, project)
}

func (h *Handler) attachableProjects(w http.ResponseWriter, r *http.Request) {
	s, ok := h.appPostSession(w, r)
	if !ok {
		return
	}
	h.appPostPage(w, r, s, "eligible-projects", `SELECT p.id::text,jsonb_build_object('id',p.id,'title',p.title)
		FROM campus_shared_repositories p JOIN project_members m ON m.project_id=p.id AND m.college_id=p.college_id
		WHERE p.college_id=$1 AND m.user_id=$2 AND m.role IN ('owner','maintainer')
		AND (NULLIF($3,'')::uuid IS NULL OR p.id<NULLIF($3,'')::uuid) ORDER BY p.id DESC LIMIT 21`)
}

func (h *Handler) getAppPost(w http.ResponseWriter, r *http.Request) {
	s, ok := h.appPostSession(w, r)
	if !ok {
		return
	}
	var data json.RawMessage
	err := h.pool.QueryRow(r.Context(), `SELECT `+postProjection+postSource+` AND p.id=$3`, s.CollegeID, s.UserID, chi.URLParam(r, "post")).Scan(&data)
	if errors.Is(err, pgx.ErrNoRows) {
		err = unavailable()
	}
	if err != nil {
		h.err.Handle(w, r, err)
		return
	}
	_ = response.OK(w, data)
}

func (h *Handler) feedbackPage(w http.ResponseWriter, r *http.Request) {
	s, ok := h.appPostSession(w, r)
	if !ok {
		return
	}
	post := chi.URLParam(r, "post")
	thread := r.URL.Query().Get("thread")
	if thread != "" && !uuid.MatchString(thread) {
		h.err.Handle(w, r, invalid())
		return
	}
	if !h.canView(w, r, s, post, thread) {
		return
	}
	h.appPostPage(w, r, s, "feedback:"+post+":"+thread, `SELECT f.id::text,jsonb_build_object('id',f.id,'tester',u.display_name,
		'is_tester',f.author_id=$2,'outcome',f.testing_outcome,'note',f.body,'status',f.testing_status,'round',f.testing_round,
		'version',f.version,'created_at',f.created_at,
		'provider_url',campus_test_provider_link($1,$2,f.discussion_id,f.binding_id,f.provider_url))
		FROM project_comments f JOIN users u ON u.id=f.author_id AND u.college_id=f.college_id
		WHERE f.test_kind='feedback' AND f.college_id=$1 AND f.discussion_id=$4 AND campus_test_visible($1,$2,f.discussion_id,f.id,NULL)
		AND (NULLIF($5,'')::uuid IS NULL OR f.id=NULLIF($5,'')::uuid)
		AND (NULLIF($3,'')::uuid IS NULL OR f.id<NULLIF($3,'')::uuid) ORDER BY f.id DESC LIMIT 21`, post, thread)
}

func (h *Handler) replyPage(w http.ResponseWriter, r *http.Request) {
	s, ok := h.appPostSession(w, r)
	if !ok {
		return
	}
	post, feedback := chi.URLParam(r, "post"), chi.URLParam(r, "feedback")
	if !h.canView(w, r, s, post, feedback) {
		return
	}
	h.appPostPage(w, r, s, "replies:"+post+":"+feedback, `SELECT r.id::text,jsonb_build_object('id',r.id,'author',u.display_name,
		'is_author',r.author_id=$2,'kind',r.testing_action,'body',r.body,'round',r.testing_round,'created_at',r.created_at,
		'provider_url',campus_test_provider_link($1,$2,r.discussion_id,r.binding_id,r.provider_url))
		FROM project_comments r JOIN users u ON u.id=r.author_id AND u.college_id=r.college_id
		WHERE r.test_kind='reply' AND r.college_id=$1 AND r.discussion_id=$4 AND r.parent_comment_id=$5 AND campus_test_visible($1,$2,r.discussion_id,r.parent_comment_id,r.id)
		AND (NULLIF($3,'')::uuid IS NULL OR r.id>NULLIF($3,'')::uuid) ORDER BY r.id LIMIT 21`, post, feedback)
}

func (h *Handler) canView(w http.ResponseWriter, r *http.Request, s identity.Session, post, feedback string) bool {
	var visible bool
	err := h.pool.QueryRow(r.Context(), `SELECT campus_test_visible($1,$2,$3,NULLIF($4,'')::uuid,NULL)`, s.CollegeID, s.UserID, post, feedback).Scan(&visible)
	if err == nil && !visible {
		err = unavailable()
	}
	if err != nil {
		h.err.Handle(w, r, err)
		return false
	}
	return true
}

func (h *Handler) appPostPage(w http.ResponseWriter, r *http.Request, s identity.Session, scope, sql string, params ...any) {
	prefix := s.CollegeID + ":" + s.UserID + ":" + scope + ":"
	var after string
	if token := r.URL.Query().Get("cursor"); token != "" {
		raw, err := cursor.Decode(h.cursorKey, token)
		var match bool
		after, match = strings.CutPrefix(string(raw), prefix)
		if err != nil || !match || !uuid.MatchString(after) {
			h.err.Handle(w, r, invalid())
			return
		}
	}
	rows, err := h.pool.Query(r.Context(), sql, append([]any{s.CollegeID, s.UserID, after}, params...)...)
	if err != nil {
		h.err.Handle(w, r, err)
		return
	}
	defer rows.Close()
	items := make([]json.RawMessage, 0, 20)
	var last, next string
	for rows.Next() {
		var id string
		var item json.RawMessage
		if err = rows.Scan(&id, &item); err != nil {
			h.err.Handle(w, r, err)
			return
		}
		if len(items) == 20 {
			next, err = cursor.Encode(h.cursorKey, []byte(prefix+last))
			if err != nil {
				h.err.Handle(w, r, err)
				return
			}
			break
		}
		items = append(items, item)
		last = id
	}
	if err = rows.Err(); err != nil {
		h.err.Handle(w, r, err)
		return
	}
	_ = response.OK(w, map[string]any{"items": items, "next_cursor": next})
}

type postState struct {
	author  string
	closed  bool
	version int64
}

func lockedPost(ctx context.Context, tx pgx.Tx, s identity.Session, id string) (postState, error) {
	var p postState
	err := tx.QueryRow(ctx, `SELECT author_id::text,closed_at IS NOT NULL,version FROM project_discussions
		WHERE is_test_post AND id=$1 AND college_id=$2 AND hidden_at IS NULL AND campus_test_visible($2,$3,id,NULL,NULL) FOR UPDATE`, id, s.CollegeID, s.UserID).Scan(&p.author, &p.closed, &p.version)
	if errors.Is(err, pgx.ErrNoRows) {
		err = unavailable()
	}
	return p, err
}

func (h *Handler) writeAppPostContent(w http.ResponseWriter, r *http.Request, s identity.Session, status int, fn func(pgx.Tx) (string, error)) {
	ctx := r.Context()
	tx, err := h.pool.Begin(ctx)
	if err != nil {
		h.err.Handle(w, r, err)
		return
	}
	defer tx.Rollback(ctx)
	var allowed bool
	err = tx.QueryRow(ctx, `SELECT campus_test_student($1,$2) FROM users WHERE id=$2 AND college_id=$1 AND status='active' FOR SHARE`, s.CollegeID, s.UserID).Scan(&allowed)
	if errors.Is(err, pgx.ErrNoRows) || err == nil && !allowed {
		err = unavailable()
	}
	var id string
	if err == nil {
		id, err = fn(tx)
	}
	if err == nil {
		err = tx.Commit(ctx)
	}
	if err != nil {
		h.err.Handle(w, r, err)
		return
	}
	_ = response.JSON(w, status, map[string]string{"id": id})
}

func attach(ctx context.Context, tx pgx.Tx, s identity.Session, id string) error {
	if id == "" {
		return nil
	}
	if !uuid.MatchString(id) {
		return invalid()
	}
	var allowed bool
	err := tx.QueryRow(ctx, `SELECT true FROM campus_shared_repositories p JOIN project_members m ON m.project_id=p.id AND m.college_id=p.college_id
		WHERE p.id=$1 AND p.college_id=$2 AND m.user_id=$3 AND m.role IN ('owner','maintainer') FOR SHARE OF m`, id, s.CollegeID, s.UserID).Scan(&allowed)
	if errors.Is(err, pgx.ErrNoRows) {
		return unavailable()
	}
	return err
}

func (h *Handler) createAppPost(w http.ResponseWriter, r *http.Request) {
	s, ok := h.appPostSession(w, r)
	if !ok {
		return
	}
	in, err := request.Decode[struct {
		Title   string `json:"title"`
		URL     string `json:"demo_url"`
		Task    string `json:"task"`
		Project string `json:"project_id"`
	}](r)
	if err != nil {
		h.err.Handle(w, r, err)
		return
	}
	in.Title, in.URL, in.Task = strings.TrimSpace(in.Title), strings.TrimSpace(in.URL), strings.TrimSpace(in.Task)
	if len(in.Title) < 3 || len(in.Title) > 120 || len(in.Task) < 3 || len(in.Task) > 2000 || !publicHTTPS(in.URL) {
		h.err.Handle(w, r, problem(http.StatusBadRequest, "test_post_invalid", "Enter a title, a public HTTPS demo URL and one task."))
		return
	}
	h.writeAppPostContent(w, r, s, http.StatusCreated, func(tx pgx.Tx) (string, error) {
		if err := attach(r.Context(), tx, s, in.Project); err != nil {
			return "", err
		}
		var id string
		err := tx.QueryRow(r.Context(), `INSERT INTO project_discussions(college_id,author_id,testing_project_id,title,demo_url,body,created_at,updated_at)
			VALUES($1,$2,NULLIF($3,'')::uuid,$4,$5,$6,clock_timestamp(),clock_timestamp()) RETURNING id::text`, s.CollegeID, s.UserID, in.Project, in.Title, in.URL, in.Task).Scan(&id)
		return id, err
	})
}

func (h *Handler) changePost(closePost bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		s, ok := h.appPostSession(w, r)
		if !ok {
			return
		}
		in, err := request.Decode[struct {
			Project string `json:"project_id"`
			Version int64  `json:"version"`
		}](r)
		if err != nil {
			h.err.Handle(w, r, err)
			return
		}
		ctx, post := r.Context(), chi.URLParam(r, "post")
		h.writeAppPostContent(w, r, s, http.StatusOK, func(tx pgx.Tx) (string, error) {
			p, err := lockedPost(ctx, tx, s, post)
			if err != nil {
				return "", err
			}
			if p.author != s.UserID {
				return "", unavailable()
			}
			if p.version != in.Version || closePost && p.closed {
				return "", conflict()
			}
			if closePost {
				_, err = tx.Exec(ctx, `UPDATE project_discussions SET closed_at=now(),updated_at=now(),version=version+1 WHERE is_test_post AND id=$1 AND college_id=$2`, post, s.CollegeID)
			} else {
				if err = attach(ctx, tx, s, in.Project); err != nil {
					return "", err
				}
				_, err = tx.Exec(ctx, `UPDATE project_discussions SET testing_project_id=NULLIF($3,'')::uuid,updated_at=now(),version=version+1 WHERE is_test_post AND id=$1 AND college_id=$2`, post, s.CollegeID, in.Project)
			}
			return post, err
		})
	}
}

func emit(ctx context.Context, tx pgx.Tx, s identity.Session, kind, id, post, feedback, reply string) error {
	body, err := json.Marshal(map[string]string{"actor_id": s.UserID, "test_post_id": post, "test_feedback_id": feedback, "test_reply_id": reply})
	if err != nil {
		return err
	}
	return outbox.Append(ctx, tx, outbox.Event{TenantID: s.CollegeID, AggregateType: "campus_test", AggregateID: id, EventType: kind, Version: 1, Payload: body}, []string{"project.activity"})
}
