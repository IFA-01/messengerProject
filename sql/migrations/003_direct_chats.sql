-- +goose Up

-- One row per one-on-one chat. The pair is stored ordered (user_low < user_high),
-- so the UNIQUE constraint rejects a second chat between the same two users
-- no matter who creates it.
CREATE TABLE direct_chats (
    chat_id BIGINT PRIMARY KEY REFERENCES chats(id) ON DELETE CASCADE,
    user_low BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    user_high BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    CHECK (user_low < user_high),
    UNIQUE (user_low, user_high)
);

-- Register existing chats. If a pair already has duplicates, the oldest chat wins.
INSERT INTO direct_chats (chat_id, user_low, user_high)
SELECT DISTINCT ON (a.user_id, b.user_id) c.id, a.user_id, b.user_id
FROM chats c
JOIN chat_members a ON a.chat_id = c.id
JOIN chat_members b ON b.chat_id = c.id AND a.user_id < b.user_id
WHERE c.is_group = false
ORDER BY a.user_id, b.user_id, c.id;

-- +goose Down

DROP TABLE IF EXISTS direct_chats;
