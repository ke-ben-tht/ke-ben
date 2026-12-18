CREATE TABLE passkeys (
    user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    rp_id TEXT NOT NULL,
    credential_id BLOB NOT NULL,
    credential_json BLOB NOT NULL,
    PRIMARY KEY (rp_id, credential_id)
);

CREATE INDEX passkeys_user_rp ON passkeys(user_id, rp_id);
