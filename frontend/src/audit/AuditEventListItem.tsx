import ChevronRightIcon from '@mui/icons-material/ChevronRight';
import AdminModeIcon from '@mui/icons-material/AdminPanelSettingsOutlined';
import EventIcon from '@mui/icons-material/EventNoteOutlined';
import RoleChangeIcon from '@mui/icons-material/HowToRegOutlined';
import LoginIcon from '@mui/icons-material/Login';
import { alpha, Box, ButtonBase, Chip, SvgIconProps, Tooltip, Typography } from '@mui/material';
import graphql from 'babel-plugin-relay/macro';
import moment from 'moment';
import { ComponentType, useMemo } from 'react';
import { useFragment } from 'react-relay/hooks';
import Link from '../routes/Link';
import { AuditIcon, GroupIcon, ServiceAccountIcon, TeamIcon, WorkspaceIcon } from '../common/Icons';
import AuditEventActor from './AuditEventActor';
import AuditEventCard from './AuditEventCard';
import { useAuditEventDetails } from './AuditEventDetails';
import { parseCanonicalJson } from './AuditEventField';
import AuditLogLabel from './AuditLogLabel';
import { eventTitle } from './auditEventSummary';
import { AuditEventListItemFragment_event$key } from './__generated__/AuditEventListItemFragment_event.graphql';

// AuditEventTimeFormat is how the event table shows times: in the viewer's time zone, the time in UTC, or the full
// UTC date and time as ISO 8601.
export type AuditEventTimeFormat = 'local' | 'utc' | 'utcFull';

// formatEventTime shows an event's time in one of the table's time formats.
function formatEventTime(time: string, format: AuditEventTimeFormat): string {
    switch (format) {
        case 'utc':
            return moment.utc(time).format('HH:mm:ss');
        case 'utcFull':
            return moment.utc(time).format('YYYY-MM-DDTHH:mm:ss[Z]');
        default:
            return moment(time).format('h:mm:ss A');
    }
}

// auditEventColumns is the event table's grid: time, actor, event, namespace and the expand arrow. The time column
// widens for a full date and time.
export const auditEventColumns = (format: AuditEventTimeFormat) =>
    `${format === 'utcFull' ? '176px' : '96px'} minmax(240px, 300px) minmax(0, 1.4fr) minmax(0, 1fr) 20px`;

interface Props {
    fragmentRef: AuditEventListItemFragment_event$key
    expanded: boolean
    timeFormat: AuditEventTimeFormat
    onToggle: () => void
}

// Hidden from view but read by screen readers.
const visuallyHidden = { position: 'absolute', width: '1px', height: '1px', overflow: 'hidden', clip: 'rect(0 0 0 0)', whiteSpace: 'nowrap' } as const;

// Icons for the actions and resource types an event's row can name.
const ACTION_ICONS: Record<string, ComponentType<SvgIconProps>> = {
    'namespace_membership.update': RoleChangeIcon,
    'user.admin_mode_activate': AdminModeIcon,
    'user.admin_mode_deactivate': AdminModeIcon,
};

const CATEGORY_ICONS: Record<string, ComponentType<SvgIconProps>> = {
    audit_log: AuditIcon,
    group: GroupIcon,
    workspace: WorkspaceIcon,
    service_account: ServiceAccountIcon,
    team: TeamIcon,
};

function actionIcon(action: string): ComponentType<SvgIconProps> {
    const [category, verb] = action.split('.');
    return ACTION_ICONS[action] ?? (verb === 'login' ? LoginIcon : CATEGORY_ICONS[category]) ?? EventIcon;
}

// NamespacePath shows the namespace an event happened in, as the home page's run list shows a workspace: a path
// deeper than three levels is collapsed to its root and last segment, with the whole path in a tooltip. It links
// to the namespace's current path, and is plain text when the namespace was deleted or can't be viewed.
function NamespacePath({ path, currentPath }: { path: string, currentPath: string | null | undefined }) {
    const segments = path.split('/');
    const formatted = segments.length > 3 ? `${segments[0]} / ... / ${segments[segments.length - 1]}` : path;
    const sx = { wordWrap: 'break-word', minWidth: 0 } as const;

    return (
        <Tooltip placement="top" title={formatted !== path ? path : ''}>
            {currentPath
                ? <Link to={`/groups/${currentPath}`} variant="body2" color="textSecondary" onClick={e => e.stopPropagation()} sx={sx}>
                    {formatted}
                </Link>
                : <Typography variant="body2" component="span" color="textSecondary" sx={sx}>{formatted}</Typography>}
        </Tooltip>
    );
}

