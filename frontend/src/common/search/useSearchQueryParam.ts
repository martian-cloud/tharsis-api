import { useCallback, useMemo } from 'react';
import { useSearchParams } from 'react-router-dom';
import { SearchConfig } from './searchFields';
import { formatSearchQuery, parseSearchQuery } from './searchQuery';

// useSearchQueryParam keeps a search bar's filters in one URL parameter, as the text typed for them, such as
// ?q=provider:hashicorp/aws+version:>=5.0.0, so a search can be shared and Back undoes a change. errors say why terms
// in the URL weren't used. empty and context should be stable.
export function useSearchQueryParam<F, C>(config: SearchConfig<F, C>, empty: F, context: C, param = 'q') {
    const [searchParams, setSearchParams] = useSearchParams();
    const query = searchParams.get(param) ?? '';
    const parsed = useMemo(() => parseSearchQuery(config, query, empty, context), [config, query, empty, context]);

    const setFilters = useCallback((filters: F) => {
        const text = formatSearchQuery(config, filters, context);
        // An unchanged search adds no history entry for Back to step through.
        if (text === query) {
            return;
        }
        const next = new URLSearchParams(searchParams);
        if (text) {
            next.set(param, text);
        } else {
            next.delete(param);
        }
        setSearchParams(next);
    }, [config, context, param, query, searchParams, setSearchParams]);

    return { filters: parsed.filters, errors: parsed.errors, setFilters };
}
