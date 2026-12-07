import { actionTitle } from '../auditEventSummary';
import { AuditEventFilterState } from './AuditEventFilters';
import { applyTerm, fieldByKey, isExcluded, SearchContext, SearchOption } from './auditEventSearchFields';

// Common actions happen on every sign-in and every job, so they far outnumber the changes people and automation
// make. The search bar's quick filter hides them by excluding them in the action filter, where the chip shows and
// edits them.
const COMMON_ACTIONS = [
    'service_account.login',
    'job.claim',
    'managed_identity.credentials_issue',
    'federated_registry.tokens_issue',
];

// Written only to the system log, which only the admin feed reads.
const SYSTEM_LOG_COMMON_ACTIONS = ['user.login', 'user.logout'];

const ACTION_FIELD = fieldByKey('action');

// commonActions are the common actions the view can show, as options of the action field.
export function commonActions(context: SearchContext): SearchOption[] {
    return [...COMMON_ACTIONS, ...(context.namespaceFilter ? SYSTEM_LOG_COMMON_ACTIONS : [])]
        .filter(action => context.catalogActions.includes(action))
        .map(action => ({ value: action, label: actionTitle(action), description: action }));
}

// commonEventsHidden reports whether the filters exclude every common action.
export function commonEventsHidden(filters: AuditEventFilterState, context: SearchContext): boolean {
    const actions = commonActions(context);
    return actions.length > 0 && isExcluded(filters, ACTION_FIELD) && actions.every(option => filters.actions.includes(option.value));
}

// canHideCommonEvents is false while the action filter matches chosen actions, as the common ones are hidden
// then only if chosen.
export function canHideCommonEvents(filters: AuditEventFilterState, context: SearchContext): boolean {
    return commonActions(context).length > 0 && (filters.actions.length === 0 || isExcluded(filters, ACTION_FIELD));
}

// setCommonEventsHidden excludes the common actions, alongside any actions already excluded, or stops excluding
// them and keeps the rest.
export function setCommonEventsHidden(filters: AuditEventFilterState, hidden: boolean, context: SearchContext): AuditEventFilterState {
    return commonActions(context).reduce((current, option) => {
        if (!hidden) {
            return isExcluded(current, ACTION_FIELD) ? ACTION_FIELD.remove(current, option) : current;
        }
        const applied = applyTerm(current, ACTION_FIELD, option, true, context);
        return 'error' in applied ? current : applied.filters;
    }, filters);
}
