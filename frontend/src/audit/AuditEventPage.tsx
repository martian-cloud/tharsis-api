import { Box, Typography } from '@mui/material';
import graphql from 'babel-plugin-relay/macro';
import { ReactNode, useMemo } from 'react';
import { useLazyLoadQuery } from 'react-relay/hooks';
import { useNavigate } from 'react-router-dom';
import TRNButton from '../common/TRNButton';
import AuditEventCard from './AuditEventCard';
import { AuditEventsPathContext } from './auditEventLinks';
import { AuditEventActionIcon, AuditEventLocation, AuditEventOutcomeChip, useAuditEventItem } from './AuditEventListItem';
import { eventTitle } from './auditEventSummary';
import { AuditEventFilterState, AuditEventViewContext, eventFilters } from './search/AuditEventFilters';
import { filtersSearch } from './search/auditEventFilterParams';
import { AuditEventCardFragment_event$key } from './__generated__/AuditEventCardFragment_event.graphql';
import { AuditEventListItemFragment_event$key } from './__generated__/AuditEventListItemFragment_event.graphql';
import { AuditEventPageQuery } from './__generated__/AuditEventPageQuery.graphql';

interface Props {
    eventId: string
    breadcrumbs: ReactNode
    // eventsPath is the path of the page listing the view's events; the card's filters open it with them set.
    eventsPath: string
    // namespacePath is the namespace the view reads, or null for every log, which the card's target history searches.
    namespacePath: string | null
    maxDays: number
}

// AuditEvent is the page's content: its title with the event's TRN, as other resources' pages have, what happened,
// whether it failed, and where, which the event table shows in its row, then the event's card.
function AuditEvent({ fragmentRef, cardRef, trn }: { fragmentRef: AuditEventListItemFragment_event$key, cardRef: AuditEventCardFragment_event$key, trn: string }) {
    const { data } = useAuditEventItem(fragmentRef);
    const failed = data.outcome.result !== 'SUCCESS';

    return (
        <Box>
            <Box sx={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', gap: 1, mb: 3 }}>
                <Typography variant="h5">Audit Event Details</Typography>
                <TRNButton trn={trn} size="small" />
            </Box>
            <Box sx={{ display: 'flex', alignItems: 'center', gap: 1.5 }}>
                <AuditEventActionIcon action={data.action} tone={failed ? 'error' : 'neutral'} size={40} />
                <Box sx={{ minWidth: 0 }}>
                    <Box sx={{ display: 'flex', alignItems: 'center', gap: 1 }}>
                        <Typography variant="subtitle1" component="h2" sx={{ fontWeight: 600, lineHeight: 1.4 }}>
                            {eventTitle(data.action, data.outcome.result)}
                        </Typography>
                        <AuditEventOutcomeChip result={data.outcome.result} />
                    </Box>
                    <Box sx={{ display: 'flex', alignItems: 'center', gap: 0.75, minWidth: 0 }}>
                        <Typography variant="body2" color="textSecondary" component="span">in</Typography>
                        <AuditEventLocation data={data} collapse={false} />
                    </Box>
                </Box>
            </Box>
            <AuditEventCard fragmentRef={cardRef} />
        </Box>
    );
}

// AuditEventPage is one event's own page, to link to. It shows what the event table does for the event, no more.
// The card's filters, such as Events by this actor, open the event table with them set.
function AuditEventPage({ eventId, breadcrumbs, eventsPath, namespacePath, maxDays }: Props) {
    const navigate = useNavigate();

    const data = useLazyLoadQuery<AuditEventPageQuery>(graphql`
        query AuditEventPageQuery($id: String!) {
            node(id: $id) {
                ... on AuditEvent @alias(as: "auditEvent") {
                    metadata {
                        trn
                    }
                    occurredAt
                    namespacePathSnapshot
                    currentNamespacePath
                    ...AuditEventListItemFragment_event
                    # The page always shows the card, so it's read with the event rather than when opened.
                    ...AuditEventCardFragment_event
                }
            }
        }
    `, { id: eventId }, { fetchPolicy: 'store-and-network' });

    const node = data.node?.auditEvent;
    // A namespace's page shows only its own events, by the current path so a rename doesn't hide them.
    const eventPath = node?.currentNamespacePath ?? node?.namespacePathSnapshot;
    const inView = namespacePath === null || (!!eventPath && (eventPath === namespacePath || eventPath.startsWith(`${namespacePath}/`)));
    const event = inView ? node : null;
    const occurredAt = event?.occurredAt;

    const view = useMemo(() => ({
        filters: eventFilters(occurredAt ?? new Date().toISOString(), maxDays),
        setFilters: (filters: AuditEventFilterState) => {
            const search = filtersSearch(filters);
            navigate(search ? `${eventsPath}?${search}` : eventsPath);
        },
        namespacePath,
        maxDays,
    }), [navigate, eventsPath, namespacePath, maxDays, occurredAt]);

    return (
        <Box>
            {breadcrumbs}
            {!event
                ? <Typography color="textSecondary" sx={{ textAlign: 'center', mt: 4 }}>Audit event not found</Typography>
                : <AuditEventViewContext.Provider value={view}>
                    <AuditEventsPathContext.Provider value={eventsPath}>
                        <AuditEvent fragmentRef={event} cardRef={event} trn={event.metadata.trn} />
                    </AuditEventsPathContext.Provider>
                </AuditEventViewContext.Provider>}
        </Box>
    );
}

export default AuditEventPage;
