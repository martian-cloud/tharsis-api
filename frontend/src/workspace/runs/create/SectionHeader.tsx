import { Box, Divider, Typography } from '@mui/material';
import { ReactNode } from 'react';

interface Props {
    title: ReactNode
    // One line under the title saying what the section is for.
    description?: ReactNode
    // Highlights the description, for example when the section has errors.
    descriptionColor?: string
    // A control on the right of the title, such as a Show/Hide button.
    action?: ReactNode
    // Defaults to true. A collapsible section hides it while collapsed.
    divider?: boolean
}

// SectionHeader is the heading used by every section of the create run form: the title, an optional
// description, then a divider (unless hidden), so all sections look the same.
function SectionHeader({ title, description, descriptionColor, action, divider = true }: Props) {
    return (
        <>
            <Box sx={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', gap: 2 }}>
                <Typography variant="subtitle1" component="div" gutterBottom>{title}</Typography>
                {action && <Box sx={{ mb: 0.5 }}>{action}</Box>}
            </Box>
            {description && <Typography variant="subtitle2" component="div" color={descriptionColor ?? 'textSecondary'} gutterBottom>
                {description}
            </Typography>}
            {divider && <Divider sx={{ opacity: 0.6 }} />}
        </>
    );
}

export default SectionHeader
