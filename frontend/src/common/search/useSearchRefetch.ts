import { useEffect, useRef, useState } from 'react';
import { fetchQuery, GraphQLTaggedNode, useRelayEnvironment } from 'react-relay/hooks';
import { Variables } from 'relay-runtime';

// Refetches without suspending so old results stay visible. Variables are compared by value and must suit both the
// query and the fragment's refetch query, so the refetch reads what the fetch wrote.
export function useSearchRefetch(
    query: GraphQLTaggedNode,
    variables: Variables,
    refetch: (variables: Variables, options: { fetchPolicy: 'store-only' }) => unknown,
): { isRefreshing: boolean, error: string | null } {
    const environment = useRelayEnvironment();
    const [isRefreshing, setIsRefreshing] = useState(false);
    const [error, setError] = useState<string | null>(null);
    const key = JSON.stringify(variables);
    // The variables the shown results are for: the first query's, then each completed fetch's.
    const shownKey = useRef(key);
    // The latest refetch, so a new refetch function doesn't restart a fetch in flight.
    const refetchRef = useRef(refetch);
    refetchRef.current = refetch;

    useEffect(() => {
        if (key === shownKey.current) {
            // Returning to the shown variables (A, B, back to A) cancels B's fetch, so nothing else would clear this.
            setIsRefreshing(false);
            setError(null);
            return;
        }

        const next: Variables = JSON.parse(key);
        setIsRefreshing(true);
        // A later change unsubscribes, so a slow response can't replace newer results.
        const subscription = fetchQuery(environment, query, next).subscribe({
            complete: () => {
                shownKey.current = key;
                setIsRefreshing(false);
                setError(null);
                refetchRef.current(next, { fetchPolicy: 'store-only' });
            },
            error: (err: Error) => {
                setIsRefreshing(false);
                setError(err.message);
            },
        });

        return () => subscription.unsubscribe();
    }, [environment, query, key]);

    return { isRefreshing, error };
}
