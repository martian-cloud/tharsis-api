import { Box, BoxProps } from '@mui/material';
import { forwardRef } from 'react';
import { GroupIcon, WorkspaceIcon } from './Icons';
import { namespaceBoxSize, NamespaceAvatarSize } from './NamespaceAvatar';

interface Props extends Omit<BoxProps, 'children'> {
    type: 'group' | 'workspace';
    size?: NamespaceAvatarSize;
}

// NamespaceIcon marks a namespace as a group or a workspace, in list rows and its navigation drawer's header, as
// other resources are marked by type. The name beside it says which one; NamespaceAvatar is for a namespace's own
// page, where it stands for the namespace. It takes the avatar's footprint, so rows line up either way.
const NamespaceIcon = forwardRef<HTMLDivElement, Props>(function NamespaceIcon({ type, size = 'md', sx, ...boxProps }, ref) {
    const box = namespaceBoxSize(size);
    const Icon = type === 'group' ? GroupIcon : WorkspaceIcon;

    return (
        <Box
            ref={ref}
            {...boxProps}
            sx={[
                { display: 'inline-flex', alignItems: 'center', justifyContent: 'center', width: box, height: box, flexShrink: 0, color: 'text.secondary' },
                ...(Array.isArray(sx) ? sx : [sx]),
            ]}
        >
            <Icon sx={{ fontSize: Math.round(box * 0.7) }} />
        </Box>
    );
});

export default NamespaceIcon;
