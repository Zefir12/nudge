-- Store only the association. Domains, targets and certificates stay in NPM.
CREATE TABLE stack_proxy_hosts (
    environment_id INTEGER NOT NULL REFERENCES npm_connections(environment_id) ON DELETE CASCADE,
    stack TEXT NOT NULL,
    service TEXT NOT NULL,
    host_id INTEGER NOT NULL,
    PRIMARY KEY (environment_id, host_id)
) STRICT;

-- IDs are scoped to one NPM instance.
CREATE TRIGGER stack_proxy_hosts_destination AFTER UPDATE OF url ON npm_connections
WHEN OLD.url <> NEW.url
BEGIN
    DELETE FROM stack_proxy_hosts WHERE environment_id = NEW.environment_id;
END;
