import DigestsIcon from '@mui/icons-material/Tag';
import { Box, Button, Paper, SxProps, Theme, Typography, useMediaQuery, useTheme } from '@mui/material';
import { ReactNode } from 'react';
import { monoFontFamily } from '../../common/DataTableCell';

// The shared look of the group inventory and the workspace's Providers tab.

interface FrameProps {
    children: ReactNode
    sx?: SxProps<Theme>
}

// LockedTerraformProviderTableFrame borders a ResponsiveTable of providers. Below md the table shows cards,
// which have their own borders, so the frame steps aside.
export function LockedTerraformProviderTableFrame({ children, sx }: FrameProps) {
    const theme = useTheme();
    const cards = useMediaQuery(theme.breakpoints.down('md'));

    return (
        <Paper variant="outlined" sx={[
            cards ? { border: 0, bgcolor: 'transparent' } : { overflow: 'hidden', bgcolor: 'background.default' },
            {
                '& thead th': {
                    bgcolor: 'action.hover',
                    py: 1.25,
                    fontSize: 12,
                    fontWeight: 500,
                    letterSpacing: '0.04em',
                    textTransform: 'uppercase',
                    color: 'text.secondary',
                },
            },
            ...(Array.isArray(sx) ? sx : [sx]),
        ]}>
            {children}
        </Paper>
    );
}

interface SourceProps {
    namespace: string
    type: string
    hostname: string
}

// LockedTerraformProviderSource leads with namespace/type, which is how people name a provider, and puts the
// registry under it.
export function LockedTerraformProviderSource({ namespace, type, hostname }: SourceProps) {
    return (
        <Box sx={{ minWidth: 0 }}>
            <Typography variant="body2" sx={{ fontWeight: 500, wordBreak: 'break-word' }}>{namespace}/{type}</Typography>
            <Typography variant="caption" color="textSecondary" sx={{ fontFamily: monoFontFamily }}>{hostname}</Typography>
        </Box>
    );
}

interface VersionProps {
    version: string
    onShowDigests: () => void
}

// LockedTerraformProviderVersion shows the locked version and a button that opens its package digests.
export function LockedTerraformProviderVersion({ version, onShowDigests }: VersionProps) {
    return (
        <Box sx={{ display: 'flex', alignItems: 'center', gap: 1 }}>
            <Box component="span" sx={{ fontFamily: monoFontFamily, fontSize: 13, px: 1, py: 0.25, borderRadius: 3, bgcolor: 'action.selected' }}>
                {version}
            </Box>
            <Button
                size="small"
                color="inherit"
                aria-haspopup="dialog"
                startIcon={<DigestsIcon />}
                sx={{ textTransform: 'none', fontSize: 12, minWidth: 0, px: 1, color: 'text.secondary' }}
                onClick={onShowDigests}
            >
                Digests
            </Button>
        </Box>
    );
}
