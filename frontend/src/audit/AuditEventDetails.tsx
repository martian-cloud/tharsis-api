import { alpha, Box, Typography } from '@mui/material';
import graphql from 'babel-plugin-relay/macro';
import { useFragment } from 'react-relay/hooks';
import { AuditEventTime, useAuditEventTime } from './auditEventTime';
import CopyButton from '../common/CopyButton';
import { humanize, isUUID, Mono, SectionLabel, shortID } from './AuditEventField';
import { AuditEventDetailsFragment_details$data, AuditEventDetailsFragment_details$key } from './__generated__/AuditEventDetailsFragment_details.graphql';

// AuditEventSummary is what an event's row says the actor did: "{actor} {verb} {object}{rest}". The verb has a
// past form for an action that happened and a present form for one that failed or was denied.
export interface AuditEventSummary {
    past: string
    present: string
    object: string
    rest?: string
}

// AuditEventChange is one row of an event's before and after table.
export interface AuditEventChange {
    field: string
    from: string
    fromId?: string | null
    to: string
    toId?: string | null
}

// AuditEventDetailRow is one labelled value of an event's details, with the ID it was resolved from. kind says
// what sort of thing the value names, such as a user or a team, and is shown apart from it.
export interface AuditEventDetailRow {
    label: string
    value: string
    kind?: string
    id?: string | null
}

// AuditEventDetailsView is an event's details as the UI shows them. A details schema the UI has a type for
// gives a summary and its references resolved to current names; any other schema, such as one newer than this
// UI, is shown from the recorded details.
export interface AuditEventDetailsView {
    summary?: AuditEventSummary
    changes: AuditEventChange[]
    rows: AuditEventDetailRow[]
}

type MembershipUpdateDetails = Extract<AuditEventDetailsFragment_details$data, { __typename: 'AuditEventMembershipUpdateDetails' }>;

function memberName(details: MembershipUpdateDetails): string | undefined {
    const member = details.member;
    switch (member?.__typename) {
        case 'User':
            return member.username;
        case 'ServiceAccount':
            return member.resourcePath;
        case 'Team':
            return member.name;
    }
    return undefined;
}

function membershipUpdateView(details: MembershipUpdateDetails): AuditEventDetailsView {
    const memberType = details.memberType ? humanize(details.memberType.toLowerCase()) : 'Member';
    // A member that has been deleted or can't be viewed is known only by its ID.
    const member = memberName(details) ?? (details.memberId ? shortID(details.memberId) : 'unknown member');
    const previousRole = details.previousRole?.name ?? (details.previousRoleId ? 'Unknown role' : '?');
    const role = details.role?.name ?? (details.roleId ? 'Unknown role' : '?');

    return {
        summary: {
            past: 'changed the role of',
            present: 'change the role of',
            object: `${memberType.toLowerCase()} ${member}`,
            rest: ` — ${previousRole} → ${role}`,
        },
        changes: [{ field: 'Role', from: previousRole, fromId: details.previousRoleId, to: role, toId: details.roleId }],
        rows: [{ label: 'Member', value: member, kind: memberType.toLowerCase(), id: details.memberId }],
    };
}

type AdminModeDetails = Extract<AuditEventDetailsFragment_details$data, { __typename: 'AuditEventAdminModeDetails' }>;

function adminModeView(details: AdminModeDetails, { at, clock }: AuditEventTime): AuditEventDetailsView {
    const expiresAt = details.expiresAt ? at(details.expiresAt) : null;
    return {
        summary: {
            past: 'activated',
            present: 'activate',
            object: 'admin mode',
            rest: expiresAt ? ` until ${expiresAt.format(clock())}` : undefined,
        },
        changes: [],
        rows: expiresAt ? [{ label: 'Expires', value: expiresAt.format(`MMM D, YYYY · ${clock(true)} z`) }] : [],
    };
}

// formatRecordedValue renders one recorded details value. Details are closed, catalog-validated objects of IDs,
// enums, labels and flags, so a flat rendering is enough.
function formatRecordedValue(value: unknown): string {
    if (Array.isArray(value)) {
        return value.map(formatRecordedValue).join(', ');
    }
    if (value !== null && typeof value === 'object') {
        return JSON.stringify(value);
    }
    return String(value);
}

function recordedView(recorded: Record<string, unknown> | undefined): AuditEventDetailsView {
    const rows = Object.entries(recorded ?? {}).map(([key, value]) => {
        const text = formatRecordedValue(value);
        // UUIDs are shortened, with the full ID behind a copy button.
        return isUUID(text)
            ? { label: humanize(key.replace(/_id$/, '')), value: shortID(text), id: text }
            : { label: humanize(key), value: text };
    });
    return { changes: [], rows };
}

