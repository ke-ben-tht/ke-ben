CREATE INDEX IF NOT EXISTS idx_case_messages_student_case
    ON case_messages(case_id)
    WHERE sender_role = 'student';

CREATE INDEX IF NOT EXISTS idx_case_attachments_stored_case_id
    ON case_attachments(case_id, id, file_path)
    WHERE file_path IS NOT NULL AND file_path != '';
