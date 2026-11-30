import BlockIcon from '@mui/icons-material/Block';
import FilterIcon from '@mui/icons-material/FilterList';
import LockIcon from '@mui/icons-material/LockOutlined';
import MoreIcon from '@mui/icons-material/MoreVert';
import AdminModeIcon from '@mui/icons-material/AdminPanelSettingsOutlined';
import { alpha, Box, CircularProgress, IconButton, Link as MuiLink, ListItemIcon, ListItemText, Menu, MenuItem, Paper, Tab, Tabs, Tooltip, Typography, useTheme } from '@mui/material';
import moment from 'moment-timezone';
import { Prism as SyntaxHighlighter } from 'react-syntax-highlighter';
import { atomDark as prismTheme } from 'react-syntax-highlighter/dist/esm/styles/prism';
import { ReactNode, useContext, useState } from 'react';
import CopyButton from '../common/CopyButton';
import { UserContext } from '../UserContext';
import AuditEventActor, { useAuditEventActorDescription } from './AuditEventActor';
import AuditEventActorPIIControl, { useAuditEventActorPII } from './AuditEventActorPII';
import { AuditEventChanges, AuditEventDetailRows, AuditEventDetailsView } from './AuditEventDetails';
import { catalogValue, humanize, Mono, ParsedEvent, shortID, targetLabel } from './AuditEventField';
import { requestFilter, useAuditEventView } from './search/AuditEventFilters';
import AuditEventProof from './AuditEventProof';
import AuditEventTargetHistory from './AuditEventTargetHistory';
import { useAuditEventTime } from './auditEventTime';
import { describeUserAgent } from './userAgent';
import { AuditEventListItemFragment_event$data } from './__generated__/AuditEventListItemFragment_event.graphql';

// What each outcome reason means, said as the reason the action didn't happen.
const OUTCOME_REASONS: Record<string, string> = {
    UNAUTHENTICATED: 'The caller was not authenticated.',
    FORBIDDEN: 'The caller has no role that allows this action here.',
    INVALID_INPUT: 'The request was not valid.',
    NOT_FOUND: 'The resource was not found.',
    CONFLICT: 'The resource already exists or was changed at the same time.',
    LIMIT_EXCEEDED: 'A resource limit was reached.',
    INVALID_CREDENTIALS: 'The credentials were not valid.',
    EXPIRED_CREDENTIALS: 'The credentials had expired.',
    TRUST_POLICY_MISMATCH: 'The token matched none of the service account\'s trust policies.',
    INTERNAL: 'An internal error stopped the action.',
};

interface Props {
    data: AuditEventListItemFragment_event$data
    details: AuditEventDetailsView
    // event is the parsed canonical JSON.
    event: ParsedEvent | undefined
}

// ContextItem is one term of the card's context column: a small uppercase label, as the overview's sections
// have, over its values, each a dd.
function ContextItem({ label, children }: { label: string, children: ReactNode }) {
    return (
        <Box sx={{ minWidth: 0, overflowWrap: 'anywhere' }}>
            <Typography component="dt" variant="overline" color="textSecondary" sx={{ display: 'block', lineHeight: 1.5, letterSpacing: 1.1, mb: 0.5 }}>{label}</Typography>
            {children}
        </Box>
    );
}

// RequestField is one labelled line of the card's Request item, such as its ID or client.
function RequestField({ label, children }: { label: string, children: ReactNode }) {
    return (
        <>
            <Typography component="dt" variant="caption" color="textSecondary" sx={{ lineHeight: '22px' }}>{label}</Typography>
            <Box component="dd" sx={{ m: 0, display: 'flex', alignItems: 'center', gap: 0.25, minWidth: 0, minHeight: 22 }}>{children}</Box>
        </>
    );
}

// Caption is a muted note under a context value, indented to line up with a value that follows an avatar.
function Caption({ children }: { children: ReactNode }) {
    return <Typography variant="caption" color="textSecondary" component="dd" sx={{ display: 'block', m: 0, mt: 0.25, ml: 3 }}>{children}</Typography>;
}

