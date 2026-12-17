package collaboration

import (
	"context"
	"errors"
	"net/http"
	"net/netip"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"

	"peergit/internal/identity"
	"peergit/internal/platform/http/request"
)

var dnsLabel = regexp.MustCompile(`^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?$`)
var ipv4Number = regexp.MustCompile(`^(?:[0-9]+|0x[0-9a-f]*)$`)
var providerPath = regexp.MustCompile(`^/[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+/(issues|pull)/[1-9][0-9]{0,9}$`)
var localRanges = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"), netip.MustParsePrefix("100.64.0.0/10"),
	netip.MustParsePrefix("198.18.0.0/15"), netip.MustParsePrefix("240.0.0.0/4"),
	netip.MustParsePrefix("64:ff9b::/96"), netip.MustParsePrefix("2002::/16"), netip.MustParsePrefix("2001::/32"),
}

func publicHTTPS(raw string) bool {
	if len(raw) > 2048 || strings.ContainsAny(raw, "\\\r\n\t ") {
		return false
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil {
		return false
	}
	if port := u.Port(); port != "" {
		n, err := strconv.Atoi(port)
		if err != nil || n < 1 || n > 65535 {
			return false
		}
	}
	host := strings.ToLower(strings.TrimSuffix(u.Hostname(), "."))
	if addr, err := netip.ParseAddr(host); err == nil {
		addr = addr.Unmap()
		if addr.Zone() != "" || !addr.IsGlobalUnicast() || addr.IsPrivate() {
			return false
		}
		for _, prefix := range localRanges {
			if prefix.Contains(addr) {
				return false
			}
		}
		return true
	}
	labels := strings.Split(host, ".")
	last := labels[len(labels)-1]
	if len(host) > 253 || len(labels) < 2 || ipv4Number.MatchString(last) {
		return false
	}
	switch last {
	case "localhost", "local", "internal", "lan", "home", "invalid", "onion":
		return false
	}
	for _, label := range labels {
		if !dnsLabel.MatchString(label) {
			return false
		}
	}
	return true
}

func providerReference(ctx context.Context, tx pgx.Tx, s identity.Session, post, raw string) (string, error) {
	if raw == "" {
		return "", nil
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Host != "github.com" || u.User != nil || u.RawQuery != "" || u.Fragment != "" ||
		u.RawPath != "" || !providerPath.MatchString(u.Path) {
		return "", invalid()
	}
	var binding string
	err = tx.QueryRow(ctx, `SELECT cp.binding_id::text FROM project_discussions p
		JOIN campus_shared_repositories cp ON cp.id=p.testing_project_id AND cp.college_id=p.college_id
		WHERE p.id=$1 AND p.college_id=$2 AND campus_test_provider_link($2,$3,p.id,cp.binding_id,$4) IS NOT NULL`, post, s.CollegeID, s.UserID, raw).Scan(&binding)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", problem(http.StatusBadRequest, "test_reference_unavailable", "Use an issue or pull request from the attached repository you can access.")
	}
	return binding, err
}

func (h *Handler) submitFeedback(w http.ResponseWriter, r *http.Request) {
	s, ok := h.appPostSession(w, r)
	if !ok {
		return
	}
	in, err := request.Decode[struct {
		Outcome  string `json:"outcome"`
		Note     string `json:"note"`
		Provider string `json:"provider_url"`
	}](r)
	if err != nil {
		h.err.Handle(w, r, err)
		return
	}
	in.Note, in.Provider = strings.TrimSpace(in.Note), strings.TrimSpace(in.Provider)
	if (in.Outcome != "worked" && in.Outcome != "got_stuck" && in.Outcome != "suggestion") || len(in.Note) > 2000 || in.Outcome != "worked" && in.Note == "" {
		h.err.Handle(w, r, invalid())
		return
	}
	ctx, post := r.Context(), chi.URLParam(r, "post")
	h.writeAppPostContent(w, r, s, http.StatusCreated, func(tx pgx.Tx) (string, error) {
		p, err := lockedPost(ctx, tx, s, post)
		if err != nil {
			return "", err
		}
		if p.author == s.UserID {
			return "", problem(http.StatusForbidden, "test_author_cannot_submit", "Ask a classmate to try your app.")
		}
		if p.closed {
			return "", conflict()
		}
		binding, err := providerReference(ctx, tx, s, post, in.Provider)
		if err != nil {
			return "", err
		}
		var id string
		err = tx.QueryRow(ctx, `INSERT INTO project_comments(college_id,discussion_id,author_id,testing_outcome,body,provider_url,binding_id,testing_status,testing_round,testing_updated_at,created_at)
			VALUES($1,$2,$3,$4,$5,NULLIF($6,''),NULLIF($7,'')::uuid,'open',0,clock_timestamp(),clock_timestamp())
			ON CONFLICT(discussion_id,author_id) WHERE test_kind='feedback' DO NOTHING RETURNING id::text`,
			s.CollegeID, post, s.UserID, in.Outcome, in.Note, in.Provider, binding).Scan(&id)
		if errors.Is(err, pgx.ErrNoRows) {
			return "", problem(http.StatusConflict, "test_feedback_exists", "You already submitted feedback. Continue in your thread.")
		}
		if err != nil {
			return "", err
		}
		return id, emit(ctx, tx, s, "campus_test.feedback", id, post, id, "")
	})
}

type replyInput struct {
	ClientID string `json:"client_reply_id"`
	Version  int64  `json:"version"`
	Body     string `json:"body"`
	Provider string `json:"provider_url"`
	Verdict  string `json:"verdict"`
}

func (h *Handler) reply(action string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		s, ok := h.appPostSession(w, r)
		if !ok {
			return
		}
		in, err := request.Decode[replyInput](r)
		if err != nil {
			h.err.Handle(w, r, err)
			return
		}
		in.Body, in.Provider = strings.TrimSpace(in.Body), strings.TrimSpace(in.Provider)
		kind := action
		if action == "verdict" {
			kind = in.Verdict
		}
		if !uuid.MatchString(in.ClientID) || len(in.Body) > 2000 || len(in.Provider) > 2048 ||
			kind == "reply" && in.Body == "" || action == "verdict" && kind != "fixed" && kind != "still_stuck" ||
			action != "verdict" && in.Verdict != "" || action != "reply" && action != "request_retest" && in.Provider != "" {
			h.err.Handle(w, r, invalid())
			return
		}
		ctx, post, feedback := r.Context(), chi.URLParam(r, "post"), chi.URLParam(r, "feedback")
		h.writeAppPostContent(w, r, s, http.StatusCreated, func(tx pgx.Tx) (string, error) {
			p, err := lockedPost(ctx, tx, s, post)
			if err != nil {
				return "", err
			}
			var tester, status string
			var round int
			var version int64
			err = tx.QueryRow(ctx, `SELECT author_id::text,testing_status,testing_round,version FROM project_comments
				WHERE test_kind='feedback' AND id=$1 AND discussion_id=$2 AND college_id=$3 AND deleted_at IS NULL AND campus_test_visible($3,$4,$2,$1,NULL) FOR UPDATE`,
				feedback, post, s.CollegeID, s.UserID).Scan(&tester, &status, &round, &version)
			if errors.Is(err, pgx.ErrNoRows) {
				return "", unavailable()
			}
			if err != nil {
				return "", err
			}

			var id string
			var replayMatches bool
			err = tx.QueryRow(ctx, `SELECT id::text,testing_action=$1 AND body=$2 AND COALESCE(provider_url,'')=$3 FROM project_comments
				WHERE test_kind='reply' AND parent_comment_id=$4 AND discussion_id=$5 AND college_id=$6 AND author_id=$7 AND client_reply_id=$8
				AND campus_test_visible($6,$7,$5,$4,id)`, kind, in.Body, in.Provider, feedback, post, s.CollegeID, s.UserID, in.ClientID).Scan(&id, &replayMatches)
			if err == nil {
				if !replayMatches {
					return "", conflict()
				}
				return id, nil
			}
			if !errors.Is(err, pgx.ErrNoRows) {
				return "", err
			}
			if status == "closed" || version != in.Version {
				return "", conflict()
			}
			nextStatus := status
			switch kind {
			case "request_retest":
				if p.author != s.UserID {
					return "", unavailable()
				}
				if status != "open" {
					return "", conflict()
				}
				round++
				nextStatus = "awaiting_retest"
			case "fixed", "still_stuck":
				if tester != s.UserID {
					return "", unavailable()
				}
				if status != "awaiting_retest" {
					return "", conflict()
				}
				nextStatus = "open"
				if kind == "fixed" {
					nextStatus = "fixed"
				}
			case "close":
				if s.UserID != tester && s.UserID != p.author {
					return "", unavailable()
				}
				nextStatus = "closed"
			}
			binding, err := providerReference(ctx, tx, s, post, in.Provider)
			if err != nil {
				return "", err
			}
			err = tx.QueryRow(ctx, `INSERT INTO project_comments(college_id,discussion_id,parent_comment_id,author_id,client_reply_id,testing_action,body,testing_round,provider_url,binding_id,created_at)
				VALUES($1,$2,$3,$4,$5,$6,$7,$8,NULLIF($9,''),NULLIF($10,'')::uuid,clock_timestamp())
				ON CONFLICT(parent_comment_id,author_id,client_reply_id) WHERE test_kind='reply' DO NOTHING RETURNING id::text`, s.CollegeID, post, feedback, s.UserID, in.ClientID, kind, in.Body, round, in.Provider, binding).Scan(&id)
			if errors.Is(err, pgx.ErrNoRows) {
				return "", conflict()
			}
			if err != nil {
				return "", err
			}
			if _, err = tx.Exec(ctx, `UPDATE project_comments SET testing_status=$2,testing_round=$3,version=version+1,testing_updated_at=now()
				WHERE test_kind='feedback' AND id=$1 AND discussion_id=$4 AND college_id=$5`, feedback, nextStatus, round, post, s.CollegeID); err != nil {
				return "", err
			}
			return id, emit(ctx, tx, s, "campus_test."+kind, id, post, feedback, id)
		})
	}
}

