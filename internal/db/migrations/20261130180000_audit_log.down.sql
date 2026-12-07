-- Restore asym_signing_keys to its state after 20261105170000_add_asym_signing_key_usage, which owns key_usage and
-- so keeps it. Checkpoint keys and decommissioned rows are removed first: the restored unique index allows only one
-- active key in total, and the older code expects retired rows to have been deleted. Removing a checkpoint key's
-- row leaves its KMS key in place.
DELETE FROM asym_signing_keys WHERE key_usage <> 'jws' OR status = 'decommissioned';
DROP INDEX IF EXISTS index_asym_signing_keys_on_key_usage_status;
CREATE UNIQUE INDEX IF NOT EXISTS index_asym_signing_keys_on_status ON asym_signing_keys (status)
    WHERE (status = 'active' OR status = 'creating');
ALTER TABLE asym_signing_keys
    DROP COLUMN IF EXISTS activated_at,
    DROP COLUMN IF EXISTS decommissioning_at,
    DROP COLUMN IF EXISTS decommissioned_at;

DROP TABLE IF EXISTS audit_pii_keys;
DROP TABLE IF EXISTS intermediate_data_keys;
DROP FUNCTION IF EXISTS analyze_partitioned_table(text);
DROP FUNCTION IF EXISTS expire_partitions(text, integer);
DROP FUNCTION IF EXISTS ensure_partitions(text, integer);
DROP FUNCTION IF EXISTS managed_partitioned_table(text);
DROP FUNCTION IF EXISTS managed_partitioned_tables();
-- Dropping a partitioned table drops its partitions.
DROP TABLE IF EXISTS audit_event_lineage;
DROP TABLE IF EXISTS audit_events;
DROP TABLE IF EXISTS audit_event_outbox;
DROP FUNCTION IF EXISTS notify_audit_event_outbox_insert();
DROP TABLE IF EXISTS audit_logs;
