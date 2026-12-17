CREATE TABLE moderation_cases (
    id uuid PRIMARY KEY DEFAULT uuidv7(),
    college_id uuid NOT NULL REFERENCES colleges(id) ON DELETE CASCADE,
    source_type text NOT NULL CHECK (source_type IN ('project','message','mentorship','campus_test')),
    source_report_id uuid NOT NULL,
    subject_user_id uuid,
    assigned_to uuid,
    state text NOT NULL DEFAULT 'open' CHECK (state IN ('open','reviewing','actioned','dismissed')),
    decision text CHECK (decision IN ('hide_content','restrict_user','no_action')),
    decision_reason text NOT NULL DEFAULT '' CHECK (length(decision_reason) <= 1000),
    hidden_at timestamptz,
    previous_target_state text CHECK (previous_target_state IS NULL OR previous_target_state IN ('visible','open','locked')),
    decided_by uuid,
    decided_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (college_id, source_type, source_report_id),
    UNIQUE (id, college_id),
    FOREIGN KEY (subject_user_id, college_id) REFERENCES users(id, college_id) ON DELETE RESTRICT,
    FOREIGN KEY (assigned_to, college_id) REFERENCES users(id, college_id) ON DELETE RESTRICT,
    FOREIGN KEY (decided_by, college_id) REFERENCES users(id, college_id) ON DELETE RESTRICT,
    CHECK ((state IN ('actioned','dismissed')) = (decided_at IS NOT NULL)),
    CHECK ((decision IS NULL) = (decided_at IS NULL))
);
CREATE INDEX moderation_cases_queue_idx ON moderation_cases(college_id, state, created_at, id);

CREATE TABLE moderation_case_events (
    id uuid PRIMARY KEY DEFAULT uuidv7(),
    case_id uuid NOT NULL,
    college_id uuid NOT NULL,
    actor_id uuid NOT NULL,
    action text NOT NULL CHECK (action IN ('assigned','reviewing','hide_content','restrict_user','no_action','appeal_submitted','appeal_decided')),
    reason text NOT NULL CHECK (length(reason) BETWEEN 1 AND 1000),
    created_at timestamptz NOT NULL DEFAULT now(),
    FOREIGN KEY (case_id, college_id) REFERENCES moderation_cases(id, college_id) ON DELETE CASCADE,
    FOREIGN KEY (actor_id, college_id) REFERENCES users(id, college_id) ON DELETE RESTRICT
);
CREATE INDEX moderation_case_events_timeline_idx ON moderation_case_events(college_id, case_id, created_at, id);

CREATE TABLE moderation_appeals (
    id uuid PRIMARY KEY DEFAULT uuidv7(),
    case_id uuid NOT NULL,
    college_id uuid NOT NULL,
    appellant_id uuid NOT NULL,
    reason text NOT NULL CHECK (length(reason) BETWEEN 1 AND 2000),
    state text NOT NULL DEFAULT 'pending' CHECK (state IN ('pending','upheld','reversed')),
    reviewer_id uuid,
    review_reason text NOT NULL DEFAULT '' CHECK (length(review_reason) <= 1000),
    created_at timestamptz NOT NULL DEFAULT now(),
    reviewed_at timestamptz,
    UNIQUE(case_id, appellant_id),
    FOREIGN KEY (case_id, college_id) REFERENCES moderation_cases(id, college_id) ON DELETE CASCADE,
    FOREIGN KEY (appellant_id, college_id) REFERENCES users(id, college_id) ON DELETE RESTRICT,
    FOREIGN KEY (reviewer_id, college_id) REFERENCES users(id, college_id) ON DELETE RESTRICT,
    CHECK ((state = 'pending') = (reviewed_at IS NULL))
);
CREATE INDEX moderation_appeals_queue_idx ON moderation_appeals(college_id, state, created_at, id);

CREATE TABLE support_access_grants (
    id uuid PRIMARY KEY DEFAULT uuidv7(),
    college_id uuid NOT NULL REFERENCES colleges(id) ON DELETE CASCADE,
    requested_by uuid NOT NULL,
    approved_by uuid,
    resource_type text NOT NULL CHECK (resource_type IN ('case','export','incident','account')),
    resource_id uuid NOT NULL,
    reason text NOT NULL CHECK (length(reason) BETWEEN 1 AND 1000),
    state text NOT NULL DEFAULT 'pending' CHECK (state IN ('pending','active','denied','revoked','expired')),
    review_reason text NOT NULL DEFAULT '' CHECK (length(review_reason) <= 1000),
    expires_at timestamptz,
    reviewed_at timestamptz,
    revoked_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT now(),
    FOREIGN KEY (requested_by, college_id) REFERENCES users(id, college_id) ON DELETE RESTRICT,
    FOREIGN KEY (approved_by, college_id) REFERENCES users(id, college_id) ON DELETE RESTRICT,
    CHECK ((state IN ('active','denied','revoked','expired')) = (reviewed_at IS NOT NULL)),
    CHECK ((state IN ('active','expired')) = (expires_at IS NOT NULL))
);
CREATE INDEX support_access_grants_active_idx ON support_access_grants(college_id, requested_by, expires_at) WHERE state='active';

