-- Icons set on stacks and deployments (internal/icons): a PNG or an SVG checked on the
-- way in. hash names the content, so the UI can cache an icon by it. A stack's icon goes
-- with its environment and is removed with the stack (api removeStack); a deployment's
-- goes with the deployment.
CREATE TABLE stack_icons (
	environment_id INTEGER NOT NULL REFERENCES environments (id) ON DELETE CASCADE,
	stack          TEXT NOT NULL,
	content_type   TEXT NOT NULL CHECK (content_type IN ('image/png', 'image/svg+xml')),
	data           BLOB NOT NULL,
	hash           TEXT NOT NULL,
	PRIMARY KEY (environment_id, stack)
) STRICT, WITHOUT ROWID;

CREATE TABLE deployment_icons (
	deployment_id INTEGER PRIMARY KEY REFERENCES deployments (id) ON DELETE CASCADE,
	content_type  TEXT NOT NULL CHECK (content_type IN ('image/png', 'image/svg+xml')),
	data          BLOB NOT NULL,
	hash          TEXT NOT NULL
) STRICT;
