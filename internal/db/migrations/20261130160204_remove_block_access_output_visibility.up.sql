UPDATE groups SET output_visibility = 'direct_group_only' WHERE output_visibility = 'block_access';
UPDATE workspaces SET output_visibility = 'direct_group_only' WHERE output_visibility = 'block_access';
