import { describe, expect, it } from 'vitest';
import { DEFAULT_AUDIT_EVENT_FILTERS, hasFilters, requestFilter, toFilterVariables } from './AuditEventFilters';

const DAY = 24 * 60 * 60 * 1000;

describe('toFilterVariables', () => {
    it('shortens a window to the view\'s longest range', () => {
        const variables = toFilterVariables({ ...DEFAULT_AUDIT_EVENT_FILTERS, timeWindow: '90d' }, 30);
        const days = (Date.now() - new Date(variables.timeRangeStart as string).getTime()) / DAY;
        expect(Math.round(days)).toBe(30);
    });

    it('shortens a custom range to its last days within the cap', () => {
        const end = '2026-06-01T00:00:00.000Z';
        const variables = toFilterVariables({ ...DEFAULT_AUDIT_EVENT_FILTERS, timeWindow: 'custom', customRange: { start: '2026-01-01T00:00:00.000Z', end } }, 90);
        expect(variables.timeRangeEnd).toBe(end);
        expect((new Date(end).getTime() - new Date(variables.timeRangeStart as string).getTime()) / DAY).toBe(90);
    });
});

describe('requestFilter', () => {
    it('narrows to the request and an hour either side of its event', () => {
        const filters = requestFilter(DEFAULT_AUDIT_EVENT_FILTERS, 'req-1', '2026-11-10T12:00:00.000Z');
        expect(filters.requestId).toBe('req-1');
        expect(filters.timeWindow).toBe('custom');
        expect(filters.customRange).toEqual({ start: '2026-11-10T11:00:00.000Z', end: '2026-11-10T13:00:00.000Z' });
        expect(hasFilters(filters)).toBe(true);
    });
});
