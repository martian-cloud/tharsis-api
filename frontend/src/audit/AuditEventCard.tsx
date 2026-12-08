import BlockIcon from '@mui/icons-material/Block';
import FilterIcon from '@mui/icons-material/FilterList';
import LockIcon from '@mui/icons-material/LockOutlined';
import MoreIcon from '@mui/icons-material/MoreVert';
import AdminModeIcon from '@mui/icons-material/AdminPanelSettingsOutlined';
import CheckIcon from '@mui/icons-material/Check';
import LinkIcon from '@mui/icons-material/Link';
import { alpha, Box, Button, CircularProgress, IconButton, Link as MuiLink, ListItemIcon, ListItemText, Menu, MenuItem, Paper, Tab, Tabs, Tooltip, Typography, useTheme } from '@mui/material';
import graphql from 'babel-plugin-relay/macro';
import moment from 'moment-timezone';
import { Prism as SyntaxHighlighter } from 'react-syntax-highlighter';
import { atomDark as prismTheme } from 'react-syntax-highlighter/dist/esm/styles/prism';
import { ReactNode, Suspense, useContext, useEffect, useMemo, useState } from 'react';
import { useFragment, useLazyLoadQuery } from 'react-relay/hooks';
import { Link as RouterLink } from 'react-router-dom';
import CopyButton from '../common/CopyButton';
import ListSkeleton from '../skeletons/ListSkeleton';
import { UserContext } from '../UserContext';
import AuditEventActor, { useAuditEventActorDescription } from './AuditEventActor';
import AuditEventActorPIIControl, { useAuditEventActorPII } from './AuditEventActorPII';
import { AuditEventDetailSections, Section, useAuditEventDetails } from './AuditEventDetails';
import { resourceName } from './auditEventDetailsFormat';
import { catalogValue, humanize, Mono, parseCanonicalJson, shortID, targetLabel } from './AuditEventField';
import { requestFilter, useAuditEventView, withoutExclusion } from './search/AuditEventFilters';
import { targetPath, useAuditEventURL } from './auditEventLinks';
import AuditEventProof from './AuditEventProof';
import AuditEventTargetHistory from './AuditEventTargetHistory';
import { useAuditEventTime } from './auditEventTime';
import { describeUserAgent } from './userAgent';
import { AuditEventCardFragment_event$data, AuditEventCardFragment_event$key } from './__generated__/AuditEventCardFragment_event.graphql';
import { AuditEventCardQuery } from './__generated__/AuditEventCardQuery.graphql';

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
    fragmentRef: AuditEventCardFragment_event$key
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
                sx={{ minWidth: 0, maxWidth: '100%', overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap', textAlign: 'left' }}
            >
                {children}
            </MuiLink>
        </Tooltip>
    );
}

// How long the copy link button says it copied.
const COPIED_MS = 2000;

