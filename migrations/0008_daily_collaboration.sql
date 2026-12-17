CREATE TABLE project_updates (
    id uuid PRIMARY KEY DEFAULT uuidv7(),
    college_id uuid NOT NULL,
    project_id uuid NOT NULL,
    author_id uuid NOT NULL,
    body text NOT NULL CHECK (length(btrim(body)) BETWEEN 1 AND 5000),
    audience text NOT NULL DEFAULT 'members' CHECK (audience IN ('members','campus')),
    version integer NOT NULL DEFAULT 1 CHECK (version > 0),
    edited_at timestamptz,
    deleted_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (id, project_id, college_id),
    FOREIGN KEY (project_id, college_id) REFERENCES projects(id, college_id) ON DELETE CASCADE,
    FOREIGN KEY (author_id, college_id) REFERENCES users(id, college_id) ON DELETE CASCADE
);
CREATE INDEX project_updates_project_time_idx ON project_updates(college_id, project_id, created_at DESC, id DESC)
    WHERE deleted_at IS NULL;

-- project_id scopes ordinary collaboration. A demo may independently link to a shared project.
CREATE TABLE project_discussions (
    id uuid PRIMARY KEY DEFAULT uuidv7(),
    college_id uuid NOT NULL,
    project_id uuid,
    author_id uuid NOT NULL,
    title text NOT NULL CHECK (length(btrim(title)) BETWEEN 3 AND 160),
    body text NOT NULL CHECK (length(btrim(body)) BETWEEN 1 AND 5000),
    status text NOT NULL DEFAULT 'open' CHECK (status IN ('open','locked','hidden')),
    version integer NOT NULL DEFAULT 1 CHECK (version > 0),
    edited_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    is_test_post boolean GENERATED ALWAYS AS (project_id IS NULL) STORED,
    testing_project_id uuid,
    demo_url text,
    closed_at timestamptz,
    hidden_at timestamptz,
    UNIQUE (id, project_id, college_id),
    FOREIGN KEY (project_id, college_id) REFERENCES projects(id, college_id) ON DELETE CASCADE,
    FOREIGN KEY (author_id, college_id) REFERENCES users(id, college_id) ON DELETE CASCADE,
    UNIQUE (id,college_id,is_test_post),
    FOREIGN KEY (testing_project_id,college_id) REFERENCES projects(id,college_id) ON DELETE SET NULL (testing_project_id),
    CHECK (CASE WHEN is_test_post THEN
        (length(btrim(title)) BETWEEN 3 AND 120 AND length(demo_url) BETWEEN 1 AND 2048
            AND length(btrim(body)) BETWEEN 3 AND 2000) IS TRUE
        ELSE num_nonnulls(testing_project_id,demo_url,closed_at,hidden_at)=0 END)
);
CREATE INDEX project_discussions_demo_open_idx ON project_discussions(college_id,id DESC)
WHERE is_test_post AND closed_at IS NULL AND hidden_at IS NULL;
CREATE INDEX project_discussions_demo_project_idx ON project_discussions(college_id,testing_project_id,id DESC)
WHERE is_test_post AND testing_project_id IS NOT NULL;
CREATE INDEX project_discussions_project_time_idx ON project_discussions(college_id, project_id, created_at DESC, id DESC)
    WHERE status <> 'hidden';

CREATE TABLE project_milestones (
    id uuid PRIMARY KEY DEFAULT uuidv7(),
    college_id uuid NOT NULL,
    project_id uuid NOT NULL,
    created_by uuid NOT NULL,
    title text NOT NULL CHECK (length(btrim(title)) BETWEEN 3 AND 160),
    description text NOT NULL DEFAULT '' CHECK (length(description) <= 3000),
    due_at timestamptz,
    status text NOT NULL DEFAULT 'open' CHECK (status IN ('open','completed','cancelled')),
    version integer NOT NULL DEFAULT 1 CHECK (version > 0),
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (id, project_id, college_id),
    FOREIGN KEY (project_id, college_id) REFERENCES projects(id, college_id) ON DELETE CASCADE,
    FOREIGN KEY (created_by, college_id) REFERENCES users(id, college_id) ON DELETE CASCADE
);
CREATE INDEX project_milestones_project_due_idx ON project_milestones(college_id, project_id, due_at, id);

