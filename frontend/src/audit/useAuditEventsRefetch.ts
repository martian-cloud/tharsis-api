import { useEffect, useRef, useState } from 'react';
import { fetchQuery, GraphQLTaggedNode, useRelayEnvironment } from 'react-relay/hooks';
import { Variables } from 'relay-runtime';

// useAuditEventsRefetch keeps an audit event page's results in step with its filters without suspending, as the
// app's other searchable lists do. The page loads its first results with useLazyLoadQuery; when the variables change,
// this fetches query with them and, once the response is in the store, refetches the page's pagination fragment from
// the store alone, so the old results stay on screen meanwhile. A fetch the API rejects, such as for a malformed IP
// address, is reported as error and leaves the old results in place.
//
// The variables must keep their identity until the filters change, and must suit both query and the fragment's
// refetch query, so the refetch reads the records the fetch wrote.
export function useAuditEventsRefetch(
    query: GraphQLTaggedNode,
    variables: Variables,
    refetch: (variables: Variables, options: { fetchPolicy: 'store-only' }) => unknown,
): { isRefreshing: boolean, error: string | null } {
    const environment = useRelayEnvironment();
    const [isRefreshing, setIsRefreshing] = useState(false);
    const [error, setError] = useState<string | null>(null);
    // The variables the shown results are for: the first query's, then each completed fetch's.
    const shown = useRef(variables);
    // The latest refetch, so a new refetch function doesn't restart a fetch in flight.
    const refetchRef = useRef(refetch);
    refetchRef.current = refetch;

    useEffect(() => {
        if (variables === shown.current) {
            return;
        }

        setIsRefreshing(true);
        // A later change unsubscribes, so a slow response can't replace newer results.
        const subscription = fetchQuery(environment, query, variables).subscribe({
            complete: () => {
                shown.current = variables;
                setIsRefreshing(false);
                setError(null);
                refetchRef.current(variables, { fetchPolicy: 'store-only' });
            },
            error: (err: Error) => {
                setIsRefreshing(false);
                setError(err.message);
            },
        });

        return () => subscription.unsubscribe();
    }, [environment, query, variables]);

    return { isRefreshing, error };
}
