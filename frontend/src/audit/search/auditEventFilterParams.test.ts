import { describe, expect, it } from 'vitest';
import { AuditEventFilterState, DEFAULT_AUDIT_EVENT_FILTERS } from './AuditEventFilters';
import { filtersFromParams, filtersSearch, filtersToParams, KnownOptions, optionKey, timeRangeFromParams, withKnownOptions } from './auditEventFilterParams';
import { fieldByKey, SearchContext } from './auditEventSearchFields';

const ACTIONS = ['workspace.update', 'variable.update', 'service_account.login'];

// Global IDs are the URL-safe base64 of a model type code, an underscore and the record's ID.
const USER_ID = btoa('U_1b2c3d4e-5f60-4718-8293-a4b5c6d7e8f9').replace(/=+$/, '');

const START = '2026-11-01T00:00:00.000Z';
const END = '2026-11-02T00:00:00.000Z';

const NONE: KnownOptions = new Map();

// The admin feed's context: the namespace field, and the scope once the namespace may be a group.
const feedContext = (filters: AuditEventFilterState): SearchContext => ({
    catalogActions: ACTIONS,
    namespaceFilter: true,
    descendantsLabel: filters.namespace && filters.namespace.type !== 'workspace' ? "Only the group's own events" : undefined,
});
const namespaceContext = (): SearchContext => ({ catalogActions: ACTIONS });

const read = (query: string, contextFor = feedContext, known = NONE) =>
    filtersFromParams(new URLSearchParams(query), known, contextFor);

describe('timeRangeFromParams', () => {
    it('reads a window or a custom range, and falls back to the default window', () => {
        expect(timeRangeFromParams(new URLSearchParams('time=30d'))).toEqual({ timeWindow: '30d', customRange: null });
        expect(timeRangeFromParams(new URLSearchParams(`from=${START}&to=${END}`)))
            .toEqual({ timeWindow: 'custom', customRange: { start: START, end: END } });
        expect(timeRangeFromParams(new URLSearchParams('time=1y')).timeWindow).toBe('7d');
        expect(timeRangeFromParams(new URLSearchParams(`from=soon&to=${END}`)).timeWindow).toBe('7d');
        expect(timeRangeFromParams(new URLSearchParams(`from=${END}&to=${START}`)).timeWindow).toBe('7d');
    });
});

describe('filtersFromParams', () => {
    it('reads each field from its key, as typed', () => {
        const { filters, errors } = read(`result=denied&result=failure&type=service_account&resource_type=workspace&action=variable.update&admin=true&actor=${USER_ID}&namespace=acme/prod&scope=own&time=1d`);
        expect(errors).toEqual([]);
        expect(filters).toMatchObject({
            results: ['DENIED', 'FAILURE'],
            actorTypes: ['SERVICE_ACCOUNT'],
            resourceTypes: ['WORKSPACE'],
            actions: ['variable.update'],
            adminModeOnly: true,
            actor: { principalId: USER_ID, label: USER_ID },
            namespace: { fullPath: 'acme/prod', type: null },
            includeDescendants: false,
            timeWindow: '1d',
        });
    });

    it('reads excluded values from their key with a leading -', () => {
        const { filters, errors } = read(`-result=success&-type=job&-actor=${USER_ID}&action=variable.update`);
        expect(errors).toEqual([]);
        expect(filters).toMatchObject({ results: ['SUCCESS'], actorTypes: ['JOB'], actions: ['variable.update'], actor: { principalId: USER_ID } });
        expect(filters.excluded).toEqual(['result', 'actorType', 'actor']);
        expect(read('-request=req-1').errors).toEqual(["Request can't be excluded"]);

        const written = filtersToParams(filters, feedContext(filters), new URLSearchParams()).toString();
        expect(written).toBe(`action=variable.update&-result=success&-type=job&-actor=${USER_ID}`);
        expect(read(written).filters).toEqual(filters);
    });

    it('reads the system log, which leaves out the namespace', () => {
        expect(read('log=system').filters).toMatchObject({ systemLogOnly: true, namespace: null });
        expect(read('namespace=acme&log=system&scope=own').filters)
            .toMatchObject({ systemLogOnly: false, namespace: { fullPath: 'acme' }, includeDescendants: false });
        expect(read('log=system', namespaceContext).errors).toEqual(["Log isn't available here"]);
    });

    it('leaves out values it cannot use, saying why, and ignores other parameters', () => {
        const { filters, errors } = read('result=maybe&action=widget.spin&actor=not-an-id&tab=settings&result=success');
        expect(filters.results).toEqual(['SUCCESS']);
        expect(filters.actions).toEqual([]);
        expect(filters.actor).toBeNull();
        expect(errors).toHaveLength(3);
    });

    it('leaves out fields the view does not offer', () => {
        // Leaving out the namespace takes its scope with it.
        const { filters, errors } = read('namespace=acme/prod&scope=own&ip=203.0.113.7', namespaceContext);
        expect(filters.namespace).toBeNull();
        expect(filters.includeDescendants).toBe(true);
        expect(filters.actorIp).toBeNull();
        expect(errors).toEqual(["IP address isn't available here", "Namespace isn't available here"]);

        expect(read('scope=own', namespaceContext).errors).toEqual(["Scope isn't available here"]);
    });

    it('reads the scope whatever the order, and drops it for a workspace', () => {
        expect(read('scope=own&namespace=acme/prod').filters.includeDescendants).toBe(false);

        const workspace: KnownOptions = new Map([[optionKey(fieldByKey('namespace'), 'acme/prod/api'),
            { value: 'acme/prod/api', label: 'acme/prod/api', description: 'workspace' }]]);
        const { filters, errors } = read('namespace=acme/prod/api&scope=own', feedContext, workspace);
        expect(filters.namespace).toEqual({ fullPath: 'acme/prod/api', type: 'workspace' });
        expect(filters.includeDescendants).toBe(true);
        expect(errors).toEqual(["Scope isn't available here"]);
    });

    it('uses a known option in place of its bare value', () => {
        const known: KnownOptions = new Map([[optionKey(fieldByKey('actor'), USER_ID), { value: USER_ID, label: 'alice' }]]);
        expect(read(`actor=${USER_ID}`, feedContext, known).filters.actor).toEqual({ principalId: USER_ID, label: 'alice' });
    });
});

