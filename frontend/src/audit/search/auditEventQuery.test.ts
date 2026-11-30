import { describe, expect, it } from 'vitest';
import { DEFAULT_AUDIT_EVENT_FILTERS } from './AuditEventFilters';
import { parseAuditEventQuery } from './auditEventQuery';
import { SearchContext } from './auditEventSearchFields';

const ACTIONS = ['namespace_membership.update', 'user.admin_mode_activate', 'user.admin_mode_deactivate', 'service_account.login'];

// Global IDs are the URL-safe base64 of a model type code, an underscore and the record's ID.
const WORKSPACE_ID = btoa('W_7c2d4e6f-8a9b-4c0d-9e1f-2a3b4c5d6e7f').replace(/=+$/, '');
const USER_ID = btoa('U_1b2c3d4e-5f60-4718-8293-a4b5c6d7e8f9').replace(/=+$/, '');

const parse = (query: string, context: Partial<SearchContext> = {}) =>
    parseAuditEventQuery(query, DEFAULT_AUDIT_EVENT_FILTERS, { catalogActions: ACTIONS, ...context });

describe('parseAuditEventQuery', () => {
    it('sets a filter for each key', () => {
        const { filters, errors } = parse(`result:denied result:failure type:service_account resource:user admin:true request:req-1 target:${WORKSPACE_ID} actor:${USER_ID}`);
        expect(errors).toEqual([]);
        expect(filters.results).toEqual(['DENIED', 'FAILURE']);
        expect(filters.actorTypes).toEqual(['SERVICE_ACCOUNT']);
        expect(filters.resourceTypes).toEqual(['USER']);
        expect(filters.adminModeOnly).toBe(true);
        expect(filters.requestId).toBe('req-1');
        expect(filters.target).toEqual({ resourceId: WORKSPACE_ID, label: WORKSPACE_ID });
        expect(filters.actor).toEqual({ principalId: USER_ID, label: USER_ID });
    });

    it('sets the namespace only where descendants can be left out', () => {
        expect(parse('namespace:own', { descendantsLabel: "Only this group's own events" }).filters.includeDescendants).toBe(false);
        expect(parse('namespace:own').errors).toEqual(["Namespace isn't available here"]);
    });

    it('takes an actor or target by global ID or TRN, never by UUID', () => {
        const trns = parse('actor:trn:service_account:root/deployer target:trn:workspace:root/prod');
        expect(trns.errors).toEqual([]);
        expect(trns.filters.actor?.principalId).toBe('trn:service_account:root/deployer');
        expect(trns.filters.target?.resourceId).toBe('trn:workspace:root/prod');

        const uuids = parse('actor:1b2c3d4e-5f60-4718-8293-a4b5c6d7e8f9 target:7c2d4e6f-8a9b-4c0d-9e1f-2a3b4c5d6e7f');
        expect(uuids.errors).toEqual(['Actor takes a global ID or TRN, not a UUID', 'Target takes a global ID or TRN, not a UUID']);
        expect(uuids.filters.actor).toBeNull();
        expect(uuids.filters.target).toBeNull();

        expect(parse('target:prod').errors).toEqual(['Target takes a global ID or TRN']);
    });

    it('sets the IP address only for system admins in admin mode', () => {
        const allowed = parse('ip:203.0.113.0/24', { ipSearch: true });
        expect(allowed.errors).toEqual([]);
        expect(allowed.filters.actorIp).toBe('203.0.113.0/24');

        const refused = parse('ip:203.0.113.7');
        expect(refused.errors).toEqual(["IP address isn't available here"]);
        expect(refused.filters.actorIp).toBeNull();
        expect(parse('colour:blue').errors[0]).not.toContain('ip');
    });

    it('rejects an IP address or request ID the API would refuse', () => {
        const ip = parse('ip:not-an-ip', { ipSearch: true });
        expect(ip.errors).toEqual(['"not-an-ip" isn\'t an IP address or CIDR range']);
        expect(ip.filters.actorIp).toBeNull();

        const request = parse(`request:${'r'.repeat(129)}`);
        expect(request.errors).toEqual(['A request ID is at most 128 characters']);
        expect(request.filters.requestId).toBeNull();
        expect(parse('request:req-1').filters.requestId).toBe('req-1');
    });

    it('matches words without a key to action names', () => {
        const { filters, errors } = parse('admin_mode action:service_account.login');
        expect(errors).toEqual([]);
        expect(filters.actions).toEqual(['user.admin_mode_activate', 'user.admin_mode_deactivate', 'service_account.login']);
    });

    it('reports terms it cannot use and keeps the rest', () => {
        const { filters, errors } = parse('nothing result:maybe colour:blue resource:widget result:success');
        expect(errors).toHaveLength(4);
        expect(filters.results).toEqual(['SUCCESS']);
    });

    it('adds to the filters already set without duplicates', () => {
        const { filters } = parseAuditEventQuery('result:denied', { ...DEFAULT_AUDIT_EVENT_FILTERS, results: ['DENIED'] }, { catalogActions: ACTIONS });
        expect(filters.results).toEqual(['DENIED']);
    });
});
