DROP INDEX IF EXISTS idx_users_active_student_id;
CREATE UNIQUE INDEX IF NOT EXISTS idx_users_active_student_uid
    ON users(id) WHERE status = 'active' AND role = 'student';

DROP INDEX IF EXISTS idx_web_push_subscriptions_user_desc;
CREATE INDEX IF NOT EXISTS idx_web_push_subscriptions_user_sess_desc
    ON web_push_subscriptions(user_id, updated_at DESC, id DESC, endpoint, p256dh, auth, session_token_hash);
