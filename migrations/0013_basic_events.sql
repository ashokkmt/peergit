CREATE TABLE campus_events (
    id uuid PRIMARY KEY DEFAULT uuidv7(),
    college_id uuid NOT NULL,
    organization_id uuid NOT NULL,
    created_by uuid NOT NULL,
    title text NOT NULL CHECK (length(btrim(title)) BETWEEN 3 AND 160),
    summary text NOT NULL CHECK (length(btrim(summary)) BETWEEN 1 AND 500),
    description text NOT NULL DEFAULT '' CHECK (length(description) <= 12000),
    starts_at timestamptz NOT NULL,
    ends_at timestamptz NOT NULL,
    registration_opens_at timestamptz NOT NULL,
    registration_closes_at timestamptz NOT NULL,
    team_deadline timestamptz NOT NULL,
    submission_deadline timestamptz NOT NULL,
    capacity integer NOT NULL CHECK (capacity BETWEEN 1 AND 5000),
    team_min integer NOT NULL DEFAULT 1 CHECK (team_min BETWEEN 1 AND 20),
    team_max integer NOT NULL DEFAULT 1 CHECK (team_max BETWEEN 1 AND 20),
    state text NOT NULL DEFAULT 'draft' CHECK (state IN ('draft','published','cancelled')),
    results_published_at timestamptz,
    version integer NOT NULL DEFAULT 1 CHECK (version > 0),
    created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    updated_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    UNIQUE (id, college_id),
    FOREIGN KEY (organization_id, college_id) REFERENCES organizations(id, college_id),
    FOREIGN KEY (created_by, college_id) REFERENCES users(id, college_id),
    CHECK (ends_at > starts_at),
    CHECK (registration_opens_at < registration_closes_at),
    CHECK (registration_closes_at <= team_deadline),
    CHECK (team_deadline <= submission_deadline),
    CHECK (team_max >= team_min)
);
CREATE INDEX campus_events_published_idx ON campus_events(college_id, starts_at, id) WHERE state='published';
CREATE INDEX campus_events_organization_idx ON campus_events(college_id, organization_id, created_at DESC, id DESC);

CREATE TABLE event_tracks (
    id uuid PRIMARY KEY DEFAULT uuidv7(),
    college_id uuid NOT NULL,
    event_id uuid NOT NULL,
    name text NOT NULL CHECK (length(btrim(name)) BETWEEN 2 AND 100),
    description text NOT NULL DEFAULT '' CHECK (length(description) <= 2000),
    capacity integer CHECK (capacity IS NULL OR capacity BETWEEN 1 AND 5000),
    created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    UNIQUE (id, event_id, college_id),
    UNIQUE (event_id, name),
    FOREIGN KEY (event_id, college_id) REFERENCES campus_events(id, college_id) ON DELETE CASCADE
);

CREATE TABLE event_registrations (
    id uuid PRIMARY KEY DEFAULT uuidv7(),
    college_id uuid NOT NULL,
    event_id uuid NOT NULL,
    user_id uuid NOT NULL,
    track_id uuid,
    state text NOT NULL CHECK (state IN ('registered','waitlisted','cancelled')),
    registered_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    updated_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    UNIQUE (event_id, user_id),
    UNIQUE (event_id, user_id, college_id),
    FOREIGN KEY (event_id, college_id) REFERENCES campus_events(id, college_id) ON DELETE CASCADE,
    FOREIGN KEY (user_id, college_id) REFERENCES users(id, college_id) ON DELETE CASCADE,
    FOREIGN KEY (track_id, event_id, college_id) REFERENCES event_tracks(id, event_id, college_id)
);
CREATE INDEX event_registrations_capacity_idx ON event_registrations(event_id, state, registered_at, id);
CREATE INDEX event_registrations_track_capacity_idx ON event_registrations(event_id, track_id, state, registered_at, id);

CREATE TABLE event_teams (
    id uuid PRIMARY KEY DEFAULT uuidv7(),
    college_id uuid NOT NULL,
    event_id uuid NOT NULL,
    track_id uuid,
    name text NOT NULL CHECK (length(btrim(name)) BETWEEN 2 AND 100),
    leader_id uuid NOT NULL,
    join_code_hash bytea NOT NULL UNIQUE CHECK (octet_length(join_code_hash)=32),
    created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    UNIQUE (id, event_id, college_id),
    FOREIGN KEY (event_id, college_id) REFERENCES campus_events(id, college_id) ON DELETE CASCADE,
    FOREIGN KEY (track_id, event_id, college_id) REFERENCES event_tracks(id, event_id, college_id),
    FOREIGN KEY (event_id, leader_id, college_id) REFERENCES event_registrations(event_id, user_id, college_id)
);
CREATE INDEX event_teams_event_idx ON event_teams(event_id, created_at, id);

