CREATE TABLE releases (
 id INTEGER PRIMARY KEY AUTOINCREMENT,
 deployment_id INTEGER NOT NULL REFERENCES deployments(id) ON DELETE CASCADE,
 actor TEXT NOT NULL, kind TEXT NOT NULL, source TEXT NOT NULL,
 created INTEGER NOT NULL, cancelled INTEGER NOT NULL DEFAULT 0
) STRICT;
CREATE INDEX release_history ON releases(deployment_id,id);
CREATE TABLE release_tasks (
 release_id INTEGER NOT NULL REFERENCES releases(id) ON DELETE CASCADE,
 position INTEGER NOT NULL, snapshot TEXT NOT NULL, status TEXT NOT NULL,
 message TEXT NOT NULL DEFAULT '', before_image TEXT NOT NULL DEFAULT '', after_image TEXT NOT NULL DEFAULT '',
 PRIMARY KEY(release_id,position)
) STRICT;
