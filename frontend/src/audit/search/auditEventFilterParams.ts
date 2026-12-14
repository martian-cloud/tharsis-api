import { AuditEventFilterState, DEFAULT_AUDIT_EVENT_FILTERS, TIME_WINDOWS } from './AuditEventFilters';
import { normalize, termOption } from './auditEventQuery';
import { applyTerm, isExcluded, SEARCH_FIELDS, SearchContext, SearchField, SearchOption } from './auditEventSearchFields';

// A search is kept in the URL, so it can be shared as a link: each of the search bar's fields as one parameter per
// value, under the key and in the form typed for it, as in ?result=denied&type=service_account&actor=<global ID>
// and -action=run.create for a value left out, and the time range as time=30d, or from and to for a custom range.
// Defaults are left out.

const TIME_PARAM = 'time';
const FROM_PARAM = 'from';
const TO_PARAM = 'to';

type TimeRange = Pick<AuditEventFilterState, 'timeWindow' | 'customRange'>;

// KnownOptions are options the URL holds only the value of, such as an actor's name for its ID, or whether a
// namespace is a group. They are keyed by optionKey.
export type KnownOptions = ReadonlyMap<string, SearchOption>;

export const optionKey = (field: SearchField, value: string) => `${field.key}:${value}`;

export interface FiltersFromParams {
    filters: AuditEventFilterState
    // errors say why values in the URL weren't used.
    errors: string[]
}

// timeRangeFromParams reads the time range, falling back to the default window for anything it can't use.
export function timeRangeFromParams(params: URLSearchParams): TimeRange {
    const from = params.get(FROM_PARAM);
    const to = params.get(TO_PARAM);
    const start = from ? new Date(from) : null;
    const end = to ? new Date(to) : null;
    if (start && end && !isNaN(start.getTime()) && !isNaN(end.getTime()) && start < end) {
        return { timeWindow: 'custom', customRange: { start: start.toISOString(), end: end.toISOString() } };
    }
    const timeWindow = TIME_WINDOWS.find(w => w.value === params.get(TIME_PARAM))?.value ?? DEFAULT_AUDIT_EVENT_FILTERS.timeWindow;
    return { timeWindow, customRange: null };
}

const isAvailable = (field: SearchField, context: SearchContext) => field.available?.(context) ?? true;

// filtersFromParams reads the filters from the URL. Values are checked as typed key:value terms are, and a known
// option takes the place of its bare value. Every value is read before the fields the view doesn't offer are left
// out, since what it offers can depend on the filters, as the scope does on the namespace. Other parameters are
// ignored.
export function filtersFromParams(
    params: URLSearchParams,
    known: KnownOptions,
    contextFor: (filters: AuditEventFilterState) => SearchContext,
): FiltersFromParams {
    const errors: string[] = [];
    let filters: AuditEventFilterState = { ...DEFAULT_AUDIT_EVENT_FILTERS, ...timeRangeFromParams(params) };

    // List values are checked against the catalog, which doesn't depend on the filters.
    const listContext = contextFor(filters);
    for (const field of SEARCH_FIELDS) {
        for (const excluded of [false, true]) {
            for (const value of params.getAll(paramKey(field, excluded)).filter(Boolean)) {
                const knownOption = known.get(optionKey(field, value));
                const parsed = knownOption ? { option: knownOption } : termOption(field, value, listContext);
                const applied = 'error' in parsed ? parsed : applyTerm(filters, field, parsed.option, excluded, listContext);
                if ('error' in applied) {
                    errors.push(applied.error);
                } else {
                    filters = applied.filters;
                }
            }
        }
    }

    // The context is worked out again after each field is left out, as a later field can depend on it.
    for (const field of SEARCH_FIELDS) {
        const context = contextFor(filters);
        if (!isAvailable(field, context) && field.selected(filters, context).length > 0) {
            errors.push(`${field.title} isn't available here`);
            filters = field.clear(filters);
        }
    }

    return { filters, errors };
}

const paramKey = (field: SearchField, excluded: boolean) => excluded ? `-${field.queryKey}` : field.queryKey;

// filtersToParams writes the filters to the URL's parameters, in place of any written before, keeping the others.
export function filtersToParams(filters: AuditEventFilterState, context: SearchContext, params: URLSearchParams): URLSearchParams {
    const next = new URLSearchParams(params);
    [TIME_PARAM, FROM_PARAM, TO_PARAM, ...SEARCH_FIELDS.flatMap(field => [paramKey(field, false), paramKey(field, true)])]
        .forEach(key => next.delete(key));

    if (filters.timeWindow === 'custom' && filters.customRange) {
        next.set(FROM_PARAM, filters.customRange.start);
        next.set(TO_PARAM, filters.customRange.end);
    } else if (filters.timeWindow !== DEFAULT_AUDIT_EVENT_FILTERS.timeWindow) {
        next.set(TIME_PARAM, filters.timeWindow);
    }

    for (const field of SEARCH_FIELDS) {
        const key = paramKey(field, isExcluded(filters, field));
        for (const option of field.selected(filters, context)) {
            // List values are written as they're typed, such as denied for DENIED.
            next.append(key, field.suggestions.kind === 'list' ? normalize(option.value) : option.value);
        }
    }
    return next;
}

// filtersSearch is the query string that opens a list page with the filters set, such as from an event's own page.
// Values are written by value alone, so it needs none of the list's context.
export function filtersSearch(filters: AuditEventFilterState): string {
    return filtersToParams(filters, { catalogActions: [] }, new URLSearchParams()).toString();
}

// withKnownOptions adds the options the filters hold more of than the URL can, such as an actor chosen by name. It
// returns known itself when there's nothing new.
export function withKnownOptions(known: KnownOptions, filters: AuditEventFilterState, context: SearchContext): KnownOptions {
    let next: Map<string, SearchOption> | null = null;
    for (const field of SEARCH_FIELDS) {
        // A list field's values read back into their options from the list.
        if (field.suggestions.kind === 'list') {
            continue;
        }
        for (const option of field.selected(filters, context)) {
            const key = optionKey(field, option.value);
            const current = known.get(key);
            const holdsMore = option.label !== option.value || option.description !== undefined;
            if (holdsMore && (current?.label !== option.label || current?.description !== option.description)) {
                next ??= new Map(known);
                next.set(key, option);
            }
        }
    }
    return next ?? known;
}
