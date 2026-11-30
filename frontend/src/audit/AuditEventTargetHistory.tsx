import { Box, Button, Typography } from '@mui/material';
import graphql from 'babel-plugin-relay/macro';
import { Suspense, useMemo } from 'react';
import { ErrorBoundary } from 'react-error-boundary';
import { useFragment, useLazyLoadQuery } from 'react-relay/hooks';
import AuditEventActor from './AuditEventActor';
import { useAuditEventDetails } from './AuditEventDetails';
import { parseCanonicalJson, SectionLabel, targetLabel } from './AuditEventField';
import { DAY, TargetFilter, useAuditEventView } from './search/AuditEventFilters';
import { genericSummary, summaryVerb } from './auditEventSummary';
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

function HistoryEntry({ fragmentRef }: { fragmentRef: AuditEventTargetHistoryEntryFragment_event$key }) {
    const data = useFragment<AuditEventTargetHistoryEntryFragment_event$key>(graphql`
        fragment AuditEventTargetHistoryEntryFragment_event on AuditEvent {
            occurredAt
            action
            canonicalJson
            outcome {
                result
            }
            targets {
                name
                groupPath
            }
            actor {
                ...AuditEventActorFragment_actor
            }
            details {
                ...AuditEventDetailsFragment_details
            }
        }
    `, fragmentRef);
    const { at, clock } = useAuditEventTime();

    const recorded = useMemo(() => parseCanonicalJson(data.canonicalJson), [data.canonicalJson]);

    const details = useAuditEventDetails(data.details, recorded?.details);
    const summary = details.summary ?? genericSummary(data.action, data.targets[0] ? targetLabel(data.targets[0]) : null);

    return (
        <Box sx={{ display: 'grid', gridTemplateColumns: '14px minmax(0, 1fr)', gap: 1.25 }}>
            <Box sx={{ display: "flex", flexDirection: "column", alignItems: "center" }}>
                <Box sx={{ width: 7, height: 7, mt: 0.75, borderRadius: '50%', border: 1, borderColor: 'primary.dark' }} />
                <Box sx={{ width: '1px', flex: 1, bgcolor: 'divider' }} />
            </Box>
            <Typography variant="body2" sx={{ pb: 1.25 }}>
                <Box component="span" color="text.secondary">{at(data.occurredAt).format(`MMM D · ${clock()}`)}</Box>
                {' · '}
                <Box component="span" sx={{ fontWeight: 500 }}><AuditEventActor fragmentRef={data.actor} variant="name" /></Box>
                {' '}
                <Box component="span" color="text.secondary">{summaryVerb(summary, data.outcome.result)} {summary.object}{summary.rest}</Box>
            </Typography>
        </Box>
    );
}

function History({ target, occurredAt, namespacePath, maxDays }: Props & { namespacePath: string | null, maxDays: number }) {
    const variables = useMemo(() => {
        const end = new Date(occurredAt).getTime();
        return {
            namespacePath,
            targetId: target.resourceId,
            first: HISTORY_SIZE,
            timeRangeEnd: new Date(end).toISOString(),
            timeRangeStart: new Date(end - maxDays * DAY).toISOString(),
        };
    }, [namespacePath, target.resourceId, occurredAt, maxDays]);

    const data = useLazyLoadQuery<AuditEventTargetHistoryQuery>(graphql`
        query AuditEventTargetHistoryQuery($namespacePath: String, $targetId: ID, $first: Int, $timeRangeStart: Time, $timeRangeEnd: Time) {
            auditEvents(namespacePath: $namespacePath, targetId: $targetId, first: $first, timeRangeStart: $timeRangeStart, timeRangeEnd: $timeRangeEnd) {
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