CREATE TABLE campus_incidents (
    id uuid PRIMARY KEY DEFAULT uuidv7(),
    college_id uuid NOT NULL REFERENCES colleges(id) ON DELETE CASCADE,
    created_by uuid NOT NULL,
    title text NOT NULL CHECK (length(btrim(title)) BETWEEN 3 AND 160),
    summary text NOT NULL CHECK (length(btrim(summary)) BETWEEN 3 AND 2000),
    severity text NOT NULL CHECK (severity IN ('low','moderate','high','critical')),
    state text NOT NULL DEFAULT 'open' CHECK (state IN ('open','mitigating','resolved')),
    resolved_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    FOREIGN KEY (created_by, college_id) REFERENCES users(id, college_id) ON DELETE RESTRICT,
    UNIQUE (id, college_id),
    CHECK ((state = 'resolved') = (resolved_at IS NOT NULL))
);
CREATE INDEX campus_incidents_list_idx ON campus_incidents(college_id, state, created_at DESC, id DESC);

CREATE TABLE campus_incident_events (
    id uuid PRIMARY KEY DEFAULT uuidv7(),
    incident_id uuid NOT NULL,
    college_id uuid NOT NULL,
    actor_id uuid NOT NULL,
    state text NOT NULL CHECK (state IN ('open','mitigating','resolved')),
    reason text NOT NULL CHECK (length(btrim(reason)) BETWEEN 3 AND 1000),
    created_at timestamptz NOT NULL DEFAULT now(),
    FOREIGN KEY (incident_id, college_id) REFERENCES campus_incidents(id, college_id) ON DELETE CASCADE,
    FOREIGN KEY (actor_id, college_id) REFERENCES users(id, college_id) ON DELETE RESTRICT
);
CREATE INDEX campus_incident_events_timeline_idx ON campus_incident_events(college_id, incident_id, created_at, id);

CREATE TABLE privacy_requests (
    id uuid PRIMARY KEY DEFAULT uuidv7(),
    college_id uuid,
    user_id uuid NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
    request_type text NOT NULL CHECK (request_type IN ('export','deletion')),
    state text NOT NULL DEFAULT 'pending' CHECK (state IN ('pending','approved','processing','completed','rejected','expired')),
    reason text NOT NULL DEFAULT '' CHECK (length(reason) <= 1000),
    reviewed_by uuid REFERENCES users(id) ON DELETE SET NULL,
    review_reason text NOT NULL DEFAULT '' CHECK (length(review_reason) <= 1000),
    object_key text,
    object_sha256 text CHECK (object_sha256 IS NULL OR object_sha256 ~ '^[0-9a-f]{64}$'),
    download_expires_at timestamptz,
    export_data jsonb,
    execution_started_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (id, user_id),
    CHECK (request_type <> 'export' OR state <> 'completed' OR (export_data IS NOT NULL AND download_expires_at IS NOT NULL)),
    CHECK (request_type <> 'deletion' OR (object_key IS NULL AND export_data IS NULL))
);
CREATE INDEX privacy_requests_user_idx ON privacy_requests(user_id, created_at DESC, id DESC);
CREATE INDEX privacy_requests_queue_idx ON privacy_requests(college_id, state, created_at, id) WHERE request_type = 'deletion';

CREATE TABLE privacy_deletion_ledger (
    id uuid PRIMARY KEY DEFAULT uuidv7(),
    request_id uuid NOT NULL,
    user_id uuid NOT NULL,
    college_id uuid,
    data_class text NOT NULL CHECK (data_class IN ('profile','activity','media','portfolio','backup')),
    state text NOT NULL DEFAULT 'pending' CHECK (state IN ('pending','deleted','retained_by_policy')),
    reason text NOT NULL DEFAULT '' CHECK (length(reason) <= 500),
    processed_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT now(),
    FOREIGN KEY (request_id, user_id) REFERENCES privacy_requests(id, user_id) ON DELETE RESTRICT,
    CHECK ((state = 'pending') = (processed_at IS NULL))
);
CREATE INDEX privacy_deletion_ledger_pending_idx ON privacy_deletion_ledger(request_id, id) WHERE state = 'pending';

