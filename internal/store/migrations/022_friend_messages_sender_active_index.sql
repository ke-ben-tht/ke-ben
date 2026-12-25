CREATE INDEX IF NOT EXISTS idx_friend_messages_sender_active_created
    ON friend_messages(friendship_id, sender_id, created_at DESC, id DESC)
    WHERE recalled_at = '';
