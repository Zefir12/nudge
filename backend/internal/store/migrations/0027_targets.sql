-- The original binding remains the implicit default target, including on upgrade.
ALTER TABLE deployments ADD COLUMN target_groups TEXT NOT NULL DEFAULT '{}';
ALTER TABLE deployments ADD COLUMN target_revision INTEGER NOT NULL DEFAULT 0;
CREATE TABLE deployment_targets (
    deployment_id INTEGER NOT NULL REFERENCES deployments(id) ON DELETE CASCADE,
    position INTEGER NOT NULL,
    environment_id INTEGER NOT NULL REFERENCES environments(id) ON DELETE RESTRICT,
    stack TEXT NOT NULL,
    config TEXT NOT NULL,
    PRIMARY KEY (deployment_id, position),
    UNIQUE (deployment_id, environment_id, stack)
) STRICT;
