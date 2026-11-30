import graphql from 'babel-plugin-relay/macro';
import { useMemo, useState } from 'react';
import { useFragment, useLazyLoadQuery, usePaginationFragment } from 'react-relay/hooks';
import { AuditEventFilterVariables, DEFAULT_AUDIT_EVENT_FILTERS, NAMESPACE_MAX_DAYS, useAuditEventFilters } from '../../audit/search/AuditEventFilters';
import AuditEventList, { AUDIT_EVENTS_PAGE_SIZE } from '../../audit/AuditEventList';
import AuditEventsView, { AuditEventResults } from '../../audit/AuditEventsView';
import { useAuditEventsRefetch } from '../../audit/useAuditEventsRefetch';
import NamespaceBreadcrumbs from '../NamespaceBreadcrumbs';
import { NamespaceAuditEventsFragment_namespace$key } from './__generated__/NamespaceAuditEventsFragment_namespace.graphql';
import { NamespaceAuditEventsPaginationQuery } from './__generated__/NamespaceAuditEventsPaginationQuery.graphql';
import { NamespaceAuditEventsQuery } from './__generated__/NamespaceAuditEventsQuery.graphql';
import { NamespaceAuditEventsResultsFragment_namespace$key } from './__generated__/NamespaceAuditEventsResultsFragment_namespace.graphql';

const DESCRIPTION = 'An audit event is a tamper-evident record of an action taken in Tharsis: who performed it, which resource it affected, ' +
    'when it happened, and whether it succeeded.';

// The query loads the namespace by its ID, as the fragment's refetch query does, so a refetch from the store alone
// finds what the fetch wrote.
const query = graphql`
    query NamespaceAuditEventsQuery($id: String!, $first: Int, $after: String, $timeRangeStart: Time, $timeRangeEnd: Time, $actions: [String!], $actorId: String, $actorTypes: [ActorType!], $resourceTypes: [AuditEventTargetType!], $results: [AuditEventOutcomeResult!], $adminModeOnly: Boolean, $targetId: ID, $requestId: String, $actorIp: String, $includeDescendants: Boolean) {
        node(id: $id) {
            ... on Namespace @alias(as: "namespace") {
                ...NamespaceAuditEventsResultsFragment_namespace
            }
        }
    }
`;

interface ResultsProps {
    namespaceId: string
    filterVariables: AuditEventFilterVariables
    onClearFilters: () => void
}

function NamespaceAuditEventResults({ namespaceId, filterVariables, onClearFilters }: ResultsProps) {
    const variables = useMemo(() => ({ id: namespaceId, first: AUDIT_EVENTS_PAGE_SIZE, ...filterVariables }), [namespaceId, filterVariables]);
    // The first results load with the page; later filters are fetched without suspending.
    const [initialVariables] = useState(variables);

    const queryData = useLazyLoadQuery<NamespaceAuditEventsQuery>(query, initialVariables, { fetchPolicy: 'store-and-network' });

    const { data, loadNext, hasNext, refetch } = usePaginationFragment<NamespaceAuditEventsPaginationQuery, NamespaceAuditEventsResultsFragment_namespace$key>(graphql`
        fragment NamespaceAuditEventsResultsFragment_namespace on Namespace
        @refetchable(queryName: "NamespaceAuditEventsPaginationQuery") {
            auditEvents(first: $first, after: $after, timeRangeStart: $timeRangeStart, timeRangeEnd: $timeRangeEnd, actions: $actions, actorId: $actorId, actorTypes: $actorTypes, resourceTypes: $resourceTypes, results: $results, adminModeOnly: $adminModeOnly, targetId: $targetId, requestId: $requestId, actorIp: $actorIp, includeDescendants: $includeDescendants)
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

    const { isRefreshing, error } = useAuditEventsRefetch(query, variables, refetch);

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

interface Props {
    fragmentRef: NamespaceAuditEventsFragment_namespace$key
}

// NamespaceAuditEvents is the Audit Events tab of a group or workspace: the latest events for it and
// everything under it, from its root group's current log.
function NamespaceAuditEvents({ fragmentRef }: Props) {
    const namespace = useFragment<NamespaceAuditEventsFragment_namespace$key>(graphql`
        fragment NamespaceAuditEventsFragment_namespace on Namespace {
            __typename
            id
            fullPath
        }
    `, fragmentRef);

    const { filters, variables, setFilters } = useAuditEventFilters(NAMESPACE_MAX_DAYS);

    return (
        <AuditEventsView
            breadcrumbs={<NamespaceBreadcrumbs
                namespacePath={namespace.fullPath}
                childRoutes={[{ title: 'audit events', path: 'audit_events' }]}
            />}
            description={DESCRIPTION}
            filters={filters}
            onFiltersChange={setFilters}
            namespacePath={namespace.fullPath}
            maxDays={NAMESPACE_MAX_DAYS}
            descendantsLabel={namespace.__typename === 'Group' ? "Only this group's own events" : undefined}
            // A workspace's service accounts are its group's.
            actorGroupPath={namespace.__typename === 'Group' ? namespace.fullPath : namespace.fullPath.split('/').slice(0, -1).join('/')}
        >
            <NamespaceAuditEventResults
                namespaceId={namespace.id}
                filterVariables={variables}
                onClearFilters={() => setFilters(DEFAULT_AUDIT_EVENT_FILTERS)}
            />
        </AuditEventsView>
    );
}

export default NamespaceAuditEvents;
