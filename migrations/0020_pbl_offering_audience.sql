ALTER TABLE pbl_offerings
    ADD COLUMN eligible_course_of_study text,
    ADD COLUMN eligible_academic_year smallint CHECK (eligible_academic_year BETWEEN 1 AND 12),
    ADD COLUMN eligible_semester smallint CHECK (eligible_semester BETWEEN 1 AND 24),
    ADD CONSTRAINT pbl_offerings_eligible_course_length CHECK (eligible_course_of_study IS NULL OR length(btrim(eligible_course_of_study)) BETWEEN 1 AND 120);

CREATE OR REPLACE VIEW pbl_active_team_members AS
    SELECT tm.college_id,tm.team_id,tm.offering_id,tm.user_id
    FROM pbl_team_members tm
    JOIN pbl_teams t ON t.id=tm.team_id AND t.college_id=tm.college_id AND t.confirmed_at IS NOT NULL
    JOIN pbl_offerings o ON o.id=t.offering_id AND o.college_id=t.college_id
    JOIN academic_courses c ON c.id=o.course_id AND c.college_id=o.college_id
    JOIN users u ON u.id=tm.user_id AND u.college_id=tm.college_id AND u.status='active' AND u.account_type='campus'
    JOIN colleges campus ON campus.id=u.college_id AND campus.status='active'
    JOIN campus_verifications cv ON cv.college_id=u.college_id AND cv.user_id=u.id AND cv.revoked_at IS NULL
    WHERE (o.eligible_course_of_study IS NULL
            AND lower(btrim(u.course_of_study)) IN (lower(btrim(c.course_code)),lower(btrim(c.title))))
        OR (o.eligible_course_of_study IS NOT NULL
            AND lower(btrim(u.course_of_study))=lower(btrim(o.eligible_course_of_study))
            AND u.academic_year=o.eligible_academic_year
            AND (o.eligible_semester IS NULL OR u.semester=o.eligible_semester));
