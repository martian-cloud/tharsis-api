import { Avatar, AvatarProps } from '@mui/material';
import { forwardRef } from 'react';

export type NamespaceAvatarSize = 'xs' | 'sm' | 'md' | 'lg';

const SIZES: Record<NamespaceAvatarSize, { box: number; twoLetterFontSize: number }> = {
    xs: { box: 24, twoLetterFontSize: 11 },
    sm: { box: 28, twoLetterFontSize: 12 },
    md: { box: 32, twoLetterFontSize: 14 },
    lg: { box: 56, twoLetterFontSize: 22 },
};

// namespaceBoxSize is the footprint of a namespace's avatar or icon at a size, so rows line up whichever they show.
export const namespaceBoxSize = (size: NamespaceAvatarSize) => SIZES[size].box;

// getNamespaceInitials returns the first letter of the first two '-' or '_' separated segments of
// a name (prod-network => PN), or just the first letter when the name has a single segment.
export function getNamespaceInitials(name: string): string {
    return name
        .split(/[-_]/)
        .filter(segment => segment.length > 0)
        .slice(0, 2)
        .map(segment => segment[0].toUpperCase())
        .join('');
}

interface Props extends Omit<AvatarProps, 'children' | 'variant'> {
    name: string;
    size?: NamespaceAvatarSize;
}

// NamespaceAvatar stands for a group or workspace on its own page: a rounded avatar with the initials of its name. Groups and workspaces look the same; the page around it says which it is.
const NamespaceAvatar = forwardRef<HTMLDivElement, Props>(function NamespaceAvatar(
    { name, size = 'md', sx, ...avatarProps },
    ref
) {
    const { box, twoLetterFontSize } = SIZES[size];
    const initials = getNamespaceInitials(name);

    return (
        <Avatar
            ref={ref}
            variant="rounded"
            {...avatarProps}
            sx={[
                {
                    width: box,
                    height: box,
                    flexShrink: 0,
                    bgcolor: 'avatar.default',
                    ...(initials.length > 1 && { fontSize: twoLetterFontSize, fontWeight: 600, letterSpacing: '-0.5px' }),
                },
                ...(Array.isArray(sx) ? sx : [sx]),
            ]}
        >
            {initials}
        </Avatar>
    );
});

export default NamespaceAvatar;
