import { alpha, Box, Chip, Link, Tooltip, Typography } from '@mui/material';
import graphql from 'babel-plugin-relay/macro';
import { ReactNode, useContext, useMemo } from 'react';
import { useFragment } from 'react-relay/hooks';
import { Link as RouterLink } from 'react-router-dom';
import CopyButton from '../common/CopyButton';
import { auditEventPath, AuditEventsPathContext } from './auditEventLinks';
import { useAuditEventTime } from './auditEventTime';
import { Mono, SectionLabel, shortID } from './AuditEventField';
import {
    AuditEventChange, AuditEventDetailList, AuditEventDetailRow, AuditEventDetailsView, Details, detailsView,
} from './auditEventDetailsFormat';
import { AuditEventDetailsFragment_details$key } from './__generated__/AuditEventDetailsFragment_details.graphql';
import { AuditEventDetailsFragment_summary$key } from './__generated__/AuditEventDetailsFragment_summary.graphql';

export type { AuditEventChange, AuditEventDetailRow, AuditEventDetailsView } from './auditEventDetailsFormat';

// The selection of a value that isn't a list or an object, which the details fragment repeats at each level of
// nesting the catalog's schemas use.
// eslint-disable-next-line @typescript-eslint/no-unused-expressions
graphql`
    fragment AuditEventDetailsFragment_scalar on AuditEventDetailValue {
        __typename
        ... on AuditEventStringValue { string }
        ... on AuditEventBooleanValue { boolean }
        ... on AuditEventIntegerValue { integer }
        ... on AuditEventTimeValue { time }
        ... on AuditEventEnumValue { enum }
        ... on AuditEventReferenceValue {
            resourceType
            resourceId
            resource {
                __typename
                ... on User { username }
                ... on ServiceAccount { resourcePath }
                ... on Team { name }
                ... on Group { fullPath }
                ... on Role { name }
                ... on Policy { name }
                ... on FederatedRegistry { hostname }
                ... on ManagedIdentity { resourcePath }
            }
        }
    }
`;

// useAuditEventDetails reads an event's recorded details into the sections the UI shows, with times in the
// viewer's time zone.
export function useAuditEventDetails(fragmentRef: AuditEventDetailsFragment_details$key): AuditEventDetailsView {
    const data = useFragment<AuditEventDetailsFragment_details$key>(graphql`
        fragment AuditEventDetailsFragment_details on AuditEventDetails {
            changedFields
            changes {
                name
                summary
                previous { ...AuditEventDetailsFragment_scalar @relay(mask: false) ... on AuditEventListValue { items { ...AuditEventDetailsFragment_scalar @relay(mask: false) } } }
                current { ...AuditEventDetailsFragment_scalar @relay(mask: false) ... on AuditEventListValue { items { ...AuditEventDetailsFragment_scalar @relay(mask: false) } } }
            }
            fields {
                name
                value {
                    ...AuditEventDetailsFragment_scalar @relay(mask: false)
                    ... on AuditEventListValue {
                        items {
                            ...AuditEventDetailsFragment_scalar @relay(mask: false)
                            ... on AuditEventObjectValue {
                                fields {
                                    name
                                    value {
                                        ...AuditEventDetailsFragment_scalar @relay(mask: false)
                                        ... on AuditEventListValue { items { ...AuditEventDetailsFragment_scalar @relay(mask: false) } }
                                    }
                                }
                            }
                        }
                    }
                    ... on AuditEventObjectValue {
                        fields {
                            name
                            value {
                                ...AuditEventDetailsFragment_scalar @relay(mask: false)
                                ... on AuditEventListValue { items { ...AuditEventDetailsFragment_scalar @relay(mask: false) } }
                                ... on AuditEventObjectValue { fields { name value { ...AuditEventDetailsFragment_scalar @relay(mask: false) } } }
                            }
                        }
                    }
                }
            }
        }
    `, fragmentRef);
    const { at, clock } = useAuditEventTime();

    // The generated types are a union per level of nesting; Details is their common shape.
    return useMemo(
        () => detailsView(data as unknown as Details, time => at(time).format(`MMM D, YYYY · ${clock(true)} z`)),
        [data, at, clock],
    );
}

