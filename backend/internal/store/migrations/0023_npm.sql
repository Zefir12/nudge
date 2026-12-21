CREATE TABLE npm_connections (
    environment_id INTEGER PRIMARY KEY REFERENCES environments (id) ON DELETE CASCADE,
    url TEXT NOT NULL,
    identity TEXT NOT NULL,
    password_enc BLOB NOT NULL
) STRICT;
