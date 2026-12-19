DELETE FROM school_invite_codes
WHERE rowid IN (
    SELECT rowid
    FROM (
        SELECT
            rowid,
            ROW_NUMBER() OVER (
                PARTITION BY UPPER(code)
                ORDER BY
                    (expires_at != '' AND expires_at > strftime('%Y-%m-%dT%H:%M:%fZ', 'now') AND max_uses > 0 AND used_count < max_uses) DESC,
                    (expires_at != '' AND max_uses > 0) DESC,
                    (expires_at != '' AND expires_at > strftime('%Y-%m-%dT%H:%M:%fZ', 'now')) DESC,
                    (max_uses > 0 AND used_count < max_uses) DESC,
                    created_at DESC,
                    rowid DESC
            ) AS rn
        FROM school_invite_codes
    )
    WHERE rn > 1
);

DROP INDEX IF EXISTS idx_school_invite_codes_upper_code;
CREATE UNIQUE INDEX IF NOT EXISTS idx_school_invite_codes_upper_code
    ON school_invite_codes(UPPER(code));

CREATE INDEX IF NOT EXISTS idx_cases_school_heatmap_covering
    ON cases(school_id, created_at, reporter_id, incident_location, occurred_at, category)
    WHERE flagged_unreliable = 0;

CREATE INDEX IF NOT EXISTS idx_schools_name_id
    ON schools(name ASC, id ASC);

CREATE INDEX IF NOT EXISTS idx_sessions_revoked_at
    ON sessions(revoked_at) WHERE revoked_at IS NOT NULL;

CREATE INDEX IF NOT EXISTS idx_audit_logs_target_type_id
    ON audit_logs(target_type, id DESC);

CREATE INDEX IF NOT EXISTS idx_audit_logs_view_case_created
    ON audit_logs(created_at, id) WHERE action = 'view_case';

CREATE INDEX IF NOT EXISTS idx_web_push_subs_session_token_hash_user
    ON web_push_subscriptions(session_token_hash, user_id) WHERE session_token_hash != '';

DROP INDEX IF EXISTS idx_cases_school_lane_status_sla;
DROP INDEX IF EXISTS idx_cases_school_created;
DROP INDEX IF EXISTS idx_cases_school_triage;
DROP INDEX IF EXISTS idx_cases_school_escalated_triage;
DROP INDEX IF EXISTS idx_cases_escalated_triage;
DROP INDEX IF EXISTS idx_friendships_low_status_updated;
DROP INDEX IF EXISTS idx_friendships_high_status_updated;
DROP INDEX IF EXISTS idx_web_push_subscriptions_user;
DROP INDEX IF EXISTS idx_users_active_student_id;
DROP INDEX IF EXISTS idx_web_push_subscriptions_user_desc;
DROP INDEX IF EXISTS idx_audit_logs_target;
DROP INDEX IF EXISTS idx_case_messages_student_recent;
DROP INDEX IF EXISTS idx_web_push_subs_session_token_hash;
