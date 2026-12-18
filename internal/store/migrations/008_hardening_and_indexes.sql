ALTER TABLE users ADD COLUMN passcode_failed_attempts INTEGER NOT NULL DEFAULT 0;
ALTER TABLE users ADD COLUMN passcode_locked_until TEXT NOT NULL DEFAULT '';

CREATE INDEX IF NOT EXISTS idx_audit_logs_actor_case_created
    ON audit_logs(actor_id, created_at) WHERE action = 'case_created';

CREATE INDEX IF NOT EXISTS idx_users_missing_friend_code
    ON users(id) WHERE friend_code IS NULL OR trim(friend_code) = '';