CREATE TABLE project_tasks (
    id uuid PRIMARY KEY DEFAULT uuidv7(),
    college_id uuid NOT NULL,
    project_id uuid NOT NULL,
    milestone_id uuid,
    created_by uuid NOT NULL,
    title text NOT NULL CHECK (length(btrim(title)) BETWEEN 3 AND 180),
    description text NOT NULL DEFAULT '' CHECK (length(description) <= 5000),
    status text NOT NULL DEFAULT 'todo' CHECK (status IN ('todo','in_progress','blocked','done')),
    priority text NOT NULL DEFAULT 'normal' CHECK (priority IN ('low','normal','high')),
    position integer NOT NULL DEFAULT 0 CHECK (position >= 0),
    due_at timestamptz,
    version integer NOT NULL DEFAULT 1 CHECK (version > 0),
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (id, project_id, college_id),
    FOREIGN KEY (project_id, college_id) REFERENCES projects(id, college_id) ON DELETE CASCADE,
    FOREIGN KEY (milestone_id, project_id, college_id) REFERENCES project_milestones(id, project_id, college_id) ON DELETE SET NULL (milestone_id),
    FOREIGN KEY (created_by, college_id) REFERENCES users(id, college_id) ON DELETE CASCADE
);
CREATE INDEX project_tasks_board_idx ON project_tasks(college_id, project_id, status, position, created_at, id);

CREATE TABLE project_task_assignees (
    college_id uuid NOT NULL,
    project_id uuid NOT NULL,
    task_id uuid NOT NULL,
    user_id uuid NOT NULL,
    assigned_by uuid NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (task_id, user_id),
    FOREIGN KEY (task_id, project_id, college_id) REFERENCES project_tasks(id, project_id, college_id) ON DELETE CASCADE,
    FOREIGN KEY (user_id, college_id) REFERENCES users(id, college_id) ON DELETE CASCADE,
    FOREIGN KEY (assigned_by, college_id) REFERENCES users(id, college_id) ON DELETE CASCADE
);
CREATE INDEX project_task_assignees_user_idx ON project_task_assignees(college_id, user_id, task_id);

CREATE TABLE project_task_events (
    id uuid PRIMARY KEY DEFAULT uuidv7(),
    college_id uuid NOT NULL,
    project_id uuid NOT NULL,
    task_id uuid NOT NULL,
    actor_id uuid NOT NULL,
    version integer NOT NULL CHECK (version > 0),
    event_type text NOT NULL CHECK (event_type IN ('created','updated','status_changed','assignees_changed','milestone_changed')),
    details jsonb NOT NULL DEFAULT '{}'::jsonb CHECK (jsonb_typeof(details) = 'object' AND octet_length(details::text) <= 8192),
    created_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (task_id, version),
    FOREIGN KEY (task_id, project_id, college_id) REFERENCES project_tasks(id, project_id, college_id) ON DELETE CASCADE,
    FOREIGN KEY (actor_id, college_id) REFERENCES users(id, college_id) ON DELETE CASCADE
);
CREATE INDEX project_task_events_task_time_idx ON project_task_events(college_id, project_id, task_id, created_at DESC, id DESC);