func (h *Handler) reportAppPostContent(w http.ResponseWriter, r *http.Request) {
	s, ok := h.appPostSession(w, r)
	if !ok {
		return
	}
	in, err := request.Decode[struct {
		Feedback string `json:"feedback_id"`
		Reply    string `json:"reply_id"`
		Reason   string `json:"reason"`
	}](r)
	if err != nil {
		h.err.Handle(w, r, err)
		return
	}
	in.Reason = strings.TrimSpace(in.Reason)
	if len(in.Reason) < 5 || len(in.Reason) > 1000 || in.Feedback != "" && !uuid.MatchString(in.Feedback) ||
		in.Reply != "" && (!uuid.MatchString(in.Reply) || in.Feedback == "") {
		h.err.Handle(w, r, invalid())
		return
	}
	ctx, post := r.Context(), chi.URLParam(r, "post")
	h.writeAppPostContent(w, r, s, http.StatusCreated, func(tx pgx.Tx) (string, error) {
		if _, err := lockedPost(ctx, tx, s, post); err != nil {
			return "", err
		}
		discussion, comment, commentKind := post, "", ""
		if in.Feedback != "" {
			discussion, comment, commentKind = "", in.Feedback, "feedback"
		}
		if in.Reply != "" {
			comment, commentKind = in.Reply, "reply"
		}
		var id string
		err := tx.QueryRow(ctx, `INSERT INTO project_content_reports(college_id,discussion_id,comment_id,reporter_id,reason,details,test_comment_kind)
			SELECT $1,NULLIF($6,'')::uuid,NULLIF($7,'')::uuid,$5,'other',$8,NULLIF($9,'')
			WHERE campus_test_visible($1,$5,$2,NULLIF($3,'')::uuid,NULLIF($4,'')::uuid)
			ON CONFLICT DO NOTHING RETURNING id::text`, s.CollegeID, post, in.Feedback, in.Reply, s.UserID, discussion, comment, in.Reason, commentKind).Scan(&id)
		if errors.Is(err, pgx.ErrNoRows) {
			err = tx.QueryRow(ctx, `SELECT id::text FROM project_content_reports WHERE college_id=$1 AND project_id IS NULL AND reporter_id=$5
				AND (discussion_id=NULLIF($6,'')::uuid OR comment_id=NULLIF($7,'')::uuid)
				AND campus_test_visible($1,$5,$2,NULLIF($3,'')::uuid,NULLIF($4,'')::uuid)`,
				s.CollegeID, post, in.Feedback, in.Reply, s.UserID, discussion, comment).Scan(&id)
		}
		if errors.Is(err, pgx.ErrNoRows) {
			err = unavailable()
		}
		return id, err
	})
}
