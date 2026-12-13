-- Git tokens and SSH keys a user saved from the git stack form (internal/gitstacks), so
-- they can pick one again instead of re-typing it. Only their owner sees them; the secret
-- is sealed with secretbox, bound to the owner and never shown again.
CREATE TABLE git_credentials (
	id         INTEGER PRIMARY KEY,
	user_id    INTEGER NOT NULL REFERENCES users (id) ON DELETE CASCADE,
	name       TEXT NOT NULL,
	auth_kind  TEXT NOT NULL CHECK (auth_kind IN ('token', 'ssh')),
	username   TEXT NOT NULL,
	secret_enc BLOB NOT NULL,
	created_at INTEGER NOT NULL
) STRICT;

CREATE INDEX git_credentials_user ON git_credentials (user_id);

-- The saved credential a stack's source was set with. The source keeps its own sealed
-- copy of the secret (secret_enc), so it keeps working if the credential goes away.
ALTER TABLE stack_sources ADD COLUMN credential_id INTEGER REFERENCES git_credentials (id) ON DELETE SET NULL;
