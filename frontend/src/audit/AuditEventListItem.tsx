import ChevronRightIcon from '@mui/icons-material/ChevronRight';
import AdminModeIcon from '@mui/icons-material/AdminPanelSettingsOutlined';
import EventIcon from '@mui/icons-material/EventNoteOutlined';
import RoleChangeIcon from '@mui/icons-material/HowToRegOutlined';
import LoginIcon from '@mui/icons-material/Login';
import { alpha, Box, ButtonBase, Chip, SvgIconProps, Tooltip, Typography } from '@mui/material';
import graphql from 'babel-plugin-relay/macro';
import moment from 'moment';
import { ComponentType } from 'react';
import { useFragment } from 'react-relay/hooks';
import Link from '../routes/Link';
import {
    AnnouncementIcon,
    AuditIcon,
    CleanupPolicyIcon,
    FederatedRegistryIcon,
    GroupIcon,
    JobIcon,
    KeyIcon,
    ManagedIdentityIcon,
    MemberIcon,
    RoleIcon,
    RunIcon,
    RunnerIcon,
    ServiceAccountIcon,
    SettingsIcon,
    StateVersionIcon,
    TeamIcon,
    TerraformIcon,
    UserIcon,
    VariableIcon,
    VCSProviderIcon,
    WorkspaceIcon,
} from '../common/Icons';
import AuditEventActor from './AuditEventActor';
import { AuditEventLazyCard } from './AuditEventCard';
import { useAuditEventSummaryChange } from './AuditEventDetails';
import AuditLogLabel from './AuditLogLabel';
import { eventTitle } from './auditEventSummary';
import { AuditEventListItemFragment_event$data, AuditEventListItemFragment_event$key } from './__generated__/AuditEventListItemFragment_event.graphql';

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

// A value that ends in an ellipsis when its box is too narrow for it.
const ellipsis = { minWidth: 0, overflow: 'hidden', textOverflow: 'ellipsis' } as const;

// Hidden from view but read by screen readers.
const visuallyHidden = { position: 'absolute', width: '1px', height: '1px', overflow: 'hidden', clip: 'rect(0 0 0 0)', whiteSpace: 'nowrap' } as const;

// Icons for the actions and resource types an event's row can name.
const ACTION_ICONS: Record<string, ComponentType<SvgIconProps>> = {
    'namespace_membership.update': RoleChangeIcon,
    'user.admin_mode_activate': AdminModeIcon,
    'user.admin_mode_deactivate': AdminModeIcon,
};

const CATEGORY_ICONS: Record<string, ComponentType<SvgIconProps>> = {
    announcement: AnnouncementIcon,
    asym_signing_key: KeyIcon,
    audit_log: AuditIcon,
    cleanup_policy: CleanupPolicyIcon,
    configuration_version: StateVersionIcon,
    email_suppression: SettingsIcon,
    federated_registry: FederatedRegistryIcon,
    gpg_key: KeyIcon,
    group: GroupIcon,
    job: JobIcon,
    maintenance_mode: SettingsIcon,
    managed_identity: ManagedIdentityIcon,
    managed_identity_access_rule: ManagedIdentityIcon,
    namespace_membership: MemberIcon,
    package: TerraformIcon,
    package_version: TerraformIcon,
    policy: AuditIcon,
    resource_limit: SettingsIcon,
    role: RoleIcon,
    run: RunIcon,
    run_gate: RunIcon,
    runner: RunnerIcon,
    runner_session: RunnerIcon,
    scim_token: KeyIcon,
    service_account: ServiceAccountIcon,
    state_version: StateVersionIcon,
    team: TeamIcon,
    terraform_module: TerraformIcon,
    terraform_module_attestation: TerraformIcon,
    terraform_module_version: TerraformIcon,
    terraform_provider: TerraformIcon,
    terraform_provider_platform: TerraformIcon,
    terraform_provider_platform_mirror: TerraformIcon,
    terraform_provider_version: TerraformIcon,
    terraform_provider_version_mirror: TerraformIcon,
    user: UserIcon,
    user_session: UserIcon,
    variable: VariableIcon,
    vcs_provider: VCSProviderIcon,
    workspace: WorkspaceIcon,
    workspace_role_binding: RoleIcon,
    workspace_vcs_provider_link: VCSProviderIcon,
};

