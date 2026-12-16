DROP TABLE IF EXISTS locked_terraform_providers;

DROP INDEX IF EXISTS index_object_store_refs_orphan;
CREATE INDEX IF NOT EXISTS index_object_store_refs_orphan ON object_store_refs (available_at, created_at)
WHERE run_id IS NULL AND state_version_id IS NULL AND configuration_version_id IS NULL
  AND log_stream_id IS NULL AND log_stream_chunk_id IS NULL AND module_version_id IS NULL
  AND provider_version_id IS NULL AND provider_platform_id IS NULL
  AND provider_mirror_platform_id IS NULL AND agent_session_id IS NULL
  AND package_version_id IS NULL AND email_outbox_item_id IS NULL;

DROP INDEX IF EXISTS index_object_store_refs_on_workspace_id;
ALTER TABLE object_store_refs DROP COLUMN IF EXISTS workspace_id;

ALTER TABLE run_nodes DROP COLUMN IF EXISTS plan_dependency_lock_file_object_store_key;

ALTER TABLE workspaces DROP COLUMN IF EXISTS dependency_lock_file_precedence;
ALTER TABLE groups DROP COLUMN IF EXISTS dependency_lock_file_precedence;

ALTER TABLE workspaces DROP COLUMN IF EXISTS dependency_lock_file_object_store_key;