// AuditEventListItem is one row of the event table: its time, actor, what happened and where, which expands into
// the event's card. The event's title is the row's expand button; clicking anywhere else on the row does the same,
// except on its links.
function AuditEventListItem({ fragmentRef, expanded, timeFormat, onToggle }: Props) {
    const data = useFragment<AuditEventListItemFragment_event$key>(graphql`
        fragment AuditEventListItemFragment_event on AuditEvent {
            id
            auditLog {
                id
                systemLog
                publishedSize
                publishedAt
                rootGroup {
                    name
                }
            }
            logIndex
            occurredAt
            sequencedAt
            action
            authMethod
            adminMode
            namespacePathSnapshot
            currentNamespacePath
            details {
                ...AuditEventDetailsFragment_details
            }
            canonicalJson
            eventHash
            outcome {
                result
                reason
            }
            targets {
                type
                resourceId
                name
                groupPath
            }
            request {
                id
                ip
                userAgent
            }
            actor {
                type
                principalId
                ...AuditEventActorFragment_actor
            }
        }
    `, fragmentRef);

    const event = useMemo(() => parseCanonicalJson(data.canonicalJson), [data.canonicalJson]);

    const details = useAuditEventDetails(data.details, event?.details);
    const title = eventTitle(data.action, data.outcome.result);
    const change = data.outcome.result === 'SUCCESS' ? details.changes[0] : undefined;
    const failed = data.outcome.result !== 'SUCCESS';
    const Icon = actionIcon(data.action);

    return (
        <Box component="li" sx={{ listStyle: 'none', borderBottom: 1, borderColor: 'divider', '&:last-of-type': { borderBottom: 0 } }}>
            <Box
                onClick={onToggle}
                sx={{
                    display: 'grid',
                    gridTemplateColumns: auditEventColumns(timeFormat),
                    columnGap: 2,
                    alignItems: 'center',
                    width: '100%',
                    // Every row is as tall as one with a change under its title, so rows line up whatever they show.
                    minHeight: 70,
                    px: 2,
                    py: 1.5,
                    cursor: 'pointer',
                    // An open row isn't filled: its turned chevron and the card under it show it's open.
                    '&:hover': { bgcolor: 'action.hover' },
                }}
            >
                <Typography variant="body2" component="span" color="textSecondary" sx={{ fontVariantNumeric: 'tabular-nums' }}>
                    {formatEventTime(data.occurredAt, timeFormat)}
                </Typography>

                <Box component="span" sx={{ display: 'flex', alignItems: 'center', gap: 1.25, minWidth: 0 }}>
                    <Box component="span" sx={theme => ({
                        display: 'inline-flex',
                        flexShrink: 0,
                        borderRadius: data.actor.type === 'USER' ? '50%' : '6px',
                        // The ring flags an action authorized by admin mode rather than by a role.
                        boxShadow: data.adminMode ? `0 0 0 2px ${theme.palette.background.default}, 0 0 0 4px ${theme.palette.warning.main}` : undefined,
                    })}>
                        <AuditEventActor fragmentRef={data.actor} variant="avatar" size={26} />
                    </Box>
                    <Typography variant="body2" component="span" sx={{ display: 'flex', minWidth: 0 }}>
                        <AuditEventActor fragmentRef={data.actor} variant="row" />
                    </Typography>
                    {data.adminMode && <Box component="span" sx={visuallyHidden}>, in admin mode</Box>}
                </Box>

                <Box component="span" sx={{ display: 'flex', alignItems: 'center', gap: 1.25, minWidth: 0 }}>
                    <Box component="span" sx={theme => {
                        const color = failed ? theme.palette.error.main : change ? theme.palette.primary.main : theme.palette.text.secondary;
                        return {
                            display: 'inline-flex',
                            alignItems: 'center',
                            justifyContent: 'center',
                            flexShrink: 0,
                            width: 26,
                            height: 26,
                            borderRadius: '6px',
                            color,
                            bgcolor: alpha(color, 0.14),
                        };
                    }}>
                        <Icon sx={{ fontSize: 16 }} />
                    </Box>
                    <ButtonBase
                        aria-expanded={expanded}
                        onClick={e => {
                            e.stopPropagation();
                            onToggle();
                        }}
                        sx={{
                            display: 'flex',
                            flexDirection: 'column',
                            alignItems: 'flex-start',
                            gap: 0.5,
                            minWidth: 0,
                            textAlign: 'left',
                            borderRadius: 0.5,
                            '&.Mui-focusVisible': { outline: 2, outlineColor: 'primary.main', outlineOffset: 2 },
                        }}
                    >
                        <Box component="span" sx={{ display: 'flex', alignItems: 'center', gap: 1, minWidth: 0 }}>
                            <Typography variant="body2" component="span" noWrap sx={{ fontWeight: 600 }}>{title}</Typography>
                            {failed && <Chip size="xs" variant="outlined" color="error" label={data.outcome.result === 'DENIED' ? 'denied' : 'failed'} />}
                        </Box>
                        {change && <Box component="span" sx={{ display: 'flex', alignItems: 'center', gap: 1, minWidth: 0 }}>
                            <Box component="span" sx={{
                                display: 'inline-flex',
                                alignItems: 'center',
                                gap: 0.75,
                                flexShrink: 0,
                                px: 1,
                                border: 1,
                                borderColor: 'divider',
                                borderRadius: 999,
                                typography: 'caption',
                                whiteSpace: 'nowrap',
                            }}>
                                <Box component="span" sx={{ color: 'text.secondary' }}>{change.from}</Box>
                                <Box component="span" aria-label="to" sx={{ color: 'text.secondary' }}>→</Box>
                                <Box component="span" sx={{ color: 'primary.main', fontWeight: 600 }}>{change.to}</Box>
                            </Box>
                        </Box>}
                    </ButtonBase>
                </Box>

                <Box component="span" sx={{ display: 'flex', minWidth: 0 }}>
                    {data.namespacePathSnapshot
                        ? <NamespacePath path={data.namespacePathSnapshot} currentPath={data.currentNamespacePath} />
                        // An event with no namespace, such as a sign-in to the system, is named by its log.
                        : <AuditLogLabel
                            systemLog={data.auditLog?.systemLog ?? false}
                            groupName={data.auditLog?.rootGroup?.name ?? null}
                        />}
                </Box>
                <ChevronRightIcon
                    aria-hidden="true"
                    sx={{
                        fontSize: 20,
                        color: 'text.secondary',
                        transition: theme => theme.transitions.create('transform', { duration: theme.transitions.duration.shortest }),
                        transform: expanded ? 'rotate(90deg)' : 'none',
                    }}
                />
            </Box>
            {expanded && <Box sx={{ px: 2, pb: 2 }}>
                <AuditEventCard data={data} details={details} event={event} />
            </Box>}
        </Box>
    );
}

export default AuditEventListItem;
