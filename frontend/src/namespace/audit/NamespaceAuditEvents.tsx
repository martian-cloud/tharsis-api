import graphql from 'babel-plugin-relay/macro';
import { useCallback, useState } from 'react';
import { useFragment, useLazyLoadQuery, usePaginationFragment } from 'react-relay/hooks';
import { Route, Routes, useParams } from 'react-router-dom';
import AuditEventPage from '../../audit/AuditEventPage';
import { shortID } from '../../audit/AuditEventField';
import { AuditEventFilterInput, DEFAULT_AUDIT_EVENT_FILTERS, NAMESPACE_MAX_DAYS } from '../../audit/search/AuditEventFilters';
import { AuditEventViewOptions, useAuditEventSearch } from '../../audit/search/useAuditEventSearch';
import AuditEventList, { AUDIT_EVENTS_PAGE_SIZE } from '../../audit/AuditEventList';
import AuditEventsView, { AuditEventResults } from '../../audit/AuditEventsView';
import { useSearchRefetch } from '../../common/search/useSearchRefetch';
import NamespaceBreadcrumbs from '../NamespaceBreadcrumbs';
import { NamespaceAuditEventsFragment_namespace$data, NamespaceAuditEventsFragment_namespace$key } from './__generated__/NamespaceAuditEventsFragment_namespace.graphql';
import { NamespaceAuditEventsPaginationQuery } from './__generated__/NamespaceAuditEventsPaginationQuery.graphql';
import { NamespaceAuditEventsQuery } from './__generated__/NamespaceAuditEventsQuery.graphql';
import { NamespaceAuditEventsResultsFragment_namespace$key } from './__generated__/NamespaceAuditEventsResultsFragment_namespace.graphql';

const DESCRIPTION = 'An audit event is a tamper-evident record of an action taken in Tharsis: who performed it, which resource it affected, ' +
    'when it happened, and whether it succeeded.';

// The query loads the namespace by its ID, as the fragment's refetch query does, so a refetch from the store alone
// finds what the fetch wrote.
const query = graphql`
    query NamespaceAuditEventsQuery($id: String!, $first: Int, $after: String, $filter: AuditEventFilter) {
        node(id: $id) {
            ... on Namespace @alias(as: "namespace") {
                ...NamespaceAuditEventsResultsFragment_namespace
            }
        }
    }
`;

interface ResultsProps {
    namespaceId: string
    filter: AuditEventFilterInput
    onClearFilters: () => void
}

function NamespaceAuditEventResults({ namespaceId, filter, onClearFilters }: ResultsProps) {
    const variables = { id: namespaceId, first: AUDIT_EVENTS_PAGE_SIZE, filter };
    // The first results load with the page; later filters are fetched without suspending.
    const [initialVariables] = useState(variables);

    const queryData = useLazyLoadQuery<NamespaceAuditEventsQuery>(query, initialVariables, { fetchPolicy: 'store-and-network' });

    const { data, loadNext, hasNext, refetch } = usePaginationFragment<NamespaceAuditEventsPaginationQuery, NamespaceAuditEventsResultsFragment_namespace$key>(graphql`
        fragment NamespaceAuditEventsResultsFragment_namespace on Namespace
        @refetchable(queryName: "NamespaceAuditEventsPaginationQuery") {
            auditEvents(first: $first, after: $after, filter: $filter)
            @connection(key: "NamespaceAuditEvents_auditEvents") {
                edges {
                    node {
                        id
                    }
                }
                ...AuditEventListFragment_connection
            }
        }
    `, queryData.node?.namespace ?? null);

    const { isRefreshing, error } = useSearchRefetch(query, variables, refetch);

    const connection = data?.auditEvents;

    return (
        <AuditEventResults
            isRefreshing={isRefreshing}
            error={error}
            empty={!connection || connection.edges?.length === 0}
            onClearFilters={onClearFilters}
        >
            {connection && <AuditEventList fragmentRef={connection} loadNext={loadNext} hasNext={hasNext} />}
        </AuditEventResults>
    );
}

const namespaceAuditEventsPath = (fullPath: string) => `/groups/${fullPath}/-/audit_events`;

type Namespace = NamespaceAuditEventsFragment_namespace$data;

// NamespaceAuditEventList is the latest events for a group or workspace and everything under it, from its root
// group's current log.
function NamespaceAuditEventList({ namespace }: { namespace: Namespace }) {
    const isGroup = namespace.__typename === 'Group';
    const viewFor = useCallback((): AuditEventViewOptions => ({
        maxDays: NAMESPACE_MAX_DAYS,
        namespacePath: namespace.fullPath,
        eventsPath: namespaceAuditEventsPath(namespace.fullPath),
        // A workspace's service accounts are its group's.
        actorGroupPath: isGroup ? namespace.fullPath : namespace.fullPath.split('/').slice(0, -1).join('/'),
        descendantsLabel: isGroup ? "Only this group's own events" : undefined,
    }), [namespace.fullPath, isGroup]);
    const search = useAuditEventSearch(viewFor);

    return (
        <AuditEventsView
            breadcrumbs={<NamespaceBreadcrumbs
                namespacePath={namespace.fullPath}
                childRoutes={[{ title: 'audit events', path: 'audit_events' }]}
            />}
            description={DESCRIPTION}
            search={search}
        >
            {/* Keyed so another namespace remounts and suspends; only filter changes refetch in place. */}
            <NamespaceAuditEventResults
                key={namespace.id}
                namespaceId={namespace.id}
                filter={search.filter}
                onClearFilters={() => search.setFilters(DEFAULT_AUDIT_EVENT_FILTERS)}
            />
        </AuditEventsView>
    );
}

// NamespaceAuditEvent is one event's own page, under the namespace's Audit Events tab.
function NamespaceAuditEvent({ namespace }: { namespace: Namespace }) {
    const eventId = useParams().eventId as string;
    return (
        <AuditEventPage
            eventId={eventId}
            breadcrumbs={<NamespaceBreadcrumbs
                namespacePath={namespace.fullPath}
                childRoutes={[{ title: 'audit events', path: 'audit_events' }, { title: shortID(eventId), path: encodeURIComponent(eventId) }]}
            />}
            eventsPath={namespaceAuditEventsPath(namespace.fullPath)}
            namespacePath={namespace.fullPath}
            maxDays={NAMESPACE_MAX_DAYS}
        />
    );
}

interface Props {
    fragmentRef: NamespaceAuditEventsFragment_namespace$key
}

// NamespaceAuditEvents is the Audit Events tab of a group or workspace: its event table, and each event's own page.
function NamespaceAuditEvents({ fragmentRef }: Props) {
    const namespace = useFragment<NamespaceAuditEventsFragment_namespace$key>(graphql`
        fragment NamespaceAuditEventsFragment_namespace on Namespace {
            __typename
            id
            fullPath
        }
    `, fragmentRef);

    return (
        <Routes>
            <Route index element={<NamespaceAuditEventList namespace={namespace} />} />
            <Route path=":eventId" element={<NamespaceAuditEvent namespace={namespace} />} />
        </Routes>
    );
}

export default NamespaceAuditEvents;
