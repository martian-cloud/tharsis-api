import { Box, Tooltip, Typography } from '@mui/material';

interface Props {
    // systemLog is set for the system log, which has no group.
    systemLog: boolean
    // groupName is the log's root group, or null when the group is deleted or hidden from the caller.
    groupName: string | null
    // recordedRoot is the root of the event's recorded namespace path, named in place of a missing group.
    recordedRoot?: string | null
}

// AuditLogLabel names the log an event is in, as a small outlined pill: System for the system log, the group's
// name for a root group's log. A log whose group is gone or hidden is named by the root of the event's recorded
// path, muted, since the name is the one the event was written with rather than a live group.
function AuditLogLabel({ systemLog, groupName, recordedRoot }: Props) {
    const name = systemLog ? 'System' : groupName ?? recordedRoot ?? null;
    if (!name) {
        return null;
    }

    const recorded = !systemLog && !groupName;
    const tooltip = systemLog
        ? 'Recorded in the system log'
        : recorded
            ? `Recorded in ${name}'s audit log. The group was deleted or you can't view it.`
            : `Recorded in ${name}'s audit log`;

    return (
        <Tooltip title={tooltip}>
            <Box
                component="span"
                sx={{
                    display: 'inline-flex',
                    alignItems: 'center',
                    maxWidth: 200,
                    minWidth: 0,
                    px: 0.75,
                    py: 0.25,
                    border: 1,
                    borderColor: 'divider',
                    borderRadius: 1,
                    color: recorded ? 'text.disabled' : 'text.secondary',
                    verticalAlign: 'middle',
                }}
            >
                <Typography
                    variant="caption"
                    component="span"
                    noWrap
                    sx={{ lineHeight: 1.4, fontStyle: recorded ? 'italic' : undefined, color: 'inherit' }}
                >
                    {name}
                </Typography>
            </Box>
        </Tooltip>
    );
}

export default AuditLogLabel;
