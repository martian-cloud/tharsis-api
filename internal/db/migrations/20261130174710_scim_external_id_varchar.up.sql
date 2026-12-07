-- SCIM externalId is an IdP-assigned string (Okta, Entra ID and others send non-UUID values), not a UUID.
ALTER TABLE users ALTER COLUMN scim_external_id TYPE VARCHAR USING scim_external_id::text;
ALTER TABLE teams ALTER COLUMN scim_external_id TYPE VARCHAR USING scim_external_id::text;
