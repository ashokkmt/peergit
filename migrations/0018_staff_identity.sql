ALTER TABLE users DROP CONSTRAINT users_account_type_check;
ALTER TABLE users DROP CONSTRAINT users_check;
ALTER TABLE users ADD CONSTRAINT users_account_type_check
    CHECK (account_type IN ('unverified','campus','external','platform','faculty'));
ALTER TABLE users ADD CONSTRAINT users_account_campus_check
    CHECK ((account_type IN ('campus','faculty')) = (college_id IS NOT NULL));

ALTER TABLE sessions ADD COLUMN portal text NOT NULL DEFAULT 'student'
    CHECK (portal IN ('student','faculty','admin'));
DELETE FROM sessions;

CREATE TABLE staff_credentials (
    user_id uuid PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
    platform_admin boolean NOT NULL DEFAULT false,
    campus_admin boolean NOT NULL DEFAULT false,
    password_salt bytea,
    password_hash bytea,
    CHECK (NOT (platform_admin AND campus_admin)),
    CHECK ((password_hash IS NULL AND password_salt IS NULL) OR
           (password_hash IS NOT NULL AND octet_length(password_hash)=32 AND
            password_salt IS NOT NULL AND octet_length(password_salt)=16))
);
CREATE UNIQUE INDEX staff_initial_admin_idx ON staff_credentials(platform_admin) WHERE platform_admin;

CREATE TABLE staff_password_links (
    id uuid PRIMARY KEY DEFAULT uuidv7(),
    user_id uuid NOT NULL REFERENCES staff_credentials(user_id) ON DELETE CASCADE,
    purpose text NOT NULL CHECK (purpose IN ('setup','reset')),
    token_hash bytea NOT NULL UNIQUE CHECK (octet_length(token_hash)=32),
    encrypted_token bytea,
    created_at timestamptz NOT NULL DEFAULT now(),
    expires_at timestamptz NOT NULL,
    closed_at timestamptz,
    job_id uuid REFERENCES jobs(id) ON DELETE SET NULL,
    sent_at timestamptz
);
CREATE UNIQUE INDEX staff_one_open_link_idx ON staff_password_links(user_id) WHERE closed_at IS NULL;
CREATE INDEX staff_password_links_history_idx ON staff_password_links(user_id, created_at DESC);

CREATE TABLE admin_login_challenges (
    id uuid PRIMARY KEY DEFAULT uuidv7(),
    user_id uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    code_hash bytea NOT NULL CHECK (octet_length(code_hash)=32),
    encrypted_code bytea,
    attempts smallint NOT NULL DEFAULT 0 CHECK (attempts BETWEEN 0 AND 8),
    created_at timestamptz NOT NULL DEFAULT now(),
    expires_at timestamptz NOT NULL,
    sent_at timestamptz,
    used_at timestamptz,
    job_id uuid REFERENCES jobs(id) ON DELETE SET NULL
);
CREATE UNIQUE INDEX admin_one_open_login_challenge_idx ON admin_login_challenges(user_id) WHERE used_at IS NULL;
CREATE INDEX admin_login_challenges_expiry_idx ON admin_login_challenges(expires_at);

ALTER TABLE campus_roles DROP CONSTRAINT campus_roles_role_check;
ALTER TABLE campus_roles ADD CONSTRAINT campus_roles_role_check
    CHECK (role IN ('student','faculty','alumni_mentor','moderator','campus_admin','pbl_coordinator'));

ALTER TABLE academic_courses ADD COLUMN is_pbl boolean NOT NULL DEFAULT false;
UPDATE academic_courses c SET is_pbl=true FROM pbl_offerings o WHERE o.course_id=c.id;

CREATE VIEW active_faculty_accounts AS
    SELECT f.college_id,f.user_id,u.display_name,f.title
    FROM faculty_profiles f
    JOIN users u ON u.id=f.user_id AND u.college_id=f.college_id AND u.status='active' AND u.account_type='faculty' AND u.email_verified_at IS NOT NULL
    JOIN staff_credentials sc ON sc.user_id=u.id AND sc.password_hash IS NOT NULL AND NOT sc.platform_admin
    JOIN colleges c ON c.id=u.college_id AND c.status='active'
    WHERE f.status='active';

CREATE OR REPLACE VIEW pbl_active_faculty AS
    SELECT t.college_id,t.id AS team_id,t.offering_id,t.faculty_id AS user_id
    FROM pbl_teams t
    JOIN active_faculty_accounts f ON f.college_id=t.college_id AND f.user_id=t.faculty_id
    WHERE t.confirmed_at IS NOT NULL;
