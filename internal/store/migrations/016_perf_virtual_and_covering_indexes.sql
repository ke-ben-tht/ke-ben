ALTER TABLE cases ADD COLUMN closed_rank INTEGER GENERATED ALWAYS AS (CASE WHEN status = 'closed' THEN 1 ELSE 0 END) VIRTUAL;
ALTER TABLE cases ADD COLUMN lane_rank INTEGER GENERATED ALWAYS AS (CASE lane WHEN 'red' THEN 1 WHEN 'orange' THEN 2 WHEN 'yellow' THEN 3 ELSE 4 END) VIRTUAL;
ALTER TABLE cases ADD COLUMN no_sla_rank INTEGER GENERATED ALWAYS AS (CASE WHEN sla_due_at = '' THEN 1 ELSE 0 END) VIRTUAL;

DROP INDEX IF EXISTS idx_cases_school_active_triage;
CREATE INDEX IF NOT EXISTS idx_cases_school_active_triage ON cases(
    school_id,
    closed_rank,
    lane_rank,
    no_sla_rank,
    sla_due_at,
    created_at
);

DROP INDEX IF EXISTS idx_cases_school_lane_active_triage;
CREATE INDEX IF NOT EXISTS idx_cases_school_lane_active_triage ON cases(
    school_id,
    lane_rank,
    closed_rank,
    no_sla_rank,
    sla_due_at,
    created_at
);

DROP INDEX IF EXISTS idx_cases_school_escalated_active_triage;
CREATE INDEX IF NOT EXISTS idx_cases_school_escalated_active_triage ON cases(
    school_id,
    closed_rank,
    lane_rank,
    no_sla_rank,
    sla_due_at,
    created_at
) WHERE escalated_to_school = 1;

DROP INDEX IF EXISTS idx_cases_escalated_active_triage;
CREATE INDEX IF NOT EXISTS idx_cases_escalated_active_triage ON cases(
    closed_rank,
    lane_rank,
    no_sla_rank,
    sla_due_at,
    created_at
) WHERE escalated_to_school = 1;

DROP INDEX IF EXISTS idx_cases_school_status_triage;
CREATE INDEX IF NOT EXISTS idx_cases_school_status_triage ON cases(
    school_id,
    status,
    lane_rank,
    no_sla_rank,
    sla_due_at,
    created_at
);

CREATE INDEX IF NOT EXISTS idx_users_active_student_id
    ON users(id) WHERE status = 'active' AND role = 'student';

DROP INDEX IF EXISTS idx_web_push_subscriptions_user;
CREATE INDEX IF NOT EXISTS idx_web_push_subscriptions_user_desc
    ON web_push_subscriptions(user_id, updated_at DESC, id DESC, endpoint, p256dh, auth);