CREATE TABLE event_team_members (
    college_id uuid NOT NULL,
    event_id uuid NOT NULL,
    team_id uuid NOT NULL,
    user_id uuid NOT NULL,
    joined_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    PRIMARY KEY (team_id, user_id),
    UNIQUE (event_id, user_id),
    FOREIGN KEY (team_id, event_id, college_id) REFERENCES event_teams(id, event_id, college_id) ON DELETE CASCADE,
    FOREIGN KEY (event_id, user_id, college_id) REFERENCES event_registrations(event_id, user_id, college_id) ON DELETE CASCADE
);
CREATE INDEX event_team_members_user_idx ON event_team_members(college_id, user_id, event_id);

CREATE TABLE event_submissions (
    id uuid PRIMARY KEY DEFAULT uuidv7(),
    college_id uuid NOT NULL,
    event_id uuid NOT NULL,
    team_id uuid NOT NULL,
    submitted_by uuid NOT NULL,
    idempotency_key text NOT NULL CHECK (length(idempotency_key) BETWEEN 1 AND 200),
    request_hash bytea NOT NULL CHECK (octet_length(request_hash)=32),
    payload jsonb NOT NULL CHECK (jsonb_typeof(payload)='object'),
    receipt_sha256 bytea NOT NULL CHECK (octet_length(receipt_sha256)=32),
    received_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    on_time boolean NOT NULL,
    verification_state text NOT NULL DEFAULT 'pending' CHECK (verification_state IN ('pending','verified','failed')),
    verification_attempts smallint NOT NULL DEFAULT 0 CHECK (verification_attempts BETWEEN 0 AND 3),
    verified_at timestamptz,
    failure_code text CHECK (failure_code IS NULL OR failure_code ~ '^[a-z0-9._-]{1,100}$'),
    job_id uuid UNIQUE REFERENCES jobs(id) ON DELETE SET NULL,
    result_label text CHECK (result_label IS NULL OR length(btrim(result_label)) BETWEEN 1 AND 80),
    result_feedback text NOT NULL DEFAULT '' CHECK (length(result_feedback)<=2000),
    reviewed_by uuid,
    reviewed_at timestamptz,
    UNIQUE (event_id, team_id),
    UNIQUE (college_id, submitted_by, idempotency_key),
    UNIQUE (id, event_id, college_id),
    FOREIGN KEY (event_id, college_id) REFERENCES campus_events(id, college_id) ON DELETE CASCADE,
    FOREIGN KEY (team_id, event_id, college_id) REFERENCES event_teams(id, event_id, college_id) ON DELETE CASCADE,
    FOREIGN KEY (event_id, submitted_by, college_id) REFERENCES event_registrations(event_id, user_id, college_id),
    FOREIGN KEY (reviewed_by, college_id) REFERENCES users(id, college_id),
    CHECK ((verification_state='verified')=(verified_at IS NOT NULL)),
    CHECK ((result_label IS NULL)=(reviewed_at IS NULL AND reviewed_by IS NULL))
);
CREATE INDEX event_submissions_event_idx ON event_submissions(event_id, received_at, id);

CREATE FUNCTION reject_event_submission_receipt_change() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF (NEW.college_id,NEW.event_id,NEW.team_id,NEW.submitted_by,NEW.idempotency_key,NEW.request_hash,NEW.payload,NEW.receipt_sha256,NEW.received_at,NEW.on_time)
       IS DISTINCT FROM
       (OLD.college_id,OLD.event_id,OLD.team_id,OLD.submitted_by,OLD.idempotency_key,OLD.request_hash,OLD.payload,OLD.receipt_sha256,OLD.received_at,OLD.on_time) THEN
        RAISE EXCEPTION 'event submission receipts are immutable';
    END IF;
    RETURN NEW;
END;
$$;
CREATE TRIGGER event_submission_receipt_immutable BEFORE UPDATE ON event_submissions
    FOR EACH ROW EXECUTE FUNCTION reject_event_submission_receipt_change();
