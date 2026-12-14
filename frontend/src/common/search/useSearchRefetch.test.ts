import { act, renderHook } from '@testing-library/react';
import { Variables } from 'relay-runtime';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { useSearchRefetch } from './useSearchRefetch';

interface Observer { complete: () => void, error: (err: Error) => void }

const fetches: { variables: Variables, observer: Observer, unsubscribe: ReturnType<typeof vi.fn> }[] = [];

vi.mock('react-relay/hooks', () => {
    // Stable, as a real environment is; a new one would restart the effect.
    const environment = {};
    return {
        useRelayEnvironment: () => environment,
        fetchQuery: (_env: unknown, _query: unknown, variables: Variables) => ({
            subscribe: (observer: Observer) => {
                const unsubscribe = vi.fn();
                fetches.push({ variables, observer, unsubscribe });
                return { unsubscribe };
            },
        }),
    };
});

const query = {} as never;

function setup(initial: Variables) {
    const refetch = vi.fn();
    const hook = renderHook(({ variables }) => useSearchRefetch(query, variables, refetch), { initialProps: { variables: initial } });
    return { ...hook, refetch };
}

describe('useSearchRefetch', () => {
    afterEach(() => {
        fetches.length = 0;
    });

    it('does not fetch for equal variables built anew', () => {
        const { rerender, result } = setup({ first: 50, filter: { type: 'aws' } });

        rerender({ variables: { first: 50, filter: { type: 'aws' } } });

        expect(fetches).toHaveLength(0);
        expect(result.current.isRefreshing).toBe(false);
    });

    it('fetches changed variables, then refetches them from the store', () => {
        const { rerender, result, refetch } = setup({ filter: 'a' });

        rerender({ variables: { filter: 'b' } });
        expect(fetches).toHaveLength(1);
        expect(result.current.isRefreshing).toBe(true);

        act(() => fetches[0].observer.complete());

        expect(refetch).toHaveBeenCalledWith({ filter: 'b' }, { fetchPolicy: 'store-only' });
        expect(result.current.isRefreshing).toBe(false);

        // The fetched variables are now the shown ones.
        rerender({ variables: { filter: 'b' } });
        expect(fetches).toHaveLength(1);
    });

    it('cancels the fetch when the variables return to the shown ones', () => {
        const { rerender, result, refetch } = setup({ filter: 'a' });

        rerender({ variables: { filter: 'b' } });
        rerender({ variables: { filter: 'a' } });

        expect(fetches).toHaveLength(1);
        expect(fetches[0].unsubscribe).toHaveBeenCalled();
        expect(result.current.isRefreshing).toBe(false);
        expect(refetch).not.toHaveBeenCalled();
    });

    it('reports a rejected fetch and keeps the shown results', () => {
        const { rerender, result, refetch } = setup({ ip: null });

        rerender({ variables: { ip: 'bad' } });
        act(() => fetches[0].observer.error(new Error('invalid IP address')));

        expect(result.current.error).toBe('invalid IP address');
        expect(result.current.isRefreshing).toBe(false);
        expect(refetch).not.toHaveBeenCalled();
    });
});
