CREATE TABLE IF NOT EXISTS friend_message_reactions (
    message_id TEXT NOT NULL REFERENCES friend_messages(id) ON DELETE CASCADE,
    friendship_id TEXT NOT NULL REFERENCES friendships(id) ON DELETE CASCADE,
    user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    emoji TEXT NOT NULL,
    created_at TEXT NOT NULL,
    PRIMARY KEY (message_id, user_id)
);

CREATE INDEX IF NOT EXISTS idx_friend_message_reactions_friendship_msg
    ON friend_message_reactions(friendship_id, message_id, user_id, emoji);
