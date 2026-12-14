import { SearchConfig } from '../../common/search/searchFields';
import { ParsedQuery, parseSearchQuery } from '../../common/search/searchQuery';
import { AuditEventFilterState } from './AuditEventFilters';
import { canHideCommonEvents, commonEventsHidden, setCommonEventsHidden } from './commonEvents';
import { matchingActions, SEARCH_FIELDS, SearchContext } from './auditEventSearchFields';

export { normalize, termOption } from '../../common/search/searchQuery';

// AUDIT_EVENT_SEARCH is the search bar over audit events. Words typed without a key add the catalog actions they
// match.
export const AUDIT_EVENT_SEARCH: SearchConfig<AuditEventFilterState, SearchContext> = {
    fields: SEARCH_FIELDS,
    freeText: {
        field: 'action',
        match: { find: (text, context) => matchingActions(context.catalogActions, text), one: 'action', many: 'actions' },
    },
    quickFilters: [{
        key: 'hideCommon',
        label: 'Hide common events',
        checked: commonEventsHidden,
        available: canHideCommonEvents,
        set: setCommonEventsHidden,
    }],
};

// parseAuditEventQuery applies a query such as "result:denied type:service_account membership" to the filters: each
// key:value sets one of the search bar's fields, and each other word adds the catalog actions it matches. A leading -
// excludes the term's values instead, as in -type:job or -membership.
export function parseAuditEventQuery(query: string, filters: AuditEventFilterState, context: SearchContext): ParsedQuery<AuditEventFilterState> {
    return parseSearchQuery(AUDIT_EVENT_SEARCH, query, filters, context);
}
