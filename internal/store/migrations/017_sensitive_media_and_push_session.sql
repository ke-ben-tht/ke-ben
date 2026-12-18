ALTER TABLE cases ADD COLUMN has_sensitive_media INTEGER NOT NULL DEFAULT 0 CHECK (has_sensitive_media IN (0, 1));

UPDATE cases
SET has_sensitive_media = 1
WHERE category = 'sensitive_media'
    OR EXISTS (
        SELECT 1
        FROM case_attachments
        WHERE case_attachments.case_id = cases.id
            AND case_attachments.sensitive_under_18 = 1
    );

ALTER TABLE web_push_subscriptions ADD COLUMN session_token_hash TEXT NOT NULL DEFAULT '';

CREATE INDEX IF NOT EXISTS idx_web_push_subs_session_token_hash
    ON web_push_subscriptions(session_token_hash) WHERE session_token_hash != '';
