import moment from 'moment';
import { createContext, useContext } from 'react';
import { AuditEventTargetType } from '../__generated__/AuditEventCardFragment_event.graphql';
import { ActorType, AuditEventOutcomeResult } from '../__generated__/AuditEventListItemFragment_event.graphql';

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

// NamespaceFilter narrows the admin feed to a group and everything under it, or to a workspace. type is null for a
// path typed as key:value text, whose type isn't known.
export interface NamespaceFilter {
    fullPath: string
    type: 'group' | 'workspace' | null
}

// ExcludableFilter names a search field that can leave out its values rather than match them, by its field key.
export type ExcludableFilter = 'action' | 'resourceType' | 'result' | 'actorType' | 'actor';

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
    // systemLogOnly narrows the admin feed to the system log. It and namespace exclude each other.
    systemLogOnly: boolean
    // namespace is the namespace the admin feed is narrowed to, or null for every log.
    namespace: NamespaceFilter | null
    // includeDescendants is false for only the namespace's own events.
    includeDescendants: boolean
    target: TargetFilter | null
    requestId: string | null
    // actorIp is a client IP address or CIDR range; only system admins in admin mode can search by it.
    actorIp: string | null
    // excluded are the fields whose values the events must not have. A field is listed only while it has values.
    excluded: ExcludableFilter[]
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
    systemLogOnly: false,
    namespace: null,
    includeDescendants: true,
    target: null,
    requestId: null,
    actorIp: null,
    excluded: [],
};

// withoutExclusion makes a field match its values again, such as when a link sets them.
export function withoutExclusion(filters: AuditEventFilterState, key: ExcludableFilter): AuditEventFilterState {
    return filters.excluded.includes(key) ? { ...filters, excluded: filters.excluded.filter(k => k !== key) } : filters;
}

// hasFilters reports whether any filter is set besides the time range, which every search has.
export function hasFilters(state: AuditEventFilterState): boolean {
    return state.actions.length > 0 || state.actor !== null || state.actorTypes.length > 0 || state.resourceTypes.length > 0 ||
        state.results.length > 0 || state.adminModeOnly || state.systemLogOnly || state.namespace !== null || !state.includeDescendants || state.target !== null ||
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

// AuditEventExclusionsInput is the API's AuditEventExclusions input.
export interface AuditEventExclusionsInput {
    actions: string[] | null
    actorId: string | null
    actorTypes: ActorType[] | null
    resourceTypes: AuditEventTargetType[] | null
    results: AuditEventOutcomeResult[] | null
}

// AuditEventFilterInput is the API's AuditEventFilter input.
export interface AuditEventFilterInput {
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
    exclude: AuditEventExclusionsInput | null
}

const nonEmpty = <T,>(values: T[]) => values.length > 0 ? values : null;

// toFilterInput turns the filter state into the search's filter input. A window's start is taken from now rounded down
// to the minute, so a refresh moves it forward; a range longer than maxDays is shortened to its last maxDays,
// which the API accepts.
//
// The rounding keeps the input the same across renders that React discards. A page can render several times
// before it first commits, for example while an outer Suspense boundary waits to reveal it, and each discarded
// render starts its state over. With the exact time, each of those renders would ask for a different window and
// send another query; within the same minute they ask for the same one, and Relay sends it once.
export function toFilterInput(state: AuditEventFilterState, maxDays: number): AuditEventFilterInput {
    let start: number;
    let end: number | null = null;

    if (state.timeWindow === 'custom' && state.customRange) {
        end = new Date(state.customRange.end).getTime();
        start = Math.max(new Date(state.customRange.start).getTime(), end - maxDays * DAY);
    } else {
        const timeWindow = TIME_WINDOWS.find(w => w.value === state.timeWindow) ?? TIME_WINDOWS[1];
        start = Math.floor(Date.now() / MINUTE) * MINUTE - Math.min(timeWindow.days, maxDays) * DAY;
    }

    // Each excludable field's values go to the filters or to the exclusions.
    const split = <T,>(key: ExcludableFilter, values: T[]): [T[] | null, T[] | null] =>
        state.excluded.includes(key) ? [null, nonEmpty(values)] : [nonEmpty(values), null];
    const [actions, excludedActions] = split('action', state.actions);
    const [actorIds, excludedActorIds] = split('actor', state.actor ? [state.actor.principalId] : []);
    const [actorTypes, excludedActorTypes] = split('actorType', state.actorTypes);
    const [resourceTypes, excludedResourceTypes] = split('resourceType', state.resourceTypes);
    const [results, excludedResults] = split('result', state.results);
    const exclude = {
        actions: excludedActions,
        actorId: excludedActorIds?.[0] ?? null,
        actorTypes: excludedActorTypes,
        resourceTypes: excludedResourceTypes,
        results: excludedResults,
    };

    return {
        timeRangeStart: new Date(start).toISOString(),
        timeRangeEnd: end === null ? null : new Date(end).toISOString(),
        actions,
        actorId: actorIds?.[0] ?? null,
        actorTypes,
        resourceTypes,
        results,
        adminModeOnly: state.adminModeOnly || null,
        targetId: state.target?.resourceId ?? null,
        requestId: state.requestId,
        actorIp: state.actorIp,
        includeDescendants: state.includeDescendants ? null : false,
        exclude: Object.values(exclude).some(value => value !== null) ? exclude : null,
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

// eventFilters are the filters of an event's own page, so its filter links open a range that holds the event: the
// shortest window that does, with an hour's slack as it moves forward, or else the maxDays up to just after it.
export function eventFilters(occurredAt: string, maxDays: number, now = Date.now()): AuditEventFilterState {
    const at = new Date(occurredAt).getTime();
    const timeWindow = TIME_WINDOWS.find(w => w.days <= maxDays && now - at < w.days * DAY - HOUR);
    if (timeWindow) {
        return { ...DEFAULT_AUDIT_EVENT_FILTERS, timeWindow: timeWindow.value };
    }
    const end = at + HOUR;
    return {
        ...DEFAULT_AUDIT_EVENT_FILTERS,
        timeWindow: 'custom',
        customRange: { start: new Date(end - maxDays * DAY).toISOString(), end: new Date(end).toISOString() },
    };
}

// withinMaxDays swaps a window longer than the view can search, such as time=90d in the admin feed, for the
// longest one it can, which is what the search reads anyway.
export function withinMaxDays(filters: AuditEventFilterState, maxDays: number): AuditEventFilterState {
    const timeWindow = TIME_WINDOWS.find(w => w.value === filters.timeWindow);
    if (!timeWindow || timeWindow.days <= maxDays) {
        return filters;
    }
    const longest = [...TIME_WINDOWS].reverse().find(w => w.days <= maxDays) ?? TIME_WINDOWS[0];
    return { ...filters, timeWindow: longest.value };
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
