DROP INDEX IF EXISTS idx_friendships_low_status_updated;
DROP INDEX IF EXISTS idx_friendships_high_status_updated;

CREATE INDEX IF NOT EXISTS idx_friendships_low_status_req_high
    ON friendships(user_low_id, status, requester_id, user_high_id);

CREATE INDEX IF NOT EXISTS idx_friendships_high_status_req_low
    ON friendships(user_high_id, status, requester_id, user_low_id);
