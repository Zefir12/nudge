ALTER TABLE releases ADD COLUMN delivery TEXT;
ALTER TABLE releases ADD COLUMN fingerprint TEXT NOT NULL DEFAULT '';
CREATE UNIQUE INDEX release_deliveries ON releases(deployment_id,kind,actor,delivery);