// CopyLinkButton copies the link to the event's own page, to share or open in another tab. It's a labelled button,
// like the card's other actions, so it reads as one; the faint copy icons are for values beside them.
function CopyLinkButton({ url }: { url: string }) {
    const [copied, setCopied] = useState(false);

    useEffect(() => {
        if (!copied) {
            return;
        }
        const timer = setTimeout(() => setCopied(false), COPIED_MS);
        return () => clearTimeout(timer);
    }, [copied]);

    return (
        <Button
            size="small"
            startIcon={copied ? <CheckIcon /> : <LinkIcon />}
            onClick={() => navigator.clipboard.writeText(url).then(() => setCopied(true), () => setCopied(false))}
            sx={{ flexShrink: 0, textTransform: 'none' }}
        >
            {copied ? 'Copied' : 'Copy link'}
        </Button>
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
type Target = AuditEventCardFragment_event$data['targets'][number];

// targetName names a target by the name the event recorded, or else by its resource's current one, such as a
// user's username, which events don't record.
const targetName = (target: Target) => targetLabel(target) ?? resourceName(target.resource) ?? null;

// AuditEventTargets lists what the action was done to, primary target first. Each names its page, when it has one
// the viewer can open, and can filter the view to the target's history.
function AuditEventTargets({ targets, workspacePath }: { targets: readonly Target[], workspacePath: string | null }) {
    const view = useAuditEventView();
    const { admin } = useContext(UserContext);
    if (targets.length === 0) {
        return null;
    }

    return (
        <Section label={targets.length > 1 ? 'Targets' : 'Target'}>
            {targets.map((target, i) => {
                const name = targetName(target);
                const text = name ?? <Mono>{shortID(target.resourceId)}</Mono>;
                const path = targetPath(target.resource, workspacePath, !!admin);
                return (
                    <Box key={target.resourceId} sx={{
                        display: 'grid',
                        gridTemplateColumns: '140px minmax(0, 1fr) auto',
                        gap: 1.5,
                        px: 1.5,
                        py: 1,
                        borderTop: i === 0 ? 0 : 1,
                        borderColor: 'divider',
                        alignItems: 'center',
                    }}>
                        <Typography variant="body2" color="textSecondary">{humanize(catalogValue(target.type))}</Typography>
                        <Box sx={{ minWidth: 0, overflowWrap: 'anywhere' }}>
                            {path
                                ? <MuiLink component={RouterLink} to={path} variant="body2" color="inherit" underline="hover">{text}</MuiLink>
                                : <Typography variant="body2" component="span">{text}</Typography>}
                        </Box>
                        <Box sx={{ display: 'flex', alignItems: 'center' }}>
                            {view && <Tooltip title="Events on this target">
                                <IconButton
                                    size="small"
                                    aria-label="Events on this target"
                                    onClick={() => view.setFilters({
                                        ...view.filters,
                                        target: { resourceId: target.resourceId, label: name ?? shortID(target.resourceId) },
                                    })}
                                    sx={{ p: 0.375, color: 'text.secondary' }}
                                >
                                    <FilterIcon sx={{ fontSize: 15 }} />
                                </IconButton>
                            </Tooltip>}
                            <CopyButton data={target.resourceId} toolTip="Copy target ID" size="small" />
                        </Box>
                    </Box>
                );
            })}
        </Section>
    );
}

function AuditEventCard({ fragmentRef }: Props) {
    const data = useFragment<AuditEventCardFragment_event$key>(graphql`
        fragment AuditEventCardFragment_event on AuditEvent {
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
            authMethod
            adminMode
            namespacePathSnapshot
            currentNamespacePath
            namespaceType
            canonicalJson
            eventHash
            outcome {
                result
                reason
            }
            details {
                ...AuditEventDetailsFragment_details
            }
            targets {
                type
                resourceId
                name
                groupPath
                resource {
                    __typename
                    id
                    ... on User { username }
                    ... on ServiceAccount { resourcePath groupPath }
                    ... on Team { name }
                    ... on Group { fullPath }
                    ... on Workspace { fullPath }
                    ... on Role { name }
                    ... on Policy { name groupPath }
                    ... on FederatedRegistry { hostname group { fullPath } }
                    ... on ManagedIdentity { resourcePath groupPath }
                    ... on VCSProvider { name groupPath }
                    ... on Runner { name groupPath type }
                    ... on Package { name groupPath }
                    ... on TerraformModule { name registryNamespace system }
                    ... on TerraformProvider { name registryNamespace }
                    ... on NamespaceMembership { namespace { fullPath } }
                    ... on NamespaceVariable { namespacePath }
                    ... on CleanupPolicy { namespacePath }
                }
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
    const details = useAuditEventDetails(data.details);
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
    // The card is always shown under the event's namespace, so the actor is named as the row names it.
    const eventNamespacePaths = [data.namespacePathSnapshot, data.currentNamespacePath];
    const { utc, at, clock } = useAuditEventTime();
    // The When value follows the event table's time zone, and its tooltip gives the other one.
    const other = utc ? moment.tz(data.occurredAt, moment.tz.guess()) : moment.utc(data.occurredAt);
    // A machine actor's IP and user agent are in the request; a user's are personal data, shown once decrypted.
    const ip = data.request?.ip ?? pii?.ip;
    const requestId = data.request?.id;
    const principalId = data.actor.principalId;
    const userAgent = data.request?.userAgent ?? pii?.userAgent;
    const eventURL = useAuditEventURL(data.id);

    return (
        <Paper variant="outlined" sx={{ mt: 1.25, overflow: 'hidden' }}>
            <Box sx={{ display: 'flex', alignItems: 'center', pl: 1.75, pr: 1, borderBottom: 1, borderColor: 'divider' }}>
                <Tabs value={tab} onChange={(_, value) => setTab(value)} sx={{ minHeight: 40, flex: 1 }}>
                    <Tab value="overview" label="Overview" sx={{ minHeight: 40, py: 0, px: 0.5, mr: 2, minWidth: 0, fontSize: 12 }} />
                    <Tab value="json" label="Raw JSON" sx={{ minHeight: 40, py: 0, px: 0.5, minWidth: 0, fontSize: 12 }} />
                </Tabs>
                {/* The clipboard API exists only in secure contexts, not over plain HTTP. */}
                {eventURL && !!navigator.clipboard && <CopyLinkButton url={eventURL} />}
            </Box>

            {tab === 'overview' && <Box sx={{ display: "flex", flexWrap: "wrap" }}>
                <Box sx={{ flex: '999 1 360px', minWidth: 0, p: 2, display: 'flex', flexDirection: 'column', gap: 2.25 }}>
                    <OutcomeBanner result={data.outcome.result} reason={data.outcome.reason} />
                    {data.adminMode && <AdminModeNote />}
                    {/* The event of a run, job or version is recorded in its workspace, which its page is under. */}
                    <AuditEventTargets targets={data.targets} workspacePath={data.namespaceType === 'WORKSPACE' ? data.currentNamespacePath ?? null : null} />
                    <AuditEventDetailSections details={details} />
                    {data.targets.length > 0 && <AuditEventTargetHistory
                        target={{ resourceId: data.targets[0].resourceId, label: targetName(data.targets[0]) ?? shortID(data.targets[0].resourceId) }}
                        occurredAt={data.occurredAt}
                    />}
                </Box>

                <Box sx={{ position: 'relative', flex: '1 1 280px', minWidth: 0, px: 2, py: 1.75, borderLeft: 1, borderColor: 'divider', display: 'flex', flexDirection: 'column' }}>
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
                                <AuditEventActor fragmentRef={data.actor} variant="avatar" size={22} recordedEmail={pii?.email} eventNamespacePaths={eventNamespacePaths} />
                                <FilterLink
                                    title="Events by this actor"
                                    onClick={view && principalId ? () => view.setFilters({
                                        ...withoutExclusion(view.filters, 'actor'),
                                        actor: { principalId, label: actorLabel },
                                    }) : undefined}
                                >
                                    <AuditEventActor fragmentRef={data.actor} variant={view && principalId ? 'name' : 'text'} recordedEmail={pii?.email} eventNamespacePaths={eventNamespacePaths} />
                                </FilterLink>
                            </Box>
                            {/* The system actor has no auth method: it runs inside the API with no credential. */}
                            {data.authMethod && <Caption>
                                {data.actor.type === 'USER' ? '' : `${humanize(catalogValue(data.actor.type))} · `}via {authMethodLabel(data.authMethod)}
                            </Caption>}
                            {data.actor.type === 'USER' && <AuditEventActorPIIControl state={piiState} userExists={actorDescription.resolved} />}
                        </ContextItem>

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

function LoadedCard({ eventId }: { eventId: string }) {
    const data = useLazyLoadQuery<AuditEventCardQuery>(graphql`
        query AuditEventCardQuery($id: String!) {
            node(id: $id) {
                ... on AuditEvent @alias(as: "auditEvent") {
                    ...AuditEventCardFragment_event
                }
            }
        }
    `, { id: eventId }, { fetchPolicy: 'store-or-network' });

    const event = data.node?.auditEvent;
    return event ? <AuditEventCard fragmentRef={event} /> : null;
}

// AuditEventLazyCard is an event's card, loaded when the event's row is opened, since the event table's query
// reads only what its rows show. Only the card waits on it, and an event opened again is read from the store.
export function AuditEventLazyCard({ eventId }: { eventId: string }) {
    return (
        // The placeholder takes the card's frame and space at once, so the opened row doesn't jump as the card loads.
        <Suspense fallback={
            <Paper variant="outlined" aria-label="Loading event" sx={{ mt: 1.25, minHeight: 220, px: 2, py: 1.5 }}>
                <ListSkeleton rowCount={4} delay={0} />
            </Paper>
        }>
            <LoadedCard eventId={eventId} />
        </Suspense>
    );
}

export default AuditEventCard;
