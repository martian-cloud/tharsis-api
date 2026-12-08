import { describe, expect, it } from 'vitest';
import { DEFAULT_AUDIT_EVENT_FILTERS } from './AuditEventFilters';
import { SearchContext } from './auditEventSearchFields';
import { canHideCommonEvents, commonActions, commonEventsHidden, setCommonEventsHidden } from './commonEvents';

const ACTIONS = ['job.claim', 'service_account.login', 'user.login', 'user.logout', 'run.create', 'variable.update'];
const namespaceView: SearchContext = { catalogActions: ACTIONS };
const adminFeed: SearchContext = { catalogActions: ACTIONS, namespaceFilter: true };

describe('commonActions', () => {
    it('offers the catalog\'s common actions, with user sign-ins only where the system log is read', () => {
        expect(commonActions(namespaceView).map(o => o.value)).toEqual(['service_account.login', 'job.claim']);
        expect(commonActions(adminFeed).map(o => o.value)).toEqual(['service_account.login', 'job.claim', 'user.login', 'user.logout']);
    });
});

describe('setCommonEventsHidden', () => {
    it('excludes the common actions alongside those already excluded, and shows them again', () => {
        const excluding = { ...DEFAULT_AUDIT_EVENT_FILTERS, actions: ['variable.update'], excluded: ['action' as const] };
        const hidden = setCommonEventsHidden(excluding, true, namespaceView);
        expect(hidden.actions).toEqual(['variable.update', 'service_account.login', 'job.claim']);
        expect(commonEventsHidden(hidden, namespaceView)).toBe(true);

        const shown = setCommonEventsHidden(hidden, false, namespaceView);
        expect(shown).toEqual(excluding);
        expect(commonEventsHidden(shown, namespaceView)).toBe(false);
    });

    it('leaves no action filter once it shows them again', () => {
        const hidden = setCommonEventsHidden(DEFAULT_AUDIT_EVENT_FILTERS, true, namespaceView);
        expect(hidden.excluded).toEqual(['action']);
        expect(setCommonEventsHidden(hidden, false, namespaceView)).toEqual(DEFAULT_AUDIT_EVENT_FILTERS);
    });

    it('is unavailable while the action filter chooses the actions shown', () => {
        const choosing = { ...DEFAULT_AUDIT_EVENT_FILTERS, actions: ['run.create'] };
        expect(canHideCommonEvents(choosing, namespaceView)).toBe(false);
        expect(canHideCommonEvents(DEFAULT_AUDIT_EVENT_FILTERS, namespaceView)).toBe(true);
        expect(canHideCommonEvents(DEFAULT_AUDIT_EVENT_FILTERS, { catalogActions: ['run.create'] })).toBe(false);
    });
});