CREATE TABLE project_comments (
    id uuid PRIMARY KEY DEFAULT uuidv7(),
    college_id uuid NOT NULL,
    project_id uuid,
    update_id uuid,
    discussion_id uuid,
    task_id uuid,
    parent_comment_id uuid,
    author_id uuid NOT NULL,
    body text NOT NULL,
    version integer NOT NULL DEFAULT 1 CHECK (version > 0),
    edited_at timestamptz,
    deleted_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT now(),
    test_discussion boolean GENERATED ALWAYS AS (CASE WHEN project_id IS NULL THEN true END) STORED,
    test_kind text GENERATED ALWAYS AS (
        CASE WHEN project_id IS NULL THEN CASE WHEN parent_comment_id IS NULL THEN 'feedback' ELSE 'reply' END END) STORED,
    test_parent_kind text GENERATED ALWAYS AS (
        CASE WHEN project_id IS NULL AND parent_comment_id IS NOT NULL THEN 'feedback' END) STORED,
    testing_outcome text,
    testing_status text,
    testing_action text,
    testing_round integer,
    testing_updated_at timestamptz,
    client_reply_id uuid,
    provider_url text,
    binding_id uuid,
    UNIQUE (id, project_id, college_id),
    CHECK (num_nonnulls(update_id, discussion_id, task_id) = 1),
    FOREIGN KEY (project_id, college_id) REFERENCES projects(id, college_id) ON DELETE CASCADE,
    FOREIGN KEY (update_id, project_id, college_id) REFERENCES project_updates(id, project_id, college_id) ON DELETE CASCADE,
    FOREIGN KEY (discussion_id, project_id, college_id) REFERENCES project_discussions(id, project_id, college_id) ON DELETE CASCADE,
    FOREIGN KEY (task_id, project_id, college_id) REFERENCES project_tasks(id, project_id, college_id) ON DELETE CASCADE,
    FOREIGN KEY (parent_comment_id, project_id, college_id) REFERENCES project_comments(id, project_id, college_id) ON DELETE CASCADE,
    FOREIGN KEY (author_id, college_id) REFERENCES users(id, college_id) ON DELETE CASCADE,
    UNIQUE (id,college_id,test_kind),
    UNIQUE (id,discussion_id,college_id,test_kind),
    UNIQUE (id,parent_comment_id,discussion_id,college_id,test_kind),
    FOREIGN KEY (discussion_id,college_id,test_discussion) REFERENCES project_discussions(id,college_id,is_test_post) ON DELETE CASCADE,
    FOREIGN KEY (parent_comment_id,discussion_id,college_id,test_parent_kind)
        REFERENCES project_comments(id,discussion_id,college_id,test_kind) ON DELETE CASCADE,
    FOREIGN KEY (binding_id,college_id) REFERENCES repository_bindings(id,college_id) ON DELETE SET NULL (binding_id),
    CHECK (CASE WHEN project_id IS NOT NULL THEN
        length(btrim(body)) BETWEEN 1 AND 2000 AND
            num_nonnulls(testing_outcome,testing_status,testing_action,testing_round,testing_updated_at,client_reply_id,provider_url,binding_id)=0
        ELSE (discussion_id IS NOT NULL AND length(body)<=2000 AND testing_round>=0 AND
            CASE test_kind WHEN 'feedback' THEN testing_outcome IN ('worked','got_stuck','suggestion')
                AND (testing_outcome='worked' OR length(btrim(body))>0)
                AND testing_status IN ('open','awaiting_retest','fixed','closed') AND testing_updated_at IS NOT NULL
                AND testing_action IS NULL AND client_reply_id IS NULL
            ELSE testing_action IN ('reply','request_retest','fixed','still_stuck','close')
                AND (testing_action<>'reply' OR length(btrim(body))>0)
                AND (testing_action NOT IN ('request_retest','fixed','still_stuck') OR testing_round>0)
                AND client_reply_id IS NOT NULL AND num_nonnulls(testing_outcome,testing_status,testing_updated_at)=0
            END) IS TRUE END)
);
CREATE UNIQUE INDEX project_comments_feedback_one_per_tester ON project_comments(discussion_id,author_id) WHERE test_kind='feedback';
CREATE INDEX project_comments_feedback_page_idx ON project_comments(discussion_id,id DESC) WHERE test_kind='feedback';
CREATE UNIQUE INDEX project_comments_reply_client_idx ON project_comments(parent_comment_id,author_id,client_reply_id) WHERE test_kind='reply';
CREATE INDEX project_comments_replies_page_idx ON project_comments(parent_comment_id,id) WHERE test_kind='reply';
CREATE UNIQUE INDEX project_comments_one_request ON project_comments(parent_comment_id,testing_round) WHERE testing_action='request_retest';
CREATE UNIQUE INDEX project_comments_one_verdict ON project_comments(parent_comment_id,testing_round) WHERE testing_action IN ('fixed','still_stuck');
CREATE INDEX project_comments_update_idx ON project_comments(college_id, update_id, created_at, id) WHERE deleted_at IS NULL;
CREATE INDEX project_comments_discussion_idx ON project_comments(college_id, discussion_id, created_at, id) WHERE deleted_at IS NULL;
CREATE INDEX project_comments_task_idx ON project_comments(college_id, task_id, created_at, id) WHERE deleted_at IS NULL;

CREATE TABLE project_reactions (
    id uuid PRIMARY KEY DEFAULT uuidv7(),
    college_id uuid NOT NULL,
    project_id uuid NOT NULL,
    update_id uuid,
    comment_id uuid,
    discussion_id uuid,
    user_id uuid NOT NULL,
    reaction text NOT NULL CHECK (reaction IN ('like','celebrate','insightful','support')),
    version integer NOT NULL DEFAULT 1 CHECK (version > 0),
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CHECK (num_nonnulls(update_id, comment_id, discussion_id) = 1),
    FOREIGN KEY (project_id, college_id) REFERENCES projects(id, college_id) ON DELETE CASCADE,
    FOREIGN KEY (update_id, project_id, college_id) REFERENCES project_updates(id, project_id, college_id) ON DELETE CASCADE,
    FOREIGN KEY (comment_id, project_id, college_id) REFERENCES project_comments(id, project_id, college_id) ON DELETE CASCADE,
    FOREIGN KEY (discussion_id, project_id, college_id) REFERENCES project_discussions(id, project_id, college_id) ON DELETE CASCADE,
    FOREIGN KEY (user_id, college_id) REFERENCES users(id, college_id) ON DELETE CASCADE
);
CREATE UNIQUE INDEX project_reactions_update_user_uidx ON project_reactions(update_id, user_id) WHERE update_id IS NOT NULL;
CREATE UNIQUE INDEX project_reactions_comment_user_uidx ON project_reactions(comment_id, user_id) WHERE comment_id IS NOT NULL;
CREATE UNIQUE INDEX project_reactions_discussion_user_uidx ON project_reactions(discussion_id, user_id) WHERE discussion_id IS NOT NULL;