// FilterLink is a context value that filters the view, such as to the actor's events, with what it does in a
// tooltip. Without a view to filter it's plain text. An entity link takes the text color and underlines on hover:
// its place says it's clickable, and teal is left to the card's few actions, such as Full history and Copy ID.
function FilterLink({ title, onClick, children }: { title: string, onClick?: () => void, children: ReactNode }) {
    if (!onClick) {
        return <Typography variant="body2" component="span" sx={{ minWidth: 0 }}>{children}</Typography>;
    }
    return (
        <Tooltip describeChild title={title}>
            <MuiLink
                component="button"
                variant="body2"
                color="inherit"
                underline="hover"
                onClick={onClick}
                sx={{ minWidth: 0, overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap', textAlign: 'left' }}
            >
                {children}
            </MuiLink>
        </Tooltip>
    );
}

// Acronyms in auth method names, kept upper case.
const AUTH_ACRONYMS = /\b(oidc|idp|scim|vcs)\b/g;

// authMethodLabel names how the actor authenticated, such as user session or OIDC token.
const authMethodLabel = (method: string) => method.toLowerCase().replace(/_/g, ' ').replace(AUTH_ACRONYMS, acronym => acronym.toUpperCase());

function OutcomeBanner({ result, reason }: { result: string, reason: string | null | undefined }) {
    if (result === 'SUCCESS') {
        return null;
    }

    return (
        <Box sx={theme => ({ display: 'flex', gap: 1.25, p: 1.5, borderRadius: 1, bgcolor: alpha(theme.palette.error.main, 0.1), border: `1px solid ${alpha(theme.palette.error.main, 0.35)}` })}>
            <BlockIcon fontSize="small" color="error" sx={{ mt: 0.25 }} />
            <Box sx={{ minWidth: 0 }}>
                <Typography variant="body2" color="error" sx={{ fontWeight: 500 }}>
                    {result === 'DENIED' ? 'Permission denied' : 'Action failed'} · nothing was changed
                </Typography>
                {reason && <Typography variant="body2" sx={{ mt: 0.25 }}>{OUTCOME_REASONS[reason] ?? humanize(reason.toLowerCase())}</Typography>}
            </Box>
        </Box>
    );
}

// AdminModeNote says the action was authorized by admin mode. It's a quiet line rather than a banner: admin mode is
// context worth knowing, not a problem, and the row's ring already flags it.
function AdminModeNote() {
    return (
        <Box sx={{ display: 'flex', alignItems: 'center', gap: 0.75, color: 'text.secondary' }}>
            <AdminModeIcon sx={{ fontSize: 16, color: 'warning.main' }} />
            <Typography variant="body2">
                Authorized by a system administrator
            </Typography>
        </Box>
    );
}

// sequencingDelay is how long after the action the event was sequenced into its log, such as +0.4s.
function sequencingDelay(occurredAt: string, sequencedAt: string): string {
    const seconds = (new Date(sequencedAt).getTime() - new Date(occurredAt).getTime()) / 1000;
    return `${seconds >= 0 ? '+' : ''}${seconds.toFixed(1)}s`;
}

// AuditEventCard is an expanded audit event: what happened on the left, and who, to what, when and in which
// request on the right, with the event's log entry folded away under them and the stored event one tab away. The
// event's row above it says where it happened.
function AuditEventCard({ data, details, event }: Props) {
    const theme = useTheme();
    const [tab, setTab] = useState<'overview' | 'json'>('overview');
    const view = useAuditEventView();
    // A user actor's personal data is decrypted only when asked for.
    const [piiState, decryptPII] = useAuditEventActorPII(data.id);
    const pii = piiState.status === 'done' ? piiState.pii : null;
    const [menuAnchor, setMenuAnchor] = useState<HTMLElement | null>(null);
    // Only system admins in admin mode can read a user actor's personal data, the menu's one action.
    const { adminModeEnabled } = useContext(UserContext);

    const prettyEvent = event ? JSON.stringify(event, null, 2) : data.canonicalJson;
    // The actor filter's chip names the actor as the card does: by email, path or, once it's gone, global ID.
    const actorDescription = useAuditEventActorDescription(data.actor, pii?.email);
    const actorLabel = actorDescription.description.text;
    const { utc, at, clock } = useAuditEventTime();
    // The When value follows the event table's time zone, and its tooltip gives the other one.
    const other = utc ? moment.tz(data.occurredAt, moment.tz.guess()) : moment.utc(data.occurredAt);
    // A machine actor's IP and user agent are in the request; a user's are personal data, shown once decrypted.
    const ip = data.request?.ip ?? pii?.ip;
    const requestId = data.request?.id;
    const principalId = data.actor.principalId;
    const userAgent = data.request?.userAgent ?? pii?.userAgent;

    return (
        <Paper variant="outlined" sx={{ mt: 1.25, overflow: 'hidden' }}>
            <Tabs value={tab} onChange={(_, value) => setTab(value)} sx={{ minHeight: 40, pl: 1.75, borderBottom: 1, borderColor: 'divider' }}>
                <Tab value="overview" label="Overview" sx={{ minHeight: 40, py: 0, px: 0.5, mr: 2, minWidth: 0, fontSize: 12 }} />
                <Tab value="json" label="Raw JSON" sx={{ minHeight: 40, py: 0, px: 0.5, minWidth: 0, fontSize: 12 }} />
            </Tabs>

            {tab === 'overview' && <Box sx={{ display: "flex", flexWrap: "wrap" }}>
                <Box sx={{ flex: '999 1 360px', minWidth: 0, p: 2, display: 'flex', flexDirection: 'column', gap: 2.25 }}>
                    <OutcomeBanner result={data.outcome.result} reason={data.outcome.reason} />
                    {data.adminMode && <AdminModeNote />}
                    <AuditEventChanges changes={details.changes} />
                    <AuditEventDetailRows rows={details.rows} />
                    {data.targets.length > 0 && <AuditEventTargetHistory
                        target={{ resourceId: data.targets[0].resourceId, label: targetLabel(data.targets[0]) ?? shortID(data.targets[0].resourceId) }}
                        occurredAt={data.occurredAt}
                    />}
                </Box>

                <Box sx={{ position: 'relative', flex: '1 1 280px', minWidth: 0, px: 2, py: 1.75, bgcolor: 'action.hover', borderLeft: 1, borderColor: 'divider', display: 'flex', flexDirection: 'column' }}>
                    {adminModeEnabled && data.actor.type === 'USER' && <Box sx={{ position: 'absolute', top: 6, right: 6 }}>
                        <IconButton
                            size="small"
                            aria-label="More event actions"
                            aria-haspopup="menu"
                            aria-expanded={menuAnchor ? 'true' : undefined}
                            aria-busy={piiState.status === 'decrypting'}
                            disabled={piiState.status === 'decrypting'}
                            onClick={event => setMenuAnchor(event.currentTarget)}
                            sx={{ color: 'text.secondary' }}
                        >
                            {piiState.status === 'decrypting' ? <CircularProgress size={20} sx={{ p: '2px' }} /> : <MoreIcon fontSize="small" />}
                        </IconButton>
                        <Menu
                            anchorEl={menuAnchor}
                            open={Boolean(menuAnchor)}
                            onClose={() => setMenuAnchor(null)}
                            anchorOrigin={{ vertical: 'bottom', horizontal: 'right' }}
                            transformOrigin={{ vertical: 'top', horizontal: 'right' }}
                        >
                            {/* Shown data stays shown, and a press that failed, as outside admin mode, can be retried. */}
                            <MenuItem
                                dense
                                disabled={piiState.status === 'done'}
                                onClick={() => {
                                    setMenuAnchor(null);
                                    decryptPII();
                                }}
                            >
                                <ListItemIcon><LockIcon fontSize="small" /></ListItemIcon>
                                <ListItemText>Show personal data</ListItemText>
                            </MenuItem>
                        </Menu>
                    </Box>}
                    <Box component="dl" sx={{ m: 0, display: 'flex', flexDirection: 'column', gap: 2 }}>
                        <ContextItem label="Actor">
                            <Box component="dd" sx={{ m: 0, display: 'flex', alignItems: 'center', gap: 0.75, minWidth: 0 }}>
                                <AuditEventActor fragmentRef={data.actor} variant="avatar" size={22} recordedEmail={pii?.email} />
                                <FilterLink
                                    title="Events by this actor"
                                    onClick={view && principalId ? () => view.setFilters({
                                        ...view.filters,
                                        actor: { principalId, label: actorLabel },
                                    }) : undefined}
                                >
                                    <AuditEventActor fragmentRef={data.actor} variant={view && principalId ? 'name' : 'text'} recordedEmail={pii?.email} />
                                </FilterLink>
                            </Box>
                            <Caption>
                                {data.actor.type === 'USER' ? '' : `${humanize(catalogValue(data.actor.type))} · `}via {authMethodLabel(data.authMethod)}
                            </Caption>
                            {data.actor.type === 'USER' && <AuditEventActorPIIControl state={piiState} userExists={actorDescription.resolved} />}
                        </ContextItem>

                        {data.targets.length > 0 && <ContextItem label={data.targets.length > 1 ? 'Targets' : 'Target'}>
                            {data.targets.map(target => (
                                <Box key={target.resourceId} sx={{ '& + &': { mt: 1 } }}>
                                    <Box component="dd" sx={{ m: 0, display: 'flex', minWidth: 0 }}>
                                        <FilterLink
                                            title="History of this target"
                                            onClick={view ? () => view.setFilters({
                                                ...view.filters,
                                                target: { resourceId: target.resourceId, label: targetLabel(target) ?? shortID(target.resourceId) },
                                            }) : undefined}
                                        >
                                            {targetLabel(target) ?? humanize(catalogValue(target.type))}
                                        </FilterLink>
                                    </Box>
                                    <Box component="dd" sx={{ m: 0, mt: 0.25, display: 'flex', alignItems: 'center', gap: 0.5, minWidth: 0 }}>
                                        <Typography variant="caption" color="textSecondary" noWrap sx={{ minWidth: 0 }}>
                                            {target.name && `${humanize(catalogValue(target.type)).toLowerCase()} · `}<Mono>{shortID(target.resourceId)}</Mono>
                                        </Typography>
                                        <CopyButton data={target.resourceId} toolTip="Copy target ID" size="small" />
                                    </Box>
                                </Box>
                            ))}
                        </ContextItem>}

                        <ContextItem label="When">
                            <Tooltip describeChild title={`${other.format(utc ? 'MMM D, YYYY · h:mm:ss A z' : 'YYYY-MM-DD HH:mm:ss [UTC]')} · sequenced ${sequencingDelay(data.occurredAt, data.sequencedAt)}`}>
                                <Typography component="dd" variant="body2" sx={{ m: 0, fontVariantNumeric: 'tabular-nums', alignSelf: 'flex-start' }}>
                                    {at(data.occurredAt).format(`MMM D, YYYY · ${clock(true)} z`)}
                                </Typography>
                            </Tooltip>
                        </ContextItem>

                        {requestId && <ContextItem label="Request">
                            <Box component="dd" sx={{ m: 0 }}>
                                <Box component="dl" sx={{ m: 0, display: 'grid', gridTemplateColumns: 'auto minmax(0, 1fr)', columnGap: 1.25 }}>
                                    <RequestField label="ID">
                                        <Typography variant="caption" noWrap sx={{ minWidth: 0 }}><Mono>{shortID(requestId)}</Mono></Typography>
                                        <CopyButton data={requestId} toolTip="Copy request ID" size="small" />
                                        {view && <Tooltip title="Other events in this request">
                                            <IconButton
                                                size="small"
                                                aria-label="Other events in this request"
                                                onClick={() => view.setFilters(requestFilter(view.filters, requestId, data.occurredAt))}
                                                sx={{ p: 0.375, ml: 'auto', flexShrink: 0, color: 'text.secondary' }}
                                            >
                                                <FilterIcon sx={{ fontSize: 15 }} />
                                            </IconButton>
                                        </Tooltip>}
                                    </RequestField>
                                    {ip && <RequestField label="IP">
                                        <Typography variant="caption" noWrap sx={{ minWidth: 0 }}><Mono>{ip}</Mono></Typography>
                                        <CopyButton data={ip} toolTip="Copy IP address" size="small" />
                                    </RequestField>}
                                    {userAgent && <RequestField label="Client">
                                        <Tooltip title={userAgent}>
                                            <Typography variant="caption" noWrap sx={{ minWidth: 0 }}>{describeUserAgent(userAgent) ?? userAgent}</Typography>
                                        </Tooltip>
                                        <CopyButton data={userAgent} toolTip="Copy user agent" size="small" />
                                    </RequestField>}
                                </Box>
                            </Box>
                        </ContextItem>}
                    </Box>

                    <AuditEventProof data={data} />
                </Box>
            </Box>}

            {tab === 'json' && <Box sx={{ p: 1.75, position: 'relative' }}>
                <Box sx={{ position: 'absolute', top: 22, right: 22, zIndex: 1 }}>
                    <CopyButton data={data.canonicalJson} toolTip="Copy event JSON" sxCopyIconStyles={{ width: 16, height: 16, color: 'common.white' }} />
                </Box>
                {/* Long values such as hashes wrap rather than scroll, so the whole event fits the card. */}
                <SyntaxHighlighter
                    language="json"
                    style={prismTheme}
                    wrapLongLines
                    customStyle={{
                        margin: 0,
                        padding: theme.spacing(1.5),
                        fontSize: theme.typography.caption.fontSize,
                        border: `1px solid ${theme.palette.divider}`,
                        borderRadius: theme.shape.borderRadius,
                    }}
                    codeTagProps={{ style: { fontSize: 'inherit', wordBreak: 'break-all' } }}
                >
                    {prettyEvent}
                </SyntaxHighlighter>
                <Typography variant="caption" color="textSecondary" component="div" sx={{ mt: 1 }}>
                    Copy gives the exact stored bytes, so the copy can be hashed and verified against the log.
                </Typography>
            </Box>}
        </Paper>
    );
}

export default AuditEventCard;
