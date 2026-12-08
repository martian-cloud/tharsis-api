import { ActorType, AuditEventFilterState, AuditEventOutcomeResult, ExcludableFilter } from './AuditEventFilters';
import { filterIDError, humanize, ipRangeError, isUUID, requestIDError } from '../AuditEventField';
import { actionTitle } from '../auditEventSummary';
import { resourceTypesOf } from './useAuditEventActions';

// SearchOption is one value a search field can take.
export interface SearchOption {
    value: string
    label: string
    // description is shown beside the label in the suggestions, such as an actor's type.
    description?: string
}

export type SearchFieldKey = 'action' | 'resourceType' | 'result' | 'actorType' | 'actor' | 'target' | 'request' | 'ip' | 'adminMode' | 'log' | 'namespace' | 'scope';

// SearchField is a filter the search bar can set: how to read its values from the filters, how to change them,
// and where its suggestions come from.
export interface SearchField {
    key: SearchFieldKey
    title: string
    // queryKey is the key that sets the field in typed text, as in result:denied.
    queryKey: string
    // multiple fields take several values, which are ORed; the others take one.
    multiple: boolean
    // excludable fields can leave out their values instead, with the "is not" operator.
    excludable: boolean
    // suggestions is where the field's values come from: a fixed or catalog list, a search for actors, or the text
    // as typed for IDs no list can offer.
    suggestions: 'list' | 'actorSearch' | 'namespaceSearch' | 'freeForm'
    // freeFormHint describes the text a free-form field takes.
    freeFormHint?: string
    // validate says why typed text can't be the field's value, or is undefined when it can.
    validate?: (text: string) => string | undefined
    // available says whether the view offers the field; it is offered everywhere when unset.
    available?: (context: SearchContext) => boolean
    // noMatchReason explains an actor search that can't match, rather than saying nothing matched.
    noMatchReason?: (text: string) => string | undefined
    options?: (context: SearchContext) => SearchOption[]
    selected: (filters: AuditEventFilterState, context: SearchContext) => SearchOption[]
    add: (filters: AuditEventFilterState, option: SearchOption) => AuditEventFilterState
    remove: (filters: AuditEventFilterState, option: SearchOption) => AuditEventFilterState
    clear: (filters: AuditEventFilterState) => AuditEventFilterState
}

export interface SearchContext {
    catalogActions: readonly string[]
    // descendantsLabel, when set, offers the scope field to leave out the namespace's descendants.
    descendantsLabel?: string
    // ipSearch offers the IP address field, which only system admins in admin mode can use.
    ipSearch?: boolean
    // namespaceFilter offers the log and namespace fields, for the admin feed, which reads every log unless narrowed
    // to the system log or a namespace.
    namespaceFilter?: boolean
}

const RESULTS: { value: AuditEventOutcomeResult, label: string }[] = [
    { value: 'SUCCESS', label: 'success' },
    { value: 'FAILURE', label: 'failure' },
    { value: 'DENIED', label: 'denied' },
];

const ACTOR_TYPES: { value: ActorType, label: string }[] = [
    { value: 'USER', label: 'user' },
    { value: 'SERVICE_ACCOUNT', label: 'service account' },
    { value: 'JOB', label: 'job' },
    { value: 'VCS_PROVIDER', label: 'VCS provider' },
    { value: 'SYSTEM', label: 'system' },
    { value: 'SCIM', label: 'SCIM' },
    { value: 'FEDERATED_REGISTRY', label: 'federated registry' },
];

const ADMIN_MODE_ON: SearchOption = { value: 'true', label: 'yes' };
const SYSTEM_LOG: SearchOption = { value: 'system', label: 'system' };

const without = <T,>(values: T[], value: T) => values.filter(v => v !== value);
const withValue = <T,>(values: T[], value: T) => values.includes(value) ? values : [...values, value];

const EXCLUDABLE: readonly SearchFieldKey[] = ['action', 'resourceType', 'result', 'actorType', 'actor'] satisfies ExcludableFilter[];

// clearedExclusion drops a field's exclusion once it has no values, so its next value starts as "is".
function clearedExclusion(filters: AuditEventFilterState, key: SearchFieldKey, empty: boolean): AuditEventFilterState {
    return empty && filters.excluded.includes(key as ExcludableFilter)
        ? { ...filters, excluded: filters.excluded.filter(k => k !== key) }
        : filters;
}

// listField is a field over one of the filters' value lists.
function listField<T extends string>(
    key: SearchFieldKey,
    title: string,
    queryKey: string,
    values: (filters: AuditEventFilterState) => T[],
    update: (filters: AuditEventFilterState, values: T[]) => AuditEventFilterState,
    options: (context: SearchContext) => SearchOption[],
): SearchField {
    const label = (value: string, context: SearchContext) =>
        options(context).find(option => option.value === value)?.label ?? value.toLowerCase();
    const set = (filters: AuditEventFilterState, next: T[]) => clearedExclusion(update(filters, next), key, next.length === 0);
    return {
        key,
        title,
        queryKey,
        multiple: true,
        excludable: EXCLUDABLE.includes(key),
        suggestions: 'list',
        options,
        selected: (filters, context) => values(filters).map(value => ({ value, label: label(value, context) })),
        add: (filters, option) => set(filters, withValue(values(filters), option.value as T)),
        remove: (filters, option) => set(filters, without(values(filters), option.value as T)),
        clear: filters => set(filters, []),
    };
}

