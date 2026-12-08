import { useCallback, useContext, useMemo, useState } from 'react';
import { useSearchParams } from 'react-router-dom';
import { UserContext } from '../../UserContext';
import {
    AuditEventFilterState, AuditEventFilterInput, toFilterInput, withinMaxDays,
} from './AuditEventFilters';
import { filtersFromParams, filtersToParams, KnownOptions, optionKey, withKnownOptions } from './auditEventFilterParams';
import { SearchContext, SearchField, SearchOption } from './auditEventSearchFields';
import { useAuditEventActions } from './useAuditEventActions';
import { useResolvedOptions } from './useResolvedOptions';

// AuditEventViewOptions are what an audit event page reads and offers, which can depend on its filters, as the
// admin feed's do on its namespace.
export interface AuditEventViewOptions {
    // maxDays is the longest time range the view can search.
    maxDays: number
    // namespacePath is the namespace the view reads, or null for every log.
    namespacePath: string | null
    // systemLogOnly is set when the view reads only the system log.
    systemLogOnly?: boolean
    // eventsPath is the page's path; each event's own page is under it.
    eventsPath: string
    // actorGroupPath is the group whose service accounts the actor filter can find; null finds users only.
    actorGroupPath: string | null
    // descendantsLabel, when set, offers to leave out the namespace's descendants, labelled with it.
    descendantsLabel?: string
    // namespaceFilter offers to narrow the view to a namespace, for a view that reads every log.
    namespaceFilter?: boolean
}

export interface AuditEventSearch {
    filters: AuditEventFilterState
    filter: AuditEventFilterInput
    view: AuditEventViewOptions
    // context is what the search bar offers for the filters.
    context: SearchContext
    // errors say why filters in the URL weren't used, such as a field the view doesn't offer.
    errors: string[]
    setFilters: (filters: AuditEventFilterState) => void
}

// The filter input doesn't read the actor's and target's labels, so they're left out of what recomputes them.
const withoutLabels = (filters: AuditEventFilterState): AuditEventFilterState => ({
    ...filters,
    actor: filters.actor && { ...filters.actor, label: '' },
    target: filters.target && { ...filters.target, label: '' },
});

// useAuditEventSearch keeps the filters in the URL so a search can be shared and Back undoes a change. viewFor must
// be stable; it suspends until the action catalog loads, which URL values are checked against.
export function useAuditEventSearch(viewFor: (filters: AuditEventFilterState) => AuditEventViewOptions): AuditEventSearch {
    const catalogActions = useAuditEventActions();
    const user = useContext(UserContext);
    // The API lets only system admins in admin mode search by IP.
    const ipSearch = !!user.admin && !!user.adminModeEnabled;
    const [searchParams, setSearchParams] = useSearchParams();
    const [known, setKnown] = useState<KnownOptions>(() => new Map());

    const contextFor = useCallback((filters: AuditEventFilterState): SearchContext => {
        const { descendantsLabel, namespaceFilter } = viewFor(filters);
        return { catalogActions, ipSearch, descendantsLabel, namespaceFilter };
    }, [viewFor, catalogActions, ipSearch]);

    const query = searchParams.toString();
    const read = useMemo(() => filtersFromParams(new URLSearchParams(query), known, contextFor), [query, known, contextFor]);
    const view = viewFor(read.filters);
    const filters = useMemo(() => withinMaxDays(read.filters, view.maxDays), [read.filters, view.maxDays]);
    const context = useMemo(() => contextFor(filters), [contextFor, filters]);

    const values = JSON.stringify(withoutLabels(filters));
    const filter = useMemo(() => toFilterInput(JSON.parse(values), view.maxDays), [values, view.maxDays]);

    const remember = useCallback((field: SearchField, option: SearchOption) => {
        setKnown(current => new Map(current).set(optionKey(field, option.value), option));
    }, []);
    useResolvedOptions(filters, known, {
        namespacePath: view.namespacePath,
        timeRangeStart: filter.timeRangeStart,
        timeRangeEnd: filter.timeRangeEnd,
    }, remember);

    const setFilters = useCallback((next: AuditEventFilterState) => {
        const nextContext = contextFor(next);
        setKnown(current => withKnownOptions(current, next, nextContext));
        const params = filtersToParams(next, nextContext, searchParams);
        if (params.toString() !== searchParams.toString()) {
            setSearchParams(params);
        }
    }, [contextFor, searchParams, setSearchParams]);

    return { filters, filter, view, context, errors: read.errors, setFilters };
}