// useAuditEventDetails reads an event's details into the view the UI shows. recorded is the details object from
// the event's canonical JSON, used when the API has no type for the event's details schema.
export function useAuditEventDetails(
    fragmentRef: AuditEventDetailsFragment_details$key | null | undefined,
    recorded: Record<string, unknown> | undefined,
): AuditEventDetailsView {
    const data = useFragment<AuditEventDetailsFragment_details$key>(graphql`
        fragment AuditEventDetailsFragment_details on AuditEventDetails {
            __typename
            ... on AuditEventAdminModeDetails {
                expiresAt
            }
            ... on AuditEventMembershipUpdateDetails {
                memberType
                memberId
                member {
                    __typename
                    ... on User {
                        username
                    }
                    ... on ServiceAccount {
                        resourcePath
                    }
                    ... on Team {
                        name
                    }
                }
                previousRoleId
                previousRole {
                    name
                }
                roleId
                role {
                    name
                }
            }
        }
    `, fragmentRef);
    const time = useAuditEventTime();

    if (data?.__typename === 'AuditEventMembershipUpdateDetails') {
        return membershipUpdateView(data);
    }

    if (data?.__typename === 'AuditEventAdminModeDetails') {
        return adminModeView(data, time);
    }

    return recordedView(recorded);
}

function IdNote({ id }: { id?: string | null }) {
    if (!id) {
        return null;
    }
    return (
        <Typography component="span" variant="caption" color="textSecondary" sx={{ display: 'block', mt: 0.5, fontFamily: 'monospace' }}>
            {shortID(id)}
        </Typography>
    );
}

// AuditEventChanges renders the before and after table of an event's details.
export function AuditEventChanges({ changes }: { changes: AuditEventChange[] }) {
    if (changes.length === 0) {
        return null;
    }

    const columns = { display: 'grid', gridTemplateColumns: '100px minmax(0, 1fr) minmax(0, 1fr)', gap: 1.5, px: 1.5 };

    return (
        <Box>
            <SectionLabel>What changed</SectionLabel>
            <Box sx={{ border: 1, borderColor: 'divider', borderRadius: 1, overflow: 'hidden' }}>
                <Box sx={{ ...columns, py: 0.75, bgcolor: 'action.hover' }}>
                    {['Field', 'Before', 'After'].map(heading => (
                        <Typography key={heading} variant="caption" color="textSecondary" sx={{ textTransform: 'uppercase', letterSpacing: 0.6 }}>{heading}</Typography>
                    ))}
                </Box>
                {changes.map(change => (
                    <Box key={change.field} sx={{ ...columns, py: 1.25, borderTop: 1, borderColor: 'divider', alignItems: 'start' }}>
                        <Typography variant="body2" color="textSecondary">{change.field}</Typography>
                        <Box sx={{ minWidth: 0 }}>
                            <Typography component="span" variant="body2" sx={theme => ({ px: 0.75, py: 0.125, borderRadius: 0.5, bgcolor: alpha(theme.palette.error.main, 0.15), color: 'error.light' })}>
                                {change.from}
                            </Typography>
                            <IdNote id={change.fromId} />
                        </Box>
                        <Box sx={{ minWidth: 0 }}>
                            <Typography component="span" variant="body2" sx={theme => ({ px: 0.75, py: 0.125, borderRadius: 0.5, bgcolor: alpha(theme.palette.success.main, 0.15), color: 'success.light' })}>
                                {change.to}
                            </Typography>
                            <IdNote id={change.toId} />
                        </Box>
                    </Box>
                ))}
            </Box>
        </Box>
    );
}

// DetailRowCaption is the line under a details value: what kind of thing it names and its ID, as the card's
// targets show them. An ID that is already the value, shortened, isn't repeated.
function DetailRowCaption({ row }: { row: AuditEventDetailRow }) {
    const id = row.id && shortID(row.id) !== row.value ? shortID(row.id) : null;
    if (!row.kind && !id) {
        return null;
    }
    return (
        <Typography variant="caption" color="textSecondary" sx={{ display: 'block', mt: 0.25 }}>
            {row.kind}{row.kind && id && ' · '}{id && <Mono>{id}</Mono>}
        </Typography>
    );
}

// AuditEventDetailRows renders an event's labelled details values.
export function AuditEventDetailRows({ rows }: { rows: AuditEventDetailRow[] }) {
    if (rows.length === 0) {
        return null;
    }

    return (
        <Box>
            <SectionLabel>Details</SectionLabel>
            {rows.map(row => (
                <Box key={row.label} sx={{ display: 'grid', gridTemplateColumns: '100px minmax(0, 1fr) auto', gap: 1.5, py: 1, borderBottom: 1, borderColor: 'divider', alignItems: 'start' }}>
                    <Typography variant="body2" color="textSecondary">{row.label}</Typography>
                    <Box sx={{ minWidth: 0 }}>
                        <Typography variant="body2" sx={{ overflowWrap: 'anywhere' }}>{row.value}</Typography>
                        <DetailRowCaption row={row} />
                    </Box>
                    {row.id ? <CopyButton data={row.id} toolTip="Copy ID" size="small" /> : <span />}
                </Box>
            ))}
        </Box>
    );
}
