import { Box, Button, Typography } from '@mui/material';
import graphql from 'babel-plugin-relay/macro';
import { Suspense, useMemo } from 'react';
import { ErrorBoundary } from 'react-error-boundary';
import { useFragment, useLazyLoadQuery } from 'react-relay/hooks';
import { SectionLabel } from './AuditEventField';
import { DAY, TargetFilter, useAuditEventView } from './search/AuditEventFilters';
import { eventTitle } from './auditEventSummary';
import { useAuditEventTime } from './auditEventTime';
import { AuditEventTargetHistoryEntryFragment_event$key } from './__generated__/AuditEventTargetHistoryEntryFragment_event.graphql';
import { AuditEventTargetHistoryQuery } from './__generated__/AuditEventTargetHistoryQuery.graphql';

// The number of earlier events shown.
const HISTORY_SIZE = 3;

interface Props {
    // target is the event's primary target.
    target: TargetFilter
    // occurredAt is when the event occurred: the history is the events on its target before it.
    occurredAt: string
}

// HistoryEntry is one earlier event on the target: when, and what happened, as its row's title says.
function HistoryEntry({ fragmentRef }: { fragmentRef: AuditEventTargetHistoryEntryFragment_event$key }) {
    const data = useFragment<AuditEventTargetHistoryEntryFragment_event$key>(graphql`
        fragment AuditEventTargetHistoryEntryFragment_event on AuditEvent {
            occurredAt
            action
            outcome {
                result
            }
        }
    `, fragmentRef);
    const { at, clock } = useAuditEventTime();
    const result = data.outcome.result;

    return (
        <Box sx={{ display: 'grid', gridTemplateColumns: '14px minmax(0, 1fr)', gap: 1.25 }}>
            <Box sx={{ display: "flex", flexDirection: "column", alignItems: "center" }}>
                <Box sx={{ width: 7, height: 7, mt: 0.75, borderRadius: '50%', border: 1, borderColor: 'primary.dark' }} />
                <Box sx={{ width: '1px', flex: 1, bgcolor: 'divider' }} />
            </Box>
            <Typography variant="body2" sx={{ pb: 1.25 }}>
                <Box component="span" color="text.secondary">{at(data.occurredAt).format(`MMM D · ${clock()}`)}</Box>
                {' · '}
                {eventTitle(data.action, result)}
                {result !== 'SUCCESS' && <Box component="span" color="error.main">{` · ${result === 'DENIED' ? 'denied' : 'failed'}`}</Box>}
            </Typography>
        </Box>
    );
}

function History({ target, occurredAt, namespacePath, maxDays }: Props & { namespacePath: string | null, maxDays: number }) {
    const variables = useMemo(() => {
        const end = new Date(occurredAt).getTime();
        return {
            namespacePath,
            first: HISTORY_SIZE,
            filter: {
                targetId: target.resourceId,
                timeRangeEnd: new Date(end).toISOString(),
                timeRangeStart: new Date(end - maxDays * DAY).toISOString(),
            },
        };
    }, [namespacePath, target.resourceId, occurredAt, maxDays]);

    const data = useLazyLoadQuery<AuditEventTargetHistoryQuery>(graphql`
        query AuditEventTargetHistoryQuery($namespacePath: String, $first: Int, $filter: AuditEventFilter) {
            auditEvents(namespacePath: $namespacePath, first: $first, filter: $filter) {
                edges {
                    node {
                        id
                        ...AuditEventTargetHistoryEntryFragment_event
                    }
                }
            }
        }
    `, variables, { fetchPolicy: 'store-or-network' });

    const events = data.auditEvents.edges?.flatMap(edge => edge?.node ? [edge.node] : []) ?? [];

    if (events.length === 0) {
        return <Typography variant="body2" color="textSecondary">No earlier events on this target in the {maxDays} days before this one.</Typography>;
    }

    return <Box>{events.map(event => <HistoryEntry key={event.id} fragmentRef={event} />)}</Box>;
}

// AuditEventTargetHistory lists the last few events on an event's primary target before it, within the view's
// longest time range, with a button that filters the view to the target.
function AuditEventTargetHistory({ target, occurredAt }: Props) {
    const view = useAuditEventView();
    if (!view) {
        return null;
    }

    return (
        <Box>
            <SectionLabel action={<Button
                size="small"
                onClick={() => view.setFilters({ ...view.filters, target })}
                sx={{ p: 0, minWidth: 0, textTransform: 'none' }}
            >
                Full history
            </Button>}>
                Earlier on this target
            </SectionLabel>
            {/* A failed history query doesn't fail the rest of the event's card. */}
            <ErrorBoundary fallback={<Typography variant="body2" color="textSecondary">Earlier events on this target couldn't be loaded.</Typography>}>
                <Suspense fallback={<Typography variant="body2" color="textSecondary">Loading…</Typography>}>
                    <History target={target} occurredAt={occurredAt} namespacePath={view.namespacePath} maxDays={view.maxDays} />
                </Suspense>
            </ErrorBoundary>
        </Box>
    );
}

export default AuditEventTargetHistory;
