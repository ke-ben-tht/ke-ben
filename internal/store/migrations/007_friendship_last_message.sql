ALTER TABLE friendships ADD COLUMN last_message_body TEXT NOT NULL DEFAULT '';
ALTER TABLE friendships ADD COLUMN last_message_at TEXT NOT NULL DEFAULT '';

UPDATE friendships
SET last_message_body = COALESCE((
        SELECT fm.body
        FROM friend_messages fm
        WHERE fm.friendship_id = friendships.id
        ORDER BY fm.created_at DESC, fm.id DESC
        LIMIT 1
    ), ''),
    last_message_at = COALESCE((
        SELECT fm.created_at
        FROM friend_messages fm
        WHERE fm.friendship_id = friendships.id
        ORDER BY fm.created_at DESC, fm.id DESC
        LIMIT 1
    ), '')
WHERE status = 'accepted';
