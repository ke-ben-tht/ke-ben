ALTER TABLE friend_messages ADD COLUMN recalled_at TEXT NOT NULL DEFAULT '';
ALTER TABLE friendships ADD COLUMN last_message_recalled INTEGER NOT NULL DEFAULT 0 CHECK (last_message_recalled IN (0, 1));
