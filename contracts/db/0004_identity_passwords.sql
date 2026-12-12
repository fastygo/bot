-- Password sign-in: named accounts that open the owner's session (like the host token). Only argon2id PHC strings.
CREATE TABLE identity_passwords (
    username      TEXT PRIMARY KEY,
    password_hash TEXT NOT NULL,
    created_at    TEXT NOT NULL
);
