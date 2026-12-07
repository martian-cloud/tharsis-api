import graphql from 'babel-plugin-relay/macro';
import { useMemo, useState } from 'react';
import { useLazyLoadQuery, usePaginationFragment } from 'react-relay/hooks';
import { ALL_LOGS_MAX_DAYS, AuditEventFilterState, AuditEventFilterInput, DEFAULT_AUDIT_EVENT_FILTERS, NAMESPACE_MAX_DAYS } from '../../audit/search/AuditEventFilters';
import { AuditEventViewOptions, useAuditEventSearch } from '../../audit/search/useAuditEventSearch';
import AuditEventList, { AUDIT_EVENTS_PAGE_SIZE } from '../../audit/AuditEventList';
import AuditEventsView, { AuditEventResults } from '../../audit/AuditEventsView';
import { useAuditEventsRefetch } from '../../audit/useAuditEventsRefetch';
import AdminAreaBreadcrumbs from '../AdminAreaBreadcrumbs';
import { AdminAreaAuditEventsFragment_events$key } from './__generated__/AdminAreaAuditEventsFragment_events.graphql';
import { AdminAreaAuditEventsPaginationQuery } from './__generated__/AdminAreaAuditEventsPaginationQuery.graphql';
import { AdminAreaAuditEventsQuery } from './__generated__/AdminAreaAuditEventsQuery.graphql';

const DESCRIPTION = 'An audit event is a tamper-evident record of an action taken in Tharsis: who performed it, which resource it affected, ' +
    'when it happened, and whether it succeeded. This page shows events from across the entire system.';

const query = graphql`
    query AdminAreaAuditEventsQuery($first: Int, $after: String, $filter: AuditEventFilter, $namespacePath: String, $systemLogOnly: Boolean) {
        ...AdminAreaAuditEventsFragment_events
    }
`;

interface EventsProps {
    filter: AuditEventFilterInput
    namespacePath: string | null
    systemLogOnly: boolean
    onClearFilters: () => void
}

function Events({ filter, namespacePath, systemLogOnly, onClearFilters }: EventsProps) {
    const variables = useMemo(
        () => ({ first: AUDIT_EVENTS_PAGE_SIZE, namespacePath, systemLogOnly: systemLogOnly || null, filter }),
        [filter, namespacePath, systemLogOnly]
    );
    // The first results load with the page; later filters are fetched without suspending.
    const [initialVariables] = useState(variables);

    const queryData = useLazyLoadQuery<AdminAreaAuditEventsQuery>(query, initialVariables, { fetchPolicy: 'store-and-network' });

    const { data, loadNext, hasNext, refetch } = usePaginationFragment<AdminAreaAuditEventsPaginationQuery, AdminAreaAuditEventsFragment_events$key>(graphql`
        fragment AdminAreaAuditEventsFragment_events on Query
        @refetchable(queryName: "AdminAreaAuditEventsPaginationQuery") {
            auditEvents(first: $first, after: $after, filter: $filter, namespacePath: $namespacePath, systemLogOnly: $systemLogOnly)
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

export const ADMIN_AUDIT_EVENTS_PATH = '/admin/audit_events';

// A workspace's service accounts are its group's.
const parentPath = (fullPath: string) => fullPath.split('/').slice(0, -1).join('/');

// feedView is what the feed offers for its filters. Narrowed to a namespace, it's that namespace's view, which can
// search a longer range; a group can leave out its descendants, and a typed path, whose type isn't known yet, may
// be one.
const feedView = ({ namespace, systemLogOnly }: AuditEventFilterState): AuditEventViewOptions => ({
    maxDays: namespace ? NAMESPACE_MAX_DAYS : ALL_LOGS_MAX_DAYS,
    namespacePath: namespace?.fullPath ?? null,
    systemLogOnly,
    eventsPath: ADMIN_AUDIT_EVENTS_PATH,
    actorGroupPath: namespace ? (namespace.type === 'workspace' ? parentPath(namespace.fullPath) : namespace.fullPath) : null,
    descendantsLabel: !namespace || namespace.type === 'workspace'
        ? undefined
        : namespace.type === 'group' ? "Only the group's own events" : "Only the namespace's own events",
    namespaceFilter: true,
});

// AdminAreaAuditEvents is the system admins' feed of every audit log.
function AdminAreaAuditEvents() {
    const search = useAuditEventSearch(feedView);

    return (
        <AuditEventsView
            breadcrumbs={<AdminAreaBreadcrumbs childRoutes={[{ title: 'audit events', path: 'audit_events' }]} />}
            description={DESCRIPTION}
            search={search}
        >
            <Events
                filter={search.filter}
                namespacePath={search.view.namespacePath}
                systemLogOnly={!!search.view.systemLogOnly}
                onClearFilters={() => search.setFilters(DEFAULT_AUDIT_EVENT_FILTERS)}
            />
        </AuditEventsView>
    );
}

export default AdminAreaAuditEvents;