// Section is one block of an expanded event's details: a small heading over a bordered panel.
export function Section({ label, action, children }: { label: string, action?: ReactNode, children: ReactNode }) {
    return (
        <Box>
            <SectionLabel action={action}>{label}</SectionLabel>
            <Box sx={{ border: 1, borderColor: 'divider', borderRadius: 1, overflow: 'hidden' }}>{children}</Box>
        </Box>
    );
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

// ChangeValue is one side of a before and after row: red for what was, green for what is.
function ChangeValue({ value, id, side }: { value: string, id?: string | null, side: 'from' | 'to' }) {
    return (
        <Box sx={{ minWidth: 0 }}>
            <Typography component="span" variant="body2" sx={theme => {
                const color = side === 'from' ? theme.palette.error : theme.palette.success;
                return { px: 0.75, py: 0.125, borderRadius: 0.5, bgcolor: alpha(color.main, 0.15), color: color.light, overflowWrap: 'anywhere' };
            }}>
                {value}
            </Typography>
            <IdNote id={id} />
        </Box>
    );
}

// AuditEventChanges renders the before and after table of an event's details.
export function AuditEventChanges({ changes }: { changes: AuditEventChange[] }) {
    if (changes.length === 0) {
        return null;
    }

    const columns = { display: 'grid', gridTemplateColumns: '120px minmax(0, 1fr) minmax(0, 1fr)', gap: 1.5, px: 1.5 };

    return (
        <Section label="What changed">
            <Box sx={{ ...columns, py: 0.75, bgcolor: 'action.hover' }}>
                {['Field', 'Before', 'After'].map(heading => (
                    <Typography key={heading} variant="caption" color="textSecondary" sx={{ textTransform: 'uppercase', letterSpacing: 0.6 }}>{heading}</Typography>
                ))}
            </Box>
            {changes.map(change => (
                <Box key={change.field} sx={{ ...columns, py: 1.25, borderTop: 1, borderColor: 'divider', alignItems: 'start' }}>
                    <Typography variant="body2" color="textSecondary">{change.field}</Typography>
                    <ChangeValue value={change.from} id={change.fromId} side="from" />
                    <ChangeValue value={change.to} id={change.toId} side="to" />
                </Box>
            ))}
        </Section>
    );
}

// AuditEventChangedFields names the fields an update changed. The audit log records which fields changed, never
// their values, which the note says so the missing values don't read as a gap.
export function AuditEventChangedFields({ fields }: { fields: string[] }) {
    if (fields.length === 0) {
        return null;
    }

    return (
        <Section label={fields.length === 1 ? 'Changed field' : 'Changed fields'}>
            <Box sx={{ display: 'flex', flexWrap: 'wrap', gap: 0.75, p: 1.5 }}>
                {fields.map(field => (
                    <Chip key={field} size="small" variant="outlined" label={field} />
                ))}
            </Box>
            <Typography variant="caption" color="textSecondary" component="div" sx={{ px: 1.5, py: 0.75, borderTop: 1, borderColor: 'divider', bgcolor: 'action.hover' }}>
                The audit log records which fields changed, not their values.
            </Typography>
        </Section>
    );
}

// DetailRowCaption is the line under a details value: what kind of thing it names and its ID, as the card's
// targets show them. An ID that is already the value, shortened, isn't repeated.
function DetailRowCaption({ row }: { row: AuditEventDetailRow }) {
    const id = row.resourceId && shortID(row.resourceId) !== row.value ? shortID(row.resourceId) : null;
    if (!row.kind && !id) {
        return null;
    }
    return (
        <Typography variant="caption" color="textSecondary" sx={{ display: 'block', mt: 0.25 }}>
            {row.kind}{row.kind && id && ' · '}{id && <Mono>{id}</Mono>}
        </Typography>
    );
}

function DetailRowValue({ row }: { row: AuditEventDetailRow }) {
    const eventsPath = useContext(AuditEventsPathContext);
    const sx = { overflowWrap: 'anywhere', ...(row.mono && { fontFamily: 'monospace', fontSize: 13 }) };
    if (row.eventId && eventsPath) {
        return (
            <Link component={RouterLink} to={auditEventPath(eventsPath, row.eventId)} variant="body2" underline="hover" sx={sx}>
                {row.value}
            </Link>
        );
    }
    return <Typography variant="body2" sx={sx}>{row.value}</Typography>;
}

// AuditEventDetailRows renders an event's labelled details values as a two-column table, with a copy button for
// values that are IDs or identifiers.
export function AuditEventDetailRows({ rows }: { rows: AuditEventDetailRow[] }) {
    if (rows.length === 0) {
        return null;
    }

    return (
        <Section label="Details">
            {rows.map((row, i) => {
                const copy = row.copy ?? row.resourceId;
                return (
                    <Box key={row.label} sx={{
                        display: 'grid',
                        gridTemplateColumns: '140px minmax(0, 1fr) 28px',
                        gap: 1.5,
                        px: 1.5,
                        py: 1,
                        borderTop: i === 0 ? 0 : 1,
                        borderColor: 'divider',
                        alignItems: 'center',
                    }}>
                        <Typography variant="body2" color="textSecondary">{row.label}</Typography>
                        <Box sx={{ minWidth: 0 }}>
                            <DetailRowValue row={row} />
                            <DetailRowCaption row={row} />
                        </Box>
                        {copy ? <CopyButton data={copy} toolTip={row.resourceId ? 'Copy ID' : 'Copy value'} size="small" /> : <span />}
                    </Box>
                );
            })}
        </Section>
    );
}

// ListChip is one entry of a details list, with the full ID of a reference behind it.
function ListChip({ item }: { item: AuditEventDetailList['items'][number] }) {
    const chip = (
        <Chip
            size="small"
            variant="outlined"
            label={item.value}
            sx={{ maxWidth: '100%', ...(item.mono && { fontFamily: 'monospace' }) }}
        />
    );

    if (!item.resourceId || item.resourceId === item.value) {
        return chip;
    }
    return (
        <Box component="span" sx={{ display: 'inline-flex', alignItems: 'center', maxWidth: '100%' }}>
            <Tooltip title={item.resourceId}>{chip}</Tooltip>
            <CopyButton data={item.resourceId} toolTip="Copy ID" size="small" />
        </Box>
    );
}

// AuditEventDetailLists renders the lists in an event's details, such as a role's permissions, as chips.
export function AuditEventDetailLists({ lists }: { lists: AuditEventDetailList[] }) {
    return (
        <>
            {lists.filter(list => list.items.length > 0).map(list => (
                <Section key={list.label} label={`${list.label} (${list.items.length})`}>
                    <Box sx={{ display: 'flex', flexWrap: 'wrap', gap: 0.75, p: 1.5 }}>
                        {list.items.map((item, i) => <ListChip key={`${i}:${item.resourceId ?? item.value}`} item={item} />)}
                    </Box>
                </Section>
            ))}
        </>
    );
}

// AuditEventDetailSections renders every section of an event's details, most specific first: what changed, then
// the values recorded, then the lists.
export function AuditEventDetailSections({ details }: { details: AuditEventDetailsView }) {
    return (
        <>
            <AuditEventChanges changes={details.changes} />
            <AuditEventChangedFields fields={details.changedFields} />
            <AuditEventDetailRows rows={details.rows} />
            <AuditEventDetailLists lists={details.lists} />
        </>
    );
}

// useAuditEventSummaryChange returns the change an event's row shows, such as a membership's new role: the first
// of its changes to a field the catalog marks as summarizing the event.
export function useAuditEventSummaryChange(fragmentRef: AuditEventDetailsFragment_summary$key): AuditEventChange | undefined {
    const data = useFragment<AuditEventDetailsFragment_summary$key>(graphql`
        fragment AuditEventDetailsFragment_summary on AuditEventDetails {
            changes {
                name
                summary
                previous { ...AuditEventDetailsFragment_scalar @relay(mask: false) }
                current { ...AuditEventDetailsFragment_scalar @relay(mask: false) }
            }
        }
    `, fragmentRef);
    const { at, clock } = useAuditEventTime();

    return useMemo(() => {
        const summary = (data as unknown as Pick<Details, 'changes'>).changes.filter(change => change.summary);
        const view = detailsView({ fields: [], changedFields: [], changes: summary }, time => at(time).format(`MMM D, YYYY · ${clock(true)} z`));
        return view.changes[0];
    }, [data, at, clock]);
}