function actionIcon(action: string): ComponentType<SvgIconProps> {
    const [category, verb] = action.split('.');
    return ACTION_ICONS[action] ?? (verb === 'login' ? LoginIcon : CATEGORY_ICONS[category]) ?? EventIcon;
}

// AuditEventActionIcon is an action's icon in a tinted square, red for a failure and grey otherwise.
export function AuditEventActionIcon({ action, tone, size = 26 }: { action: string, tone: 'error' | 'neutral', size?: number }) {
    const Icon = actionIcon(action);
    return (
        <Box component="span" sx={theme => {
            const color = tone === 'error' ? theme.palette.error.main : theme.palette.text.secondary;
            return {
                display: 'inline-flex',
                alignItems: 'center',
                justifyContent: 'center',
                flexShrink: 0,
                width: size,
                height: size,
                borderRadius: '6px',
                color,
                bgcolor: alpha(color, 0.14),
            };
        }}>
            <Icon sx={{ fontSize: Math.round(size * 0.6) }} />
        </Box>
    );
}

// NamespacePath shows the namespace an event happened in, as the home page's run list shows a workspace: in a row,
// a path deeper than three levels is collapsed to its root and last segment, with the whole path in a tooltip. It
// links to the namespace's current path, and is plain text when the namespace was deleted or can't be viewed.
function NamespacePath({ path, currentPath, type, collapse }: { path: string, currentPath: string | null | undefined, type: string | null | undefined, collapse: boolean }) {
    const segments = path.split('/');
    const formatted = collapse && segments.length > 3 ? `${segments[0]} / ... / ${segments[segments.length - 1]}` : path;
    const sx = { wordWrap: 'break-word', minWidth: 0 } as const;
    const Icon = type === 'GROUP' ? GroupIcon : type === 'WORKSPACE' ? WorkspaceIcon : null;

    return (
        <Box component="span" sx={{ display: 'inline-flex', alignItems: 'center', gap: 0.5, minWidth: 0 }}>
            {/* The event page's heading line is spaced tighter than a row. */}
            {Icon && <Icon aria-hidden="true" sx={{ fontSize: 16, color: 'text.secondary', flexShrink: 0, mr: collapse ? 0.5 : 0 }} />}
            <Tooltip placement="top" title={formatted !== path ? path : ''}>
                {currentPath
                    ? <Link to={`/groups/${currentPath}`} variant="body2" color="textSecondary" onClick={e => e.stopPropagation()} sx={sx}>
                        {formatted}
                    </Link>
                    : <Typography variant="body2" component="span" color="textSecondary" sx={sx}>{formatted}</Typography>}
            </Tooltip>
        </Box>
    );
}

// useAuditEventItem reads what an event's row shows, which its own page also heads with: when, who, what and where,
// and the change the row shows. What its card shows is loaded when it's opened.
export function useAuditEventItem(fragmentRef: AuditEventListItemFragment_event$key) {
    const data = useFragment<AuditEventListItemFragment_event$key>(graphql`
        fragment AuditEventListItemFragment_event on AuditEvent {
            id
            occurredAt
            action
            adminMode
            namespacePathSnapshot
            currentNamespacePath
            namespaceType
            auditLog {
                systemLog
                rootGroup {
                    name
                }
            }
            outcome {
                result
            }
            details {
                ...AuditEventDetailsFragment_summary
            }
            actor {
                type
                ...AuditEventActorFragment_actor
            }
        }
    `, fragmentRef);

    const change = useAuditEventSummaryChange(data.details);

    return { data, change };
}

// AuditEventOutcomeChip flags an event whose action failed or was denied, beside its title.
export function AuditEventOutcomeChip({ result }: { result: string }) {
    return result === 'SUCCESS' ? null : <Chip size="xs" variant="outlined" color="error" label={result === 'DENIED' ? 'denied' : 'failed'} />;
}

