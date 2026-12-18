ALTER TABLE case_attachments
ADD COLUMN sensitive_under_18 INTEGER NOT NULL DEFAULT 0 CHECK (sensitive_under_18 IN (0, 1));

UPDATE case_attachments
SET sensitive_under_18 = 1
WHERE (file_path IS NULL OR trim(file_path) = '')
    AND (
        case_id IN (SELECT id FROM cases WHERE category = 'sensitive_media')
        OR id IN (
            SELECT json_extract(detail_json, '$.attachment_id')
            FROM audit_logs
            WHERE action = 'attachment_sensitive_blocked'
                AND target_type = 'case'
                AND json_valid(detail_json) = 1
        )
        OR metadata_note = 'under-18 sensitive media blocked from disk storage'
    );