describe('filtersToParams', () => {
    it('writes what filtersFromParams reads back, leaving out defaults and keeping other parameters', () => {
        const filters: AuditEventFilterState = {
            ...DEFAULT_AUDIT_EVENT_FILTERS,
            timeWindow: 'custom',
            customRange: { start: START, end: END },
            results: ['DENIED'],
            actorTypes: ['VCS_PROVIDER'],
            actor: { principalId: USER_ID, label: 'alice' },
            namespace: { fullPath: 'acme/prod', type: 'group' },
            includeDescendants: false,
        };
        const params = filtersToParams(filters, feedContext(filters), new URLSearchParams('tab=settings&result=failure'));
        expect(params.get('tab')).toBe('settings');
        expect(params.getAll('result')).toEqual(['denied']);
        expect(params.get('type')).toBe('vcs_provider');

        const known = withKnownOptions(NONE, filters, feedContext(filters));
        expect(read(params.toString(), feedContext, known)).toEqual({ filters, errors: [] });
    });

    it('leaves the default window out', () => {
        expect(filtersToParams(DEFAULT_AUDIT_EVENT_FILTERS, feedContext(DEFAULT_AUDIT_EVENT_FILTERS), new URLSearchParams('time=30d')).toString()).toBe('');
    });
});

describe('filtersSearch', () => {
    it('writes the filters without the list\'s context, and nothing for the defaults', () => {
        expect(filtersSearch({ ...DEFAULT_AUDIT_EVENT_FILTERS, resourceTypes: ['WORKSPACE'], actor: { principalId: USER_ID, label: 'alice' } }))
            .toBe(`resource_type=workspace&actor=${USER_ID}`);
        expect(filtersSearch(DEFAULT_AUDIT_EVENT_FILTERS)).toBe('');
    });
});

describe('withKnownOptions', () => {
    it('remembers only options that hold more than their value, and keeps its identity when nothing is new', () => {
        const filters = { ...DEFAULT_AUDIT_EVENT_FILTERS, actor: { principalId: USER_ID, label: 'alice' }, requestId: 'req-1', results: ['DENIED' as const] };
        const known = withKnownOptions(NONE, filters, feedContext(filters));
        expect([...known.keys()]).toEqual([optionKey(fieldByKey('actor'), USER_ID)]);
        expect(withKnownOptions(known, filters, feedContext(filters))).toBe(known);
    });
});
