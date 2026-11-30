import moment from 'moment';
import { createContext, useCallback, useContext, useState } from 'react';
import { ActorType, AuditEventOutcomeResult, AuditEventTargetType } from '../__generated__/AuditEventListItemFragment_event.graphql';

export type { ActorType, AuditEventOutcomeResult, AuditEventTargetType };

const MINUTE = 60 * 1000;
const HOUR = 60 * MINUTE;
export const DAY = 24 * HOUR;

// The API caps a search's time range: 90 days for a group or workspace, and 30 days for every log.
export const NAMESPACE_MAX_DAYS = 90;
export const ALL_LOGS_MAX_DAYS = 30;

export const TIME_WINDOWS = [
    { value: '1d', label: 'Last 24 hours', days: 1 },
    { value: '7d', label: 'Last 7 days', days: 7 },
    { value: '30d', label: 'Last 30 days', days: 30 },
    { value: '90d', label: 'Last 90 days', days: 90 },
] as const;

export type TimeWindow = typeof TIME_WINDOWS[number]['value'] | 'custom';

// ActorFilter narrows the events to one actor's, by its principal's global ID.
export interface ActorFilter {
    principalId: string
    label: string
}

// TargetFilter narrows the events to those with a resource as any of their targets, by its global ID.
export interface TargetFilter {
    resourceId: string
    label: string
}

export interface AuditEventFilterState {
    timeWindow: TimeWindow
    // customRange is the time range when timeWindow is custom, as ISO timestamps.
    customRange: { start: string, end: string } | null
    actions: string[]
    actor: ActorFilter | null
    actorTypes: ActorType[]
    resourceTypes: AuditEventTargetType[]
    results: AuditEventOutcomeResult[]
    adminModeOnly: boolean
    // includeDescendants is false for only the namespace's own events.
    includeDescendants: boolean
    target: TargetFilter | null
    requestId: string | null
    // actorIp is a client IP address or CIDR range; only system admins in admin mode can search by it.
    actorIp: string | null
}

// The default window keeps searches short; rare values are read back at most to its start.
export const DEFAULT_AUDIT_EVENT_FILTERS: AuditEventFilterState = {
    timeWindow: '7d',
    customRange: null,
    actions: [],
    actor: null,
    actorTypes: [],
    resourceTypes: [],
    results: [],
    adminModeOnly: false,
    includeDescendants: true,
    target: null,
    requestId: null,
    actorIp: null,
};

// hasFilters reports whether any filter is set besides the time range, which every search has.
export function hasFilters(state: AuditEventFilterState): boolean {
    return state.actions.length > 0 || state.actor !== null || state.actorTypes.length > 0 || state.resourceTypes.length > 0 ||
        state.results.length > 0 || state.adminModeOnly || !state.includeDescendants || state.target !== null ||
        state.requestId !== null || state.actorIp !== null;
}

const RANGE_FORMAT = 'MMM D, h:mm A';

// timeRangePhrase is the time range as it reads in a sentence: "in the last 7 days", or "between Nov 1, 3:00 PM
// and Nov 2, 3:00 PM".
export function timeRangePhrase(state: AuditEventFilterState): string {
    if (state.timeWindow === 'custom' && state.customRange) {
        return `between ${moment(state.customRange.start).format(RANGE_FORMAT)} and ${moment(state.customRange.end).format(RANGE_FORMAT)}`;
    }
    const label = TIME_WINDOWS.find(w => w.value === state.timeWindow)?.label;
    return label ? `in the ${label.toLowerCase()}` : '';
}

export interface AuditEventFilterVariables {
    timeRangeStart: string | null
    timeRangeEnd: string | null
    actions: string[] | null
    actorId: string | null
    actorTypes: ActorType[] | null
    resourceTypes: AuditEventTargetType[] | null
    results: AuditEventOutcomeResult[] | null
    adminModeOnly: boolean | null
    targetId: string | null
    requestId: string | null
    actorIp: string | null
    includeDescendants: boolean | null
}

