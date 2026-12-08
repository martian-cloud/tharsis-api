import { describe, expect, it } from 'vitest';
import { DEFAULT_AUDIT_EVENT_FILTERS, eventFilters, hasFilters, requestFilter, toFilterInput, withinMaxDays } from './AuditEventFilters';

const DAY = 24 * 60 * 60 * 1000;

describe('toFilterInput', () => {
    it('shortens a window to the view\'s longest range', () => {
        const input = toFilterInput({ ...DEFAULT_AUDIT_EVENT_FILTERS, timeWindow: '90d' }, 30);
        const days = (Date.now() - new Date(input.timeRangeStart as string).getTime()) / DAY;
        expect(Math.round(days)).toBe(30);
    });

    it('sends an excluded field\'s values as exclusions', () => {
        const input = toFilterInput({
            ...DEFAULT_AUDIT_EVENT_FILTERS,
            actions: ['run.create'],
            actor: { principalId: 'actor-id', label: 'ci' },
            results: ['DENIED'],
            excluded: ['action', 'actor'],
        }, 90);
        expect(input).toMatchObject({ actions: null, actorId: null, results: ['DENIED'] });
        expect(input.exclude).toEqual({ actions: ['run.create'], actorId: 'actor-id', actorTypes: null, resourceTypes: null, results: null });
        expect(toFilterInput(DEFAULT_AUDIT_EVENT_FILTERS, 90).exclude).toBeNull();
    });

    it('shortens a custom range to its last days within the cap', () => {
        const end = '2026-06-01T00:00:00.000Z';
        const input = toFilterInput({ ...DEFAULT_AUDIT_EVENT_FILTERS, timeWindow: 'custom', customRange: { start: '2026-01-01T00:00:00.000Z', end } }, 90);
        expect(input.timeRangeEnd).toBe(end);
        expect((new Date(end).getTime() - new Date(input.timeRangeStart as string).getTime()) / DAY).toBe(90);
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

describe('withinMaxDays', () => {
    it('swaps a window the view can\'t search for the longest it can', () => {
        expect(withinMaxDays({ ...DEFAULT_AUDIT_EVENT_FILTERS, timeWindow: '90d' }, 30).timeWindow).toBe('30d');
        expect(withinMaxDays({ ...DEFAULT_AUDIT_EVENT_FILTERS, timeWindow: '90d' }, 90).timeWindow).toBe('90d');
    });
});

describe('eventFilters', () => {
    const now = new Date('2026-12-03T12:00:00.000Z').getTime();

    it('uses the shortest window that holds the event', () => {
        expect(eventFilters('2026-12-01T12:00:00.000Z', 90, now).timeWindow).toBe('7d');
        expect(eventFilters('2026-11-13T12:00:00.000Z', 90, now).timeWindow).toBe('30d');
    });

    it('ends a custom range just after an event older than the view\'s windows', () => {
        const filters = eventFilters('2026-11-13T12:00:00.000Z', 7, now);
        expect(filters.timeWindow).toBe('custom');
        expect(filters.customRange).toEqual({ start: '2026-11-06T13:00:00.000Z', end: '2026-11-13T13:00:00.000Z' });
    });
});
