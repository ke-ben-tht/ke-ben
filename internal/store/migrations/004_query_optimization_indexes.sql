DROP INDEX IF EXISTS idx_cases_reporter_created;
CREATE INDEX IF NOT EXISTS idx_cases_reporter_created_id
    ON cases(reporter_id, created_at DESC, id DESC);

CREATE INDEX IF NOT EXISTS idx_cases_school_triage ON cases(
    school_id,
    (CASE lane WHEN 'red' THEN 1 WHEN 'orange' THEN 2 WHEN 'yellow' THEN 3 ELSE 4 END),
    (CASE WHEN sla_due_at = '' THEN 1 ELSE 0 END),
    sla_due_at,
    created_at,
    status
);

DROP INDEX IF EXISTS idx_cases_school_escalated;
CREATE INDEX IF NOT EXISTS idx_cases_school_escalated_triage ON cases(
    school_id,
    (CASE lane WHEN 'red' THEN 1 WHEN 'orange' THEN 2 WHEN 'yellow' THEN 3 ELSE 4 END),
    (CASE WHEN sla_due_at = '' THEN 1 ELSE 0 END),
    sla_due_at,
    created_at
) WHERE escalated_to_school = 1;

CREATE INDEX IF NOT EXISTS idx_cases_escalated_triage ON cases(
    (CASE lane WHEN 'red' THEN 1 WHEN 'orange' THEN 2 WHEN 'yellow' THEN 3 ELSE 4 END),
    (CASE WHEN sla_due_at = '' THEN 1 ELSE 0 END),
    sla_due_at,
    created_at
) WHERE escalated_to_school = 1;

DROP INDEX IF EXISTS idx_case_messages_case_created;
CREATE INDEX IF NOT EXISTS idx_case_messages_case_created_id
    ON case_messages(case_id, created_at ASC, id ASC);

DROP INDEX IF EXISTS idx_case_attachments_case;
CREATE INDEX IF NOT EXISTS idx_case_attachments_case_created_id
    ON case_attachments(case_id, created_at ASC, id ASC);

DROP INDEX IF EXISTS idx_mood_checkins_school_created;
CREATE INDEX IF NOT EXISTS idx_mood_checkins_school_created_user_mood
    ON mood_checkins(school_id, created_at, user_id, mood_level);

CREATE INDEX IF NOT EXISTS idx_school_invite_codes_upper_code
    ON school_invite_codes(UPPER(code));
CREATE INDEX IF NOT EXISTS idx_school_invite_codes_school_created
    ON school_invite_codes(school_id, created_at DESC, code ASC);

CREATE INDEX IF NOT EXISTS idx_counselor_schools_school_user
    ON counselor_schools(school_id, user_id);
CREATE INDEX IF NOT EXISTS idx_users_created_id
    ON users(created_at DESC, id DESC);
CREATE INDEX IF NOT EXISTS idx_users_role_created_id
    ON users(role, created_at DESC, id DESC);
CREATE INDEX IF NOT EXISTS idx_users_school_created_id
    ON users(school_id, created_at DESC, id DESC);
CREATE INDEX IF NOT EXISTS idx_users_school_role_created_id
    ON users(school_id, role, created_at DESC, id DESC);

DROP INDEX IF EXISTS idx_sessions_user_id;
CREATE INDEX IF NOT EXISTS idx_sessions_active_user
    ON sessions(user_id) WHERE revoked_at IS NULL;
CREATE INDEX IF NOT EXISTS idx_sessions_expires_at
    ON sessions(expires_at);