const nonEmpty = <T,>(values: T[]) => values.length > 0 ? values : null;

// toFilterVariables turns the filter state into query variables. A window's start is taken from now rounded down
// to the minute, so a refresh moves it forward; a range longer than maxDays is shortened to its last maxDays,
// which the API accepts.
//
// The rounding keeps the variables the same across renders that React discards. A page can render several times
// before it first commits, for example while an outer Suspense boundary waits to reveal it, and each discarded
// render starts its state over. With the exact time, each of those renders would ask for a different window and
// send another query; within the same minute they ask for the same one, and Relay sends it once.
export function toFilterVariables(state: AuditEventFilterState, maxDays: number): AuditEventFilterVariables {
    let start: number;
    let end: number | null = null;

    if (state.timeWindow === 'custom' && state.customRange) {
        end = new Date(state.customRange.end).getTime();
        start = Math.max(new Date(state.customRange.start).getTime(), end - maxDays * DAY);
    } else {
        const timeWindow = TIME_WINDOWS.find(w => w.value === state.timeWindow) ?? TIME_WINDOWS[1];
        start = Math.floor(Date.now() / MINUTE) * MINUTE - Math.min(timeWindow.days, maxDays) * DAY;
    }

    return {
        timeRangeStart: new Date(start).toISOString(),
        timeRangeEnd: end === null ? null : new Date(end).toISOString(),
        actions: nonEmpty(state.actions),
        actorId: state.actor?.principalId ?? null,
        actorTypes: nonEmpty(state.actorTypes),
        resourceTypes: nonEmpty(state.resourceTypes),
        results: nonEmpty(state.results),
        adminModeOnly: state.adminModeOnly || null,
        targetId: state.target?.resourceId ?? null,
        requestId: state.requestId,
        actorIp: state.actorIp,
        includeDescendants: state.includeDescendants ? null : false,
    };
}

// requestFilter narrows the events to one request's: the request ID, and a range of an hour either side of when
// one of its events occurred, which holds every event of the request and reads very little.
export function requestFilter(state: AuditEventFilterState, requestId: string, occurredAt: string): AuditEventFilterState {
    const at = new Date(occurredAt).getTime();
    return {
        ...state,
        requestId,
        timeWindow: 'custom',
        customRange: { start: new Date(at - HOUR).toISOString(), end: new Date(at + HOUR).toISOString() },
    };
}

// useAuditEventFilters holds the filter state and its query variables, computed once each time the filters
// change, so renders after the page first commits keep asking for the same window. The page's first query
// suspends to the page's boundary, and the renders React discards before that commit start this state over;
// toFilterVariables rounds the clock so those agree.
export function useAuditEventFilters(maxDays: number) {
    const [state, setState] = useState(() => ({
        filters: DEFAULT_AUDIT_EVENT_FILTERS,
        maxDays,
        variables: toFilterVariables(DEFAULT_AUDIT_EVENT_FILTERS, maxDays),
    }));

    const setFilters = useCallback((filters: AuditEventFilterState) => {
        setState(current => ({ ...current, filters, variables: toFilterVariables(filters, current.maxDays) }));
    }, []);

    // A different cap, such as the admin feed narrowed to a group, recomputes the variables.
    if (state.maxDays !== maxDays) {
        setState({ ...state, maxDays, variables: toFilterVariables(state.filters, maxDays) });
    }

    return { filters: state.filters, variables: state.variables, setFilters };
}

// AuditEventViewContext lets an event's card change the view's filters and query the events around it.
export interface AuditEventView {
    filters: AuditEventFilterState
    setFilters: (filters: AuditEventFilterState) => void
    // namespacePath is the namespace the view reads, or null for every log.
    namespacePath: string | null
    maxDays: number
}

export const AuditEventViewContext = createContext<AuditEventView | null>(null);

export function useAuditEventView(): AuditEventView | null {
    return useContext(AuditEventViewContext);
}