CREATE TABLE project_follows (
    id uuid PRIMARY KEY DEFAULT uuidv7(),
    college_id uuid NOT NULL,
    project_id uuid NOT NULL,
    user_id uuid NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (project_id, user_id),
    FOREIGN KEY (project_id, college_id) REFERENCES projects(id, college_id) ON DELETE CASCADE,
    FOREIGN KEY (user_id, college_id) REFERENCES users(id, college_id) ON DELETE CASCADE
);
CREATE INDEX project_follows_user_time_idx ON project_follows(college_id, user_id, created_at DESC, id DESC);

CREATE TABLE project_bookmarks (
    id uuid PRIMARY KEY DEFAULT uuidv7(),
    college_id uuid NOT NULL,
    project_id uuid NOT NULL,
    user_id uuid NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (project_id, user_id),
    FOREIGN KEY (project_id, college_id) REFERENCES projects(id, college_id) ON DELETE CASCADE,
    FOREIGN KEY (user_id, college_id) REFERENCES users(id, college_id) ON DELETE CASCADE
);
CREATE INDEX project_bookmarks_user_time_idx ON project_bookmarks(college_id, user_id, created_at DESC, id DESC);

CREATE TABLE project_content_reports (
    id uuid PRIMARY KEY DEFAULT uuidv7(),
    college_id uuid NOT NULL,
    project_id uuid,
    update_id uuid,
    comment_id uuid,
    discussion_id uuid,
    task_id uuid,
    reporter_id uuid NOT NULL,
    reason text NOT NULL CHECK (reason IN ('spam','harassment','unsafe','other')),
    details text NOT NULL DEFAULT '' CHECK (length(details) <= 1000),
    created_at timestamptz NOT NULL DEFAULT now(),
    test_discussion boolean GENERATED ALWAYS AS (CASE WHEN project_id IS NULL THEN true END) STORED,
    test_comment_kind text,
    CHECK (num_nonnulls(update_id, comment_id, discussion_id, task_id) = 1),
    FOREIGN KEY (project_id, college_id) REFERENCES projects(id, college_id) ON DELETE CASCADE,
    FOREIGN KEY (update_id, project_id, college_id) REFERENCES project_updates(id, project_id, college_id) ON DELETE CASCADE,
    FOREIGN KEY (comment_id, project_id, college_id) REFERENCES project_comments(id, project_id, college_id) ON DELETE CASCADE,
    FOREIGN KEY (discussion_id, project_id, college_id) REFERENCES project_discussions(id, project_id, college_id) ON DELETE CASCADE,
    FOREIGN KEY (task_id, project_id, college_id) REFERENCES project_tasks(id, project_id, college_id) ON DELETE CASCADE,
    FOREIGN KEY (reporter_id, college_id) REFERENCES users(id, college_id) ON DELETE CASCADE,
    FOREIGN KEY (discussion_id,college_id,test_discussion) REFERENCES project_discussions(id,college_id,is_test_post) ON DELETE CASCADE,
    FOREIGN KEY (comment_id,college_id,test_comment_kind) REFERENCES project_comments(id,college_id,test_kind) ON DELETE CASCADE,
    CHECK (CASE WHEN project_id IS NULL THEN reason='other' AND length(btrim(details)) BETWEEN 5 AND 1000
        AND (discussion_id IS NOT NULL AND test_comment_kind IS NULL OR
            comment_id IS NOT NULL AND (test_comment_kind IN ('feedback','reply')) IS TRUE)
        ELSE test_comment_kind IS NULL END)
);
CREATE UNIQUE INDEX project_content_reports_update_user_uidx ON project_content_reports(update_id, reporter_id) WHERE update_id IS NOT NULL;
CREATE UNIQUE INDEX project_content_reports_comment_user_uidx ON project_content_reports(comment_id, reporter_id) WHERE comment_id IS NOT NULL;
CREATE UNIQUE INDEX project_content_reports_discussion_user_uidx ON project_content_reports(discussion_id, reporter_id) WHERE discussion_id IS NOT NULL;
CREATE UNIQUE INDEX project_content_reports_task_user_uidx ON project_content_reports(task_id, reporter_id) WHERE task_id IS NOT NULL;
CREATE INDEX project_content_reports_queue_idx ON project_content_reports(college_id, created_at DESC, id DESC);
