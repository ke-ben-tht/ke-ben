CREATE INDEX IF NOT EXISTS idx_case_messages_student_recent
    ON case_messages(case_id, created_at)
    WHERE sender_role = 'student';

CREATE INDEX IF NOT EXISTS idx_school_invite_codes_created
    ON school_invite_codes(created_at DESC, code ASC);

CREATE INDEX IF NOT EXISTS idx_audit_logs_target_id
    ON audit_logs(target_id, id DESC);

DROP INDEX IF EXISTS idx_users_created_id;
DROP INDEX IF EXISTS idx_users_school_created_id;
