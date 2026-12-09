import { MenuItem, TextField, Typography } from '@mui/material';
import graphql from 'babel-plugin-relay/macro';
import { useLazyLoadQuery } from 'react-relay/hooks';
import { TerraformVersionSelectQuery } from './__generated__/TerraformVersionSelectQuery.graphql';

interface Props {
    // Empty string means "use the workspace default".
    value: string
    workspaceVersion: string
    onChange: (version: string) => void
}

function TerraformVersionSelect({ value, workspaceVersion, onChange }: Props) {
    const data = useLazyLoadQuery<TerraformVersionSelectQuery>(graphql`
        query TerraformVersionSelectQuery {
            terraformCLIVersions {
                versions
            }
        }`, {}, { fetchPolicy: 'store-or-network' });

    const versions = data.terraformCLIVersions?.versions ?? [];
    const latest = versions[versions.length - 1];

    return (
        <TextField
            select
            size="small"
            sx={{ width: 300, maxWidth: '100%' }}
            value={value}
            // The setting row shows the name. displayEmpty shows "Workspace default (…)" for the empty value.
            slotProps={{
                htmlInput: { 'aria-label': 'Terraform version' },
                select: { displayEmpty: true },
            }}
            onChange={event => onChange(event.target.value)}
        >
            <MenuItem value="">Workspace default ({workspaceVersion})</MenuItem>
            {/* The API lists versions oldest first, so the list is reversed to show the newest first. */}
            {[...versions].reverse().map(version =>
                <MenuItem key={version} value={version}>
                    {version}
                    {version === latest && <Typography component="span" variant="caption" color="textSecondary" sx={{ ml: 1 }}>latest</Typography>}
                    {version === workspaceVersion && <Typography component="span" variant="caption" color="textSecondary" sx={{ ml: 1 }}>workspace</Typography>}
                </MenuItem>)}
        </TextField>
    );
}

export default TerraformVersionSelect
