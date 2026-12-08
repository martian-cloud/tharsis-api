import { describe, expect, it } from 'vitest';
import { detailsView, formatBytes } from './auditEventDetailsFormat';

const formatTime = (time: string) => `at ${time}`;

describe('detailsView', () => {
    it('names references by their resource, and shortens the IDs of those that are gone', () => {
        const view = detailsView({
            changedFields: [],
            changes: [],
            fields: [
                { name: 'member_id', value: { __typename: 'AuditEventReferenceValue', resourceType: 'service_account', resourceId: 'SA_1', resource: { __typename: 'ServiceAccount', resourcePath: 'acme/deployer' } } },
                { name: 'role_id', value: { __typename: 'AuditEventReferenceValue', resourceType: 'role', resourceId: 'RL_aaaaaaaaaaaaaaaaaaaa', resource: null } },
                { name: 'event_id', value: { __typename: 'AuditEventReferenceValue', resourceType: 'audit_event', resourceId: 'AEV_1', resource: null } },
            ],
        }, formatTime);

        expect(view.rows).toEqual([
            { label: 'Member', value: 'acme/deployer', kind: 'service account', resourceId: 'SA_1', mono: false },
            { label: 'Role', value: 'RL_aaaaa…aaaa', kind: 'role · not available', resourceId: 'RL_aaaaaaaaaaaaaaaaaaaa', mono: true },
            { label: 'Event', value: 'AEV_1', kind: 'audit event', resourceId: 'AEV_1', mono: true, eventId: 'AEV_1' },
        ]);
    });

    it('formats values by their type and field name, leaving out nulls', () => {
        const view = detailsView({
            changedFields: ['repository_url'],
            changes: [],
            fields: [
                { name: 'size_bytes', value: { __typename: 'AuditEventIntegerValue', integer: 2048 } },
                { name: 'enforcement_level', value: { __typename: 'AuditEventEnumValue', enum: 'soft_mandatory' } },
                { name: 'expires_at', value: { __typename: 'AuditEventTimeValue', time: '2027-01-01T00:00:00Z' } },
                { name: 'sha256', value: { __typename: 'AuditEventStringValue', string: 'ab'.repeat(32) } },
                { name: 'output_visibility', value: null },
            ],
        }, formatTime);

        expect(view.changedFields).toEqual(['Repository URL']);
        expect(view.rows.map(row => [row.label, row.value])).toEqual([
            ['Size bytes', '2.0 KB'],
            ['Enforcement level', 'Soft mandatory'],
            ['Expires at', 'at 2027-01-01T00:00:00Z'],
            ['SHA-256', 'abababab…abab'],
        ]);
        expect(view.rows[3].copy).toBe('ab'.repeat(32));
    });

    it('shows lists and objects as chips, keeping the recorded names inside them', () => {
        const view = detailsView({
            changedFields: [],
            changes: [],
            fields: [
                {
                    name: 'rules', value: {
                        __typename: 'AuditEventListValue', items: [{
                            __typename: 'AuditEventObjectValue', fields: [
                                { name: 'strategy', value: { __typename: 'AuditEventEnumValue', enum: 'age' } },
                                { name: 'statuses', value: { __typename: 'AuditEventListValue', items: [{ __typename: 'AuditEventEnumValue', enum: 'errored' }] } },
                            ],
                        }],
                    },
                },
                {
                    name: 'label_changes', value: {
                        __typename: 'AuditEventObjectValue', fields: [
                            { name: 'added', value: { __typename: 'AuditEventObjectValue', fields: [{ name: 'tier', value: { __typename: 'AuditEventStringValue', string: 'gold' } }] } },
                        ],
                    },
                },
            ],
        }, formatTime);

        expect(view.lists).toEqual([
            { label: 'Rules', items: [{ value: 'strategy=Age, statuses=Errored', mono: false }] },
            { label: 'Label changes', items: [{ value: 'added: tier=gold' }] },
        ]);
    });

    it('shows a change to a summary field in the event\'s row', () => {
        const view = detailsView({
            changedFields: [],
            fields: [],
            changes: [
                {
                    name: 'role_id', summary: true,
                    previous: { __typename: 'AuditEventReferenceValue', resourceType: 'role', resourceId: 'RL_1', resource: { __typename: 'Role', name: 'viewer' } },
                    current: { __typename: 'AuditEventReferenceValue', resourceType: 'role', resourceId: 'RL_2', resource: { __typename: 'Role', name: 'deployer' } },
                },
                { name: 'enabled', summary: false, previous: { __typename: 'AuditEventBooleanValue', boolean: false }, current: { __typename: 'AuditEventBooleanValue', boolean: true } },
            ],
        }, formatTime);

        expect(view.changes).toEqual([
            { field: 'Role', from: 'viewer', fromId: 'RL_1', to: 'deployer', toId: 'RL_2', inRow: true },
            { field: 'Enabled', from: 'No', fromId: null, to: 'Yes', toId: null, inRow: false },
        ]);
    });
});

describe('formatBytes', () => {
    it('uses the largest unit that keeps the size at least 1', () => {
        expect(formatBytes(1)).toBe('1 byte');
        expect(formatBytes(512)).toBe('512 bytes');
        expect(formatBytes(5 * 1024 * 1024 + 200 * 1024)).toBe('5.2 MB');
    });
});