CREATE TABLE institutional_export_grants (
    id uuid PRIMARY KEY DEFAULT uuidv7(),
    college_id uuid NOT NULL REFERENCES colleges(id) ON DELETE CASCADE,
    requested_by uuid NOT NULL,
    approved_by uuid,
    scope_type text NOT NULL CHECK (scope_type IN ('term','cohort','program')),
    scope_id uuid NOT NULL,
    purpose text NOT NULL CHECK (length(btrim(purpose)) BETWEEN 5 AND 500),
    state text NOT NULL DEFAULT 'pending' CHECK (state IN ('pending','approved','rejected','expired','revoked')),
    expires_at timestamptz,
    reviewed_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT now(),
    FOREIGN KEY (requested_by, college_id) REFERENCES users(id, college_id) ON DELETE RESTRICT,
    FOREIGN KEY (approved_by, college_id) REFERENCES users(id, college_id) ON DELETE RESTRICT,
    CHECK ((state IN ('approved','rejected','expired','revoked')) = (reviewed_at IS NOT NULL)),
    CHECK ((state IN ('approved','expired','revoked')) = (expires_at IS NOT NULL))
);
CREATE INDEX institutional_export_grants_scope_idx ON institutional_export_grants(college_id, scope_type, scope_id, state, expires_at);

CREATE OR REPLACE FUNCTION reject_governance_history_change() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    RAISE EXCEPTION 'governance history is append-only';
END;
$$;
CREATE TRIGGER moderation_case_events_no_update_delete BEFORE UPDATE OR DELETE ON moderation_case_events FOR EACH ROW EXECUTE FUNCTION reject_governance_history_change();
CREATE TRIGGER campus_incident_events_no_update_delete BEFORE UPDATE OR DELETE ON campus_incident_events FOR EACH ROW EXECUTE FUNCTION reject_governance_history_change();
CREATE TRIGGER privacy_deletion_ledger_no_delete BEFORE DELETE ON privacy_deletion_ledger FOR EACH ROW EXECUTE FUNCTION reject_governance_history_change();

CREATE OR REPLACE FUNCTION enqueue_project_moderation_case() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE target_user uuid;
BEGIN
    IF NEW.update_id IS NOT NULL THEN
        SELECT author_id INTO target_user FROM project_updates WHERE id=NEW.update_id AND project_id=NEW.project_id;
    ELSIF NEW.comment_id IS NOT NULL THEN
        SELECT author_id INTO target_user FROM project_comments WHERE id=NEW.comment_id AND college_id=NEW.college_id;
    ELSIF NEW.discussion_id IS NOT NULL THEN
        SELECT author_id INTO target_user FROM project_discussions WHERE id=NEW.discussion_id AND college_id=NEW.college_id;
    ELSE
        SELECT created_by INTO target_user FROM project_tasks WHERE id=NEW.task_id AND project_id=NEW.project_id;
    END IF;
    INSERT INTO moderation_cases(college_id,source_type,source_report_id,subject_user_id)
    VALUES(NEW.college_id,CASE WHEN NEW.project_id IS NULL THEN 'campus_test' ELSE 'project' END,NEW.id,target_user)
    ON CONFLICT DO NOTHING;
    RETURN NEW;
END;
$$;
CREATE TRIGGER project_report_moderation_case AFTER INSERT ON project_content_reports FOR EACH ROW EXECUTE FUNCTION enqueue_project_moderation_case();

CREATE OR REPLACE FUNCTION enqueue_message_moderation_case() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE target_user uuid;
BEGIN
    SELECT sender_id INTO target_user FROM conversation_messages WHERE id=NEW.message_id AND college_id=NEW.college_id;
    INSERT INTO moderation_cases(college_id,source_type,source_report_id,subject_user_id)
    VALUES(NEW.college_id,'message',NEW.id,target_user) ON CONFLICT DO NOTHING;
    RETURN NEW;
END;
$$;
CREATE TRIGGER message_report_moderation_case AFTER INSERT ON message_reports FOR EACH ROW EXECUTE FUNCTION enqueue_message_moderation_case();

CREATE OR REPLACE FUNCTION enqueue_mentorship_moderation_case() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE target_user uuid;
BEGIN
    SELECT sender_id INTO target_user FROM mentorship_messages WHERE id=NEW.message_id AND college_id=NEW.college_id;
    INSERT INTO moderation_cases(college_id,source_type,source_report_id,subject_user_id)
    VALUES(NEW.college_id,'mentorship',NEW.id,target_user) ON CONFLICT DO NOTHING;
    RETURN NEW;
END;
$$;
CREATE TRIGGER mentorship_report_moderation_case AFTER INSERT ON mentorship_message_reports FOR EACH ROW EXECUTE FUNCTION enqueue_mentorship_moderation_case();