// singleField is a field that holds at most one value, read and written as an option.
function singleField(
    field: Omit<SearchField, 'multiple' | 'excludable' | 'selected' | 'add' | 'remove' | 'clear'>,
    read: (filters: AuditEventFilterState) => SearchOption | null,
    write: (filters: AuditEventFilterState, option: SearchOption | null) => AuditEventFilterState,
): SearchField {
    const set = (filters: AuditEventFilterState, option: SearchOption | null) => clearedExclusion(write(filters, option), field.key, !option);
    return {
        ...field,
        multiple: false,
        excludable: EXCLUDABLE.includes(field.key),
        selected: filters => {
            const option = read(filters);
            return option ? [option] : [];
        },
        add: set,
        remove: filters => set(filters, null),
        clear: filters => set(filters, null),
    };
}

// SEARCH_FIELDS are every field the search bar can set, in the order their chips show. A field's availability may
// depend only on the fields before it, as the scope's does on the namespace's.
export const SEARCH_FIELDS: readonly SearchField[] = [
    listField('action', 'Action', 'action', f => f.actions, (f, actions) => ({ ...f, actions }),
        ({ catalogActions }) => actionOptions(catalogActions)),
    listField('resourceType', 'Resource type', 'resource_type', f => f.resourceTypes, (f, resourceTypes) => ({ ...f, resourceTypes }),
        ({ catalogActions }) => resourceTypesOf(catalogActions).map(type => ({ value: type, label: humanize(type.toLowerCase()).toLowerCase() }))),
    listField('result', 'Result', 'result', f => f.results, (f, results) => ({ ...f, results }), () => RESULTS),
    listField('actorType', 'Actor type', 'type', f => f.actorTypes, (f, actorTypes) => ({ ...f, actorTypes }), () => ACTOR_TYPES),
    singleField({
        key: 'actor',
        title: 'Actor',
        queryKey: 'actor',
        suggestions: 'actorSearch',
        // A global ID or TRN can be pasted in place of a search, such as for a job or VCS provider.
        validate: text => filterIDError('Actor', text),
        // The search can't take a UUID, so a pasted one gets the reason instead of "nothing matched".
        noMatchReason: text => isUUID(text) ? filterIDError('Actor', text) : undefined,
    }, f => f.actor ? { value: f.actor.principalId, label: f.actor.label } : null,
    (f, option) => ({ ...f, actor: option ? { principalId: option.value, label: option.label } : null })),
    singleField({
        key: 'target',
        title: 'Target',
        queryKey: 'target',
        suggestions: 'freeForm',
        freeFormHint: "a target's global ID or TRN",
        validate: text => filterIDError('Target', text),
    }, f => f.target ? { value: f.target.resourceId, label: f.target.label } : null,
    (f, option) => ({ ...f, target: option ? { resourceId: option.value, label: option.label } : null })),
    singleField({
        key: 'request',
        title: 'Request',
        queryKey: 'request',
        suggestions: 'freeForm',
        freeFormHint: 'a request ID',
        validate: requestIDError,
    }, f => f.requestId ? { value: f.requestId, label: f.requestId } : null,
    (f, option) => ({ ...f, requestId: option?.value ?? null })),
    singleField({
        key: 'ip',
        title: 'IP address',
        queryKey: 'ip',
        suggestions: 'freeForm',
        freeFormHint: 'an IP address or CIDR range',
        validate: ipRangeError,
        available: context => !!context.ipSearch,
    }, f => f.actorIp ? { value: f.actorIp, label: f.actorIp } : null,
    (f, option) => ({ ...f, actorIp: option?.value ?? null })),
    singleField({
        key: 'adminMode',
        title: 'Admin mode',
        queryKey: 'admin',
        suggestions: 'list',
        // The value is what admin:true types; the label is what the chip says.
        options: () => [ADMIN_MODE_ON],
    }, f => f.adminModeOnly ? ADMIN_MODE_ON : null, (f, option) => ({ ...f, adminModeOnly: !!option })),
    singleField({
        key: 'log',
        title: 'Log',
        queryKey: 'log',
        suggestions: 'list',
        available: context => !!context.namespaceFilter,
        options: () => [SYSTEM_LOG],
    // The system log has no namespaces, so choosing it leaves any namespace.
    }, f => f.systemLogOnly ? SYSTEM_LOG : null,
    (f, option) => option ? { ...f, systemLogOnly: true, namespace: null, includeDescendants: true } : { ...f, systemLogOnly: false }),
    singleField({
        key: 'namespace',
        title: 'Namespace',
        queryKey: 'namespace',
        suggestions: 'namespaceSearch',
        available: context => !!context.namespaceFilter,
    // The option's description is the namespace's type, which the suggestions show beside its path.
    }, f => f.namespace ? { value: f.namespace.fullPath, label: f.namespace.fullPath, description: f.namespace.type ?? undefined } : null,
    (f, option) => {
        const type = option?.description === 'group' || option?.description === 'workspace' ? option.description : null;
        return {
            ...f,
            namespace: option ? { fullPath: option.value, type } : null,
            systemLogOnly: option ? false : f.systemLogOnly,
            // Only a group can leave out its descendants, so leaving it drops that filter too.
            includeDescendants: option && type !== 'workspace' ? f.includeDescendants : true,
        };
    }),
    singleField({
        key: 'scope',
        title: 'Scope',
        queryKey: 'scope',
        suggestions: 'list',
        available: context => !!context.descendantsLabel,
        // The value reads the same whatever the view calls it, so a link's scope can be read before it's offered.
        options: ({ descendantsLabel }) => [{ value: 'own', label: descendantsLabel?.toLowerCase() ?? 'own events only' }],
    }, f => f.includeDescendants ? null : { value: 'own', label: 'own events only' },
    (f, option) => ({ ...f, includeDescendants: !option })),
];

