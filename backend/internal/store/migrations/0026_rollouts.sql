-- Only lock keys and work discovery are public. Plans include release credentials.
CREATE TABLE deployment_rollouts (
    deployment_id INTEGER PRIMARY KEY REFERENCES deployments(id) ON DELETE CASCADE,
    environment_id INTEGER NOT NULL,
    stack TEXT NOT NULL,
    project TEXT NOT NULL,
    candidate TEXT NOT NULL,
    pending INTEGER NOT NULL,
    plan BLOB NOT NULL,
    UNIQUE (environment_id, stack)
) STRICT;

CREATE TRIGGER protect_pending_rollout BEFORE DELETE ON deployments
WHEN EXISTS (SELECT 1 FROM deployment_rollouts WHERE deployment_id = OLD.id AND pending = 1)
BEGIN
    SELECT RAISE(ABORT, 'deployment rollout pending');
END;
