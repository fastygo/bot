-- Identity: the owner's host token, one-time tickets and sessions (same model as fastygo/smartycab ADR 0003/0005).
-- Only SHA-256 hex hashes are stored. Times are fixed-width UTC text (2006-01-02T15:04:05.000000Z).
CREATE TABLE identity_host_tokens (
    id         TEXT PRIMARY KEY CHECK (id = 'host'),
    token_hash TEXT NOT NULL,
    created_at TEXT NOT NULL
);

CREATE TABLE identity_tickets (
    ticket_hash TEXT PRIMARY KEY,
    user_id     INTEGER NOT NULL,
    created_at  TEXT NOT NULL,
    expires_at  TEXT NOT NULL
);

CREATE TABLE identity_sessions (
    session_hash TEXT PRIMARY KEY,
    user_id      INTEGER NOT NULL,
    via          TEXT NOT NULL CHECK (via IN ('ticket', 'login')),
    created_at   TEXT NOT NULL,
    last_seen_at TEXT NOT NULL,
    expires_at   TEXT NOT NULL
);

CREATE INDEX identity_sessions_expires_at ON identity_sessions (expires_at);
CREATE INDEX identity_tickets_expires_at ON identity_tickets (expires_at);
