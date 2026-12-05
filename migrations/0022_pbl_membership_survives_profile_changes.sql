CREATE OR REPLACE VIEW pbl_active_team_members AS
    SELECT tm.college_id,tm.team_id,tm.offering_id,tm.user_id
    FROM pbl_team_members tm
    JOIN pbl_teams t ON t.id=tm.team_id AND t.college_id=tm.college_id AND t.confirmed_at IS NOT NULL
    JOIN users u ON u.id=tm.user_id AND u.college_id=tm.college_id AND u.status='active' AND u.account_type='campus'
    JOIN colleges campus ON campus.id=u.college_id AND campus.status='active'
    JOIN campus_verifications cv ON cv.college_id=u.college_id AND cv.user_id=u.id AND cv.revoked_at IS NULL;

CREATE OR REPLACE VIEW pbl_repository_members AS
    SELECT * FROM pbl_active_team_members
    UNION
    SELECT tm.college_id,tm.team_id,tm.offering_id,tm.user_id
    FROM pbl_team_members tm
    JOIN pbl_teams t ON t.id=tm.team_id AND t.college_id=tm.college_id
        AND t.confirmed_at IS NULL AND t.leader_id=tm.user_id
    JOIN users u ON u.id=tm.user_id AND u.college_id=tm.college_id
        AND u.status='active' AND u.account_type='campus'
    JOIN colleges campus ON campus.id=u.college_id AND campus.status='active'
    JOIN campus_verifications cv ON cv.college_id=u.college_id AND cv.user_id=u.id AND cv.revoked_at IS NULL;