// AuditEventLocation says where an event happened: its namespace or, for an event with none, such as a sign-in to
// the system, its log. collapse shortens a deep namespace path to fit a row.
export function AuditEventLocation({ data, collapse = true }: { data: AuditEventListItemFragment_event$data, collapse?: boolean }) {
    return data.namespacePathSnapshot
        ? <NamespacePath path={data.namespacePathSnapshot} currentPath={data.currentNamespacePath} type={data.namespaceType} collapse={collapse} />
        : <AuditLogLabel systemLog={data.auditLog?.systemLog ?? false} groupName={data.auditLog?.rootGroup?.name ?? null} />;
}

// AuditEventListItem is one row of the event table: its time, actor, what happened and where, which expands into
// the event's card. The event's title is the row's expand button; clicking anywhere else on the row does the same,
// except on its links.
function AuditEventListItem({ fragmentRef, expanded, timeFormat, onToggle }: Props) {
    const { data, change: summaryChange } = useAuditEventItem(fragmentRef);
    const title = eventTitle(data.action, data.outcome.result);
    const change = data.outcome.result === 'SUCCESS' ? summaryChange : undefined;
    const failed = data.outcome.result !== 'SUCCESS';
    const eventNamespacePaths = [data.namespacePathSnapshot, data.currentNamespacePath];

    return (
        <Box component="li" sx={{ listStyle: 'none', borderBottom: 1, borderColor: 'divider', '&:last-of-type': { borderBottom: 0 }, ...(expanded && { bgcolor: 'background.paper' }) }}>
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
                    // An open row and its card share the paper color, so the pair reads as one block.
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
                        <AuditEventActor fragmentRef={data.actor} variant="avatar" size={26} eventNamespacePaths={eventNamespacePaths} />
                    </Box>
                    <Typography variant="body2" component="span" sx={{ display: 'flex', minWidth: 0 }}>
                        <AuditEventActor fragmentRef={data.actor} variant="row" eventNamespacePaths={eventNamespacePaths} />
                    </Typography>
                    {data.adminMode && <Box component="span" sx={visuallyHidden}>, in admin mode</Box>}
                </Box>

                <Box component="span" sx={{ display: 'flex', alignItems: 'center', gap: 1.25, minWidth: 0 }}>
                    <AuditEventActionIcon action={data.action} tone={failed ? 'error' : 'neutral'} />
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
                            maxWidth: '100%',
                            textAlign: 'left',
                            borderRadius: 0.5,
                            '&.Mui-focusVisible': { outline: 2, outlineColor: 'primary.main', outlineOffset: 2 },
                        }}
                    >
                        {/* The title and change are held to the column's width, so a long one ends in an ellipsis. */}
                        <Box component="span" sx={{ display: 'flex', alignItems: 'center', gap: 1, minWidth: 0, maxWidth: '100%' }}>
                            <Typography variant="body2" component="span" noWrap sx={{ fontWeight: 600, minWidth: 0 }}>{title}</Typography>
                            <Box component="span" sx={{ display: 'inline-flex', flexShrink: 0 }}>
                                <AuditEventOutcomeChip result={data.outcome.result} />
                            </Box>
                        </Box>
                        {change && <Box component="span" sx={{ display: 'flex', alignItems: 'center', gap: 1, minWidth: 0, maxWidth: '100%' }}>
                            <Box component="span" title={`${change.from} → ${change.to}`} sx={{
                                display: 'inline-flex',
                                alignItems: 'center',
                                gap: 0.75,
                                minWidth: 0,
                                maxWidth: '100%',
                                px: 1,
                                border: 1,
                                borderColor: 'divider',
                                borderRadius: 999,
                                typography: 'caption',
                                whiteSpace: 'nowrap',
                            }}>
                                <Box component="span" sx={{ color: 'text.secondary', ...ellipsis }}>{change.from}</Box>
                                <Box component="span" aria-label="to" sx={{ color: 'text.secondary', flexShrink: 0 }}>→</Box>
                                <Box component="span" sx={{ color: 'primary.main', fontWeight: 600, ...ellipsis }}>{change.to}</Box>
                            </Box>
                        </Box>}
                    </ButtonBase>
                </Box>

                <Box component="span" sx={{ display: 'flex', minWidth: 0 }}>
                    <AuditEventLocation data={data} />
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
                <AuditEventLazyCard eventId={data.id} />
            </Box>}
        </Box>
    );
}

export default AuditEventListItem;
