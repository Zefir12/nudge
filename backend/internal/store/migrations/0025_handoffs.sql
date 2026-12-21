-- The recorded phase is the next idempotent operation, including after a crash.
CREATE TABLE deployment_handoffs (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    deployment_id INTEGER NOT NULL REFERENCES deployments (id) ON DELETE CASCADE,
    source TEXT NOT NULL,
    target TEXT NOT NULL,
    phase TEXT NOT NULL
);
CREATE UNIQUE INDEX one_pending_handoff ON deployment_handoffs (deployment_id)
    WHERE phase NOT IN ('active', 'aborted');

CREATE TRIGGER protect_pending_handoff BEFORE DELETE ON deployments
WHEN EXISTS (SELECT 1 FROM deployment_handoffs WHERE deployment_id = OLD.id
             AND phase NOT IN ('active', 'aborted'))
BEGIN
    SELECT RAISE(ABORT, 'deployment handoff pending');
END;
