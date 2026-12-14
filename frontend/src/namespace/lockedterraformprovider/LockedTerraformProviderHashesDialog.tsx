import { Box, Button, CircularProgress, Dialog, DialogActions, DialogContent, DialogTitle, Typography } from '@mui/material';
import graphql from 'babel-plugin-relay/macro';
import { Suspense } from 'react';
import { useLazyLoadQuery } from 'react-relay/hooks';
import CopyButton from '../../common/CopyButton';
import { monoFontFamily } from '../../common/DataTableCell';
import { LockedTerraformProviderHashesDialogQuery } from './__generated__/LockedTerraformProviderHashesDialogQuery.graphql';

function Hashes({ providerId }: { providerId: string }) {
    const data = useLazyLoadQuery<LockedTerraformProviderHashesDialogQuery>(graphql`
        query LockedTerraformProviderHashesDialogQuery($id: String!) {
            node(id: $id) {
                ... on LockedTerraformProvider {
                    hashes
                }
            }
        }
    `, { id: providerId }, { fetchPolicy: 'store-and-network' });

    const hashes = data.node?.hashes ?? [];
    if (hashes.length === 0) {
        return <Typography color="textSecondary">The lock file records no digests for this provider.</Typography>;
    }

    return (
        <Box>
            {hashes.map(hash => (
                <Box key={hash} sx={{ display: 'flex', alignItems: 'center', gap: 1, py: 0.25 }}>
                    <Typography variant="body2" sx={{ fontFamily: monoFontFamily, wordBreak: 'break-all', flex: 1 }}>{hash}</Typography>
                    <CopyButton data={hash} toolTip="Copy digest" size="small" />
                </Box>
            ))}
        </Box>
    );
}

interface Props {
    providerId: string
    source: string
    version: string
    onClose: () => void
}

// LockedTerraformProviderHashesDialog shows the package digests the workspace's lock file records for one provider.
function LockedTerraformProviderHashesDialog({ providerId, source, version, onClose }: Props) {
    return (
        <Dialog open fullWidth maxWidth="md" onClose={onClose}>
            <DialogTitle>
                Digests
                <Typography variant="body2" color="textSecondary" sx={{ fontFamily: monoFontFamily }}>{source} {version}</Typography>
            </DialogTitle>
            <DialogContent>
                <Suspense fallback={<Box sx={{ display: 'flex', justifyContent: 'center', py: 2 }}><CircularProgress size={24} /></Box>}>
                    <Hashes providerId={providerId} />
                </Suspense>
            </DialogContent>
            <DialogActions>
                <Button color="inherit" onClick={onClose}>Close</Button>
            </DialogActions>
        </Dialog>
    );
}

export default LockedTerraformProviderHashesDialog;
