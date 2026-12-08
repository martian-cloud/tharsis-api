-- Fails if a non-UUID external ID was stored after the up migration.
ALTER TABLE users ALTER COLUMN scim_external_id TYPE UUID USING scim_external_id::uuid;
ALTER TABLE teams ALTER COLUMN scim_external_id TYPE UUID USING scim_external_id::uuid;