export function availableFields(context: SearchContext): SearchField[] {
    return SEARCH_FIELDS.filter(field => field.available?.(context) ?? true);
}

export function fieldByKey(key: SearchFieldKey): SearchField {
    return SEARCH_FIELDS.find(field => field.key === key) as SearchField;
}

// fieldByQueryKey finds a field by the key typed for it, whether or not the view offers it.
export function fieldByQueryKey(queryKey: string): SearchField | undefined {
    return SEARCH_FIELDS.find(field => field.queryKey === queryKey);
}

export function isExcluded(filters: AuditEventFilterState, field: SearchField): boolean {
    return filters.excluded.includes(field.key as ExcludableFilter);
}

// setExcluded sets whether a field leaves out its values. Only a field with values is marked.
export function setExcluded(filters: AuditEventFilterState, field: SearchField, excluded: boolean, context: SearchContext): AuditEventFilterState {
    const marked = field.excludable && excluded && field.selected(filters, context).length > 0;
    if (marked === isExcluded(filters, field)) {
        return filters;
    }
    const others = filters.excluded.filter(key => key !== field.key);
    return { ...filters, excluded: marked ? [...others, field.key as ExcludableFilter] : others };
}

// operatorText is the operator for a number of values: "is" or "is not", with "one of" for several.
export function operatorText(excluded: boolean, several: boolean): string {
    return `${excluded ? 'is not' : 'is'}${several ? ' one of' : ''}`;
}

// chipText is what a field's chip says: its title, the operator, and its values, as "Result is one of failure,
// denied".
export function chipText(field: SearchField, selected: SearchOption[], excluded: boolean): { title: string, operator: string, values: string } {
    return {
        title: field.title,
        operator: operatorText(excluded, selected.length > 1),
        values: selected.map(option => option.label).join(', '),
    };
}

// applyTerm sets one of a field's values, as one it matches or, when excluded, one it leaves out. A field holds its
// values one way, which loses nothing: excluding a value the field includes removes it, and including one while the
// field excludes others replaces them, as the events matched are the same.
export function applyTerm(
    filters: AuditEventFilterState,
    field: SearchField,
    option: SearchOption,
    excluded: boolean,
    context: SearchContext,
): { filters: AuditEventFilterState } | { error: string } {
    if (excluded && !field.excludable) {
        return { error: `${field.title} can't be excluded` };
    }
    const selected = field.selected(filters, context);
    if (selected.length === 0 || isExcluded(filters, field) === excluded) {
        return { filters: setExcluded(field.add(filters, option), field, excluded, context) };
    }

    const holds = selected.some(s => s.value === option.value);
    if (excluded) {
        if (!holds) {
            // The field matches other values only, so this one is already left out.
            return { filters };
        }
        return selected.length > 1
            ? { filters: field.remove(filters, option) }
            : { error: `${field.title} is only ${option.label}, so excluding it leaves nothing` };
    }
    return holds
        ? { error: `${field.title} already excludes ${option.label}` }
        : { filters: field.add(field.clear(filters), option) };
}

// actionOptions offers the catalog's actions by their friendly names, the rows' titles, sorted by them, with the
// action itself beside each. Typing either one finds it.
export function actionOptions(catalogActions: readonly string[]): SearchOption[] {
    return catalogActions
        .map(action => ({ value: action, label: actionTitle(action), description: action }))
        .sort((a, b) => a.label.localeCompare(b.label));
}

// matchingOptions filters a field's options by the text typed, matching anywhere in the label or value.
export function matchingOptions(options: SearchOption[], text: string, limit = 50): SearchOption[] {
    const needle = text.trim().toLowerCase();
    return (needle ? options.filter(option => option.label.toLowerCase().includes(needle) || option.value.toLowerCase().includes(needle)) : options)
        .slice(0, limit);
}

// matchingActions are every catalog action whose friendly name or catalog name contains the text.
export function matchingActions(catalogActions: readonly string[], text: string): SearchOption[] {
    return matchingOptions(actionOptions(catalogActions), text, Infinity);
}
