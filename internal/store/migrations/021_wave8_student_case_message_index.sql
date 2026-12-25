DROP INDEX IF EXISTS idx_case_messages_student_case;

CREATE INDEX IF NOT EXISTS idx_case_messages_student_case_created_id
    ON case_messages(case_id, created_at DESC, id DESC)
    WHERE sender_role = 'student';
