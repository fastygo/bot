-- Messenger: users (people and bots), chats (private, group), members, messages, bots and their update queue.
-- Ids: people and bots share one id space (Telegram-like). Groups have negative ids. Message ids count per chat.
CREATE TABLE msg_users (
    id         INTEGER PRIMARY KEY,
    username   TEXT NOT NULL UNIQUE COLLATE NOCASE,
    first_name TEXT NOT NULL,
    last_name  TEXT NOT NULL DEFAULT '',
    is_bot     INTEGER NOT NULL DEFAULT 0,
    created_at TEXT NOT NULL
);

CREATE TABLE msg_chats (
    id             INTEGER PRIMARY KEY,
    type           TEXT NOT NULL CHECK (type IN ('private', 'group')),
    title          TEXT NOT NULL DEFAULT '',
    created_by     INTEGER NOT NULL,
    created_at     TEXT NOT NULL,
    last_message_id INTEGER NOT NULL DEFAULT 0,
    reply_keyboard TEXT NOT NULL DEFAULT ''
);

CREATE TABLE msg_members (
    chat_id   INTEGER NOT NULL REFERENCES msg_chats (id) ON DELETE CASCADE,
    user_id   INTEGER NOT NULL REFERENCES msg_users (id) ON DELETE CASCADE,
    role      TEXT NOT NULL CHECK (role IN ('creator', 'administrator', 'member')),
    joined_at TEXT NOT NULL,
    PRIMARY KEY (chat_id, user_id)
);
CREATE INDEX msg_members_user ON msg_members (user_id);

CREATE TABLE msg_messages (
    chat_id       INTEGER NOT NULL REFERENCES msg_chats (id) ON DELETE CASCADE,
    id            INTEGER NOT NULL,
    from_id       INTEGER NOT NULL,
    text          TEXT NOT NULL DEFAULT '',
    entities      TEXT NOT NULL DEFAULT '',
    reply_to_id   INTEGER NOT NULL DEFAULT 0,
    via_bot_id    INTEGER NOT NULL DEFAULT 0,
    inline_markup TEXT NOT NULL DEFAULT '',
    service       TEXT NOT NULL DEFAULT '',
    service_user  INTEGER NOT NULL DEFAULT 0,
    created_at    TEXT NOT NULL,
    edited_at     TEXT NOT NULL DEFAULT '',
    PRIMARY KEY (chat_id, id)
);

CREATE TABLE msg_bots (
    user_id        INTEGER PRIMARY KEY REFERENCES msg_users (id) ON DELETE CASCADE,
    owner_id       INTEGER NOT NULL,
    token_hash     TEXT NOT NULL,
    description    TEXT NOT NULL DEFAULT '',
    about          TEXT NOT NULL DEFAULT '',
    commands       TEXT NOT NULL DEFAULT '[]',
    webhook_url    TEXT NOT NULL DEFAULT '',
    webhook_secret TEXT NOT NULL DEFAULT '',
    webhook_error  TEXT NOT NULL DEFAULT '',
    system         INTEGER NOT NULL DEFAULT 0,
    created_at     TEXT NOT NULL
);
CREATE INDEX msg_bots_owner ON msg_bots (owner_id);

CREATE TABLE msg_bot_updates (
    bot_id    INTEGER NOT NULL REFERENCES msg_bots (user_id) ON DELETE CASCADE,
    update_id INTEGER NOT NULL,
    kind      TEXT NOT NULL,
    payload   TEXT NOT NULL,
    created_at TEXT NOT NULL,
    PRIMARY KEY (bot_id, update_id)
);

CREATE TABLE msg_bot_counters (
    bot_id         INTEGER PRIMARY KEY REFERENCES msg_bots (user_id) ON DELETE CASCADE,
    last_update_id INTEGER NOT NULL DEFAULT 0
);
