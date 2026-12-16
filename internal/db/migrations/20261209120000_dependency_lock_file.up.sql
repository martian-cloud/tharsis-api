-- The workspace's dependency lock file: the .terraform.lock.hcl of the providers that wrote its current state.
ALTER TABLE workspaces ADD COLUMN IF NOT EXISTS dependency_lock_file_object_store_key VARCHAR;

-- Inherited: which lock file a plan's init starts from, the configuration's or the workspace's. NULL inherits.
ALTER TABLE groups ADD COLUMN IF NOT EXISTS dependency_lock_file_precedence VARCHAR;
ALTER TABLE workspaces ADD COLUMN IF NOT EXISTS dependency_lock_file_precedence VARCHAR;

-- The lock file each plan job uploaded after init; the apply job restores it.
ALTER TABLE run_nodes ADD COLUMN IF NOT EXISTS plan_dependency_lock_file_object_store_key VARCHAR;

-- A promoted lock file is owned by both its run and the workspace, so cleaning up the run doesn't delete it.
ALTER TABLE object_store_refs ADD COLUMN IF NOT EXISTS workspace_id UUID REFERENCES workspaces(id) ON DELETE SET NULL;
CREATE INDEX IF NOT EXISTS index_object_store_refs_on_workspace_id ON object_store_refs(workspace_id);

-- The orphan index must list every owner FK column, and so must ClaimOrphanedRefs.
DROP INDEX IF EXISTS index_object_store_refs_orphan;
CREATE INDEX IF NOT EXISTS index_object_store_refs_orphan ON object_store_refs (available_at, created_at)
WHERE run_id IS NULL AND state_version_id IS NULL AND configuration_version_id IS NULL
  AND log_stream_id IS NULL AND log_stream_chunk_id IS NULL AND module_version_id IS NULL
  AND provider_version_id IS NULL AND provider_platform_id IS NULL
  AND provider_mirror_platform_id IS NULL AND agent_session_id IS NULL
  AND package_version_id IS NULL AND email_outbox_item_id IS NULL
  AND workspace_id IS NULL;

-- The providers in each workspace's lock file, derived from it for searching.
CREATE TABLE IF NOT EXISTS locked_terraform_providers (
    id UUID PRIMARY KEY,
    version INTEGER NOT NULL,
    created_at TIMESTAMP NOT NULL,
    updated_at TIMESTAMP NOT NULL,
    workspace_id UUID NOT NULL,
    provider_hostname VARCHAR NOT NULL,
    provider_namespace VARCHAR NOT NULL,
    provider_type VARCHAR NOT NULL,
    version_string VARCHAR NOT NULL,
    version_major INTEGER NOT NULL,
    version_minor INTEGER NOT NULL,
    version_patch INTEGER NOT NULL,
    version_prerelease VARCHAR NOT NULL DEFAULT '',
    constraints VARCHAR,
    CONSTRAINT fk_workspace_id FOREIGN KEY(workspace_id) REFERENCES workspaces(id) ON DELETE CASCADE
);
CREATE UNIQUE INDEX IF NOT EXISTS index_locked_terraform_providers_on_address ON locked_terraform_providers(workspace_id, provider_hostname, provider_namespace, provider_type);
CREATE INDEX IF NOT EXISTS index_locked_terraform_providers_on_provider_version ON locked_terraform_providers(provider_namespace, provider_type, version_major, version_minor, version_patch);
