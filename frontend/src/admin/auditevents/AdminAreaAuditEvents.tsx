import graphql from 'babel-plugin-relay/macro';
import { useMemo, useState } from 'react';
import { useLazyLoadQuery, usePaginationFragment } from 'react-relay/hooks';
import { ALL_LOGS_MAX_DAYS, AuditEventFilterVariables, DEFAULT_AUDIT_EVENT_FILTERS, NAMESPACE_MAX_DAYS, useAuditEventFilters } from '../../audit/search/AuditEventFilters';
import AuditEventList, { AUDIT_EVENTS_PAGE_SIZE } from '../../audit/AuditEventList';
import AuditEventsView, { AuditEventResults } from '../../audit/AuditEventsView';
import { useAuditEventsRefetch } from '../../audit/useAuditEventsRefetch';
import GroupAutocomplete, { GroupOption } from '../../groups/GroupAutocomplete';
import AdminAreaBreadcrumbs from '../AdminAreaBreadcrumbs';
import { AdminAreaAuditEventsFragment_events$key } from './__generated__/AdminAreaAuditEventsFragment_events.graphql';
import { AdminAreaAuditEventsPaginationQuery } from './__generated__/AdminAreaAuditEventsPaginationQuery.graphql';
import { AdminAreaAuditEventsQuery } from './__generated__/AdminAreaAuditEventsQuery.graphql';

const DESCRIPTION = 'An audit event is a tamper-evident record of an action taken in Tharsis: who performed it, which resource it affected, ' +
    'when it happened, and whether it succeeded. This page shows events from across the entire system.';

const query = graphql`
    query AdminAreaAuditEventsQuery($first: Int, $after: String, $timeRangeStart: Time, $timeRangeEnd: Time, $actions: [String!], $actorId: String, $actorTypes: [ActorType!], $resourceTypes: [AuditEventTargetType!], $results: [AuditEventOutcomeResult!], $adminModeOnly: Boolean, $targetId: ID, $requestId: String, $actorIp: String, $includeDescendants: Boolean, $namespacePath: String) {
        ...AdminAreaAuditEventsFragment_events
    }
`;

interface EventsProps {
    filterVariables: AuditEventFilterVariables
    namespacePath: string | null
    onClearFilters: () => void
}

function Events({ filterVariables, namespacePath, onClearFilters }: EventsProps) {
    const variables = useMemo(
        () => ({ first: AUDIT_EVENTS_PAGE_SIZE, namespacePath, ...filterVariables }),
        [filterVariables, namespacePath]
    );
    // The first results load with the page; later filters are fetched without suspending.
    const [initialVariables] = useState(variables);

    const queryData = useLazyLoadQuery<AdminAreaAuditEventsQuery>(query, initialVariables, { fetchPolicy: 'store-and-network' });

    const { data, loadNext, hasNext, refetch } = usePaginationFragment<AdminAreaAuditEventsPaginationQuery, AdminAreaAuditEventsFragment_events$key>(graphql`
        fragment AdminAreaAuditEventsFragment_events on Query
        @refetchable(queryName: "AdminAreaAuditEventsPaginationQuery") {
            auditEvents(first: $first, after: $after, timeRangeStart: $timeRangeStart, timeRangeEnd: $timeRangeEnd, actions: $actions, actorId: $actorId, actorTypes: $actorTypes, resourceTypes: $resourceTypes, results: $results, adminModeOnly: $adminModeOnly, targetId: $targetId, requestId: $requestId, actorIp: $actorIp, includeDescendants: $includeDescendants, namespacePath: $namespacePath)
            @connection(key: "AdminAreaAuditEvents_auditEvents") {
                edges {
                    node {
                        id
                    }
                }
                ...AuditEventListFragment_connection
            }
        }
    `, queryData);

    const { isRefreshing, error } = useAuditEventsRefetch(query, variables, refetch);

    return (
        <AuditEventResults
            isRefreshing={isRefreshing}
            error={error}
            empty={(data.auditEvents.edges?.length ?? 0) === 0}
            onClearFilters={onClearFilters}
        >
            <AuditEventList fragmentRef={data.auditEvents} loadNext={loadNext} hasNext={hasNext} />
        </AuditEventResults>
    );
}

// AdminAreaAuditEvents is the system admins' feed of every audit log.
function AdminAreaAuditEvents() {
    const [group, setGroup] = useState<GroupOption | null>(null);
    // Narrowed to a group, the feed is that group's view, which can search a longer range.
    const maxDays = group ? NAMESPACE_MAX_DAYS : ALL_LOGS_MAX_DAYS;
    const { filters, variables, setFilters } = useAuditEventFilters(maxDays);

    return (
        <AuditEventsView
            breadcrumbs={<AdminAreaBreadcrumbs childRoutes={[{ title: 'audit events', path: 'audit_events' }]} />}
            description={DESCRIPTION}
            filters={filters}
            onFiltersChange={setFilters}
            namespacePath={group?.fullPath ?? null}
            maxDays={maxDays}
            descendantsLabel={group ? "Only the group's own events" : undefined}
            actorGroupPath={group?.fullPath ?? null}
            namespacePicker={<GroupAutocomplete
                placeholder="All groups"
                value={group}
                onSelected={setGroup}
                filterGroups={options => options}
            />}
        >
            <Events
                filterVariables={variables}
                namespacePath={group?.fullPath ?? null}
                onClearFilters={() => {
                    setFilters(DEFAULT_AUDIT_EVENT_FILTERS);
                    setGroup(null);
                }}
            />
        </AuditEventsView>
    );
}

export default AdminAreaAuditEvents;
