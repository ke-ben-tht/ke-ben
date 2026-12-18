ALTER TABLE friend_messages ADD COLUMN reply_to_message_id TEXT REFERENCES friend_messages(id) ON DELETE SET NULL;

CREATE INDEX idx_friend_messages_reply_to
    ON friend_messages(reply_to_message_id) WHERE reply_to_message_id IS NOT NULL;
