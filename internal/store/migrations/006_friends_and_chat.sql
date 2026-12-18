ALTER TABLE users ADD COLUMN friend_code TEXT;

CREATE UNIQUE INDEX IF NOT EXISTS idx_users_friend_code
    ON users(friend_code) WHERE friend_code IS NOT NULL;

CREATE TABLE IF NOT EXISTS friendships (
    id TEXT PRIMARY KEY,
    user_low_id TEXT NOT NULL REFERENCES users(id),
    user_high_id TEXT NOT NULL REFERENCES users(id),
    requester_id TEXT NOT NULL REFERENCES users(id),
    status TEXT NOT NULL CHECK (status IN ('pending', 'accepted')),
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL,
    accepted_at TEXT,
    CHECK (user_low_id < user_high_id),
    CHECK (requester_id = user_low_id OR requester_id = user_high_id),
    UNIQUE (user_low_id, user_high_id)
);

CREATE INDEX IF NOT EXISTS idx_friendships_low_status_updated
    ON friendships(user_low_id, status, updated_at DESC);

CREATE INDEX IF NOT EXISTS idx_friendships_high_status_updated
    ON friendships(user_high_id, status, updated_at DESC);

CREATE TABLE IF NOT EXISTS friend_messages (
    id TEXT PRIMARY KEY,
    friendship_id TEXT NOT NULL REFERENCES friendships(id) ON DELETE CASCADE,
    sender_id TEXT NOT NULL REFERENCES users(id),
    body TEXT NOT NULL,
    created_at TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_friend_messages_friendship_created
    ON friend_messages(friendship_id, created_at ASC, id ASC);
