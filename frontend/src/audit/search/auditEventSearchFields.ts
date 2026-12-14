import graphql from 'babel-plugin-relay/macro';
import { fetchQuery, IEnvironment, Observable } from 'relay-runtime';
import * as search from '../../common/search/searchFields';
import { FieldOperators, FieldSearch, IS, IS_NOT, SearchOption, Suggestions } from '../../common/search/searchFields';
import { ActorType, AuditEventFilterState, AuditEventOutcomeResult, ExcludableFilter } from './AuditEventFilters';
import { filterIDError, humanize, ipRangeError, isUUID, requestIDError } from '../AuditEventField';
import { actionTitle } from '../auditEventSummary';
import { resourceTypesOf } from './useAuditEventActions';
import { auditEventSearchFieldsActorsQuery } from './__generated__/auditEventSearchFieldsActorsQuery.graphql';
import { auditEventSearchFieldsNamespacesQuery } from './__generated__/auditEventSearchFieldsNamespacesQuery.graphql';

export type { SearchOption };

export type SearchFieldKey = 'action' | 'resourceType' | 'result' | 'actorType' | 'actor' | 'target' | 'request' | 'ip' | 'adminMode' | 'log' | 'namespace' | 'scope';

export type SearchField = search.SearchField<AuditEventFilterState, SearchContext>;

export interface SearchContext {
    catalogActions: readonly string[]
    // descendantsLabel, when set, offers the scope field to leave out the namespace's descendants.
    descendantsLabel?: string
    // ipSearch offers the IP address field, which only system admins in admin mode can use.
    ipSearch?: boolean
    // namespaceFilter offers the log and namespace fields, for the admin feed, which reads every log unless narrowed
    // to the system log or a namespace.
    namespaceFilter?: boolean
    // actorGroupPath is the group whose service accounts the actor search finds; unset searches users only.
    actorGroupPath?: string | null
    // environment is what the actor and namespace searches query; the search bar sets it.
    environment?: IEnvironment
}

const NO_RESULTS = Observable.from<SearchOption[]>([]);


// ACTOR_SEARCH finds users, and the group's service accounts, whose names match the text.
const ACTOR_SEARCH: FieldSearch<SearchContext> = {
    prompt: 'Type to search users and service accounts, or paste a global ID or TRN',
    noMatches: 'No users or service accounts match',
    run: (text, { environment, actorGroupPath }) => !environment ? NO_RESULTS : fetchQuery<auditEventSearchFieldsActorsQuery>(environment, graphql`
        query auditEventSearchFieldsActorsQuery($search: String!, $groupPath: String!, $hasGroup: Boolean!) {
            users(first: 50, search: $search) {
                edges {
                    node {
                        id
                        username
                    }
                }
            }
            group(fullPath: $groupPath) @include(if: $hasGroup) {
                serviceAccounts(first: 50, search: $search, includeInherited: true) {
                    edges {
                        node {
                            id
                            resourcePath
                        }
                    }
                }
            }
        }
    `, { search: text, groupPath: actorGroupPath ?? '', hasGroup: !!actorGroupPath }, { fetchPolicy: 'network-only' })
        .map(response => {
            const users = response.users.edges?.flatMap(edge => edge?.node
                ? [{ value: edge.node.id, label: edge.node.username, description: 'user' }] : []) ?? [];
            const serviceAccounts = response.group?.serviceAccounts.edges?.flatMap(edge => edge?.node
                ? [{ value: edge.node.id, label: edge.node.resourcePath, description: 'service account' }] : []) ?? [];
            return [...users, ...serviceAccounts];
        }),
};

// NAMESPACE_SEARCH finds groups and workspaces whose paths match the text, listing the first ones before any is
// typed.
const NAMESPACE_SEARCH: FieldSearch<SearchContext> = {
    searchesEmpty: true,
    noMatches: 'No groups or workspaces match',
    run: (text, { environment }) => !environment ? NO_RESULTS : fetchQuery<auditEventSearchFieldsNamespacesQuery>(environment, graphql`
        query auditEventSearchFieldsNamespacesQuery($search: String!) {
            namespaces(first: 50, search: $search, sort: FULL_PATH_ASC) {
                edges {
                    node {
                        __typename
                        id
                        fullPath
                    }
                }
            }
        }
    `, { search: text }, { fetchPolicy: 'network-only' })
        .map(response => response.namespaces.edges?.flatMap(edge => edge?.node
            ? [{ value: edge.node.fullPath, label: edge.node.fullPath, description: edge.node.__typename === 'Workspace' ? 'workspace' : 'group' }]
            : []) ?? []),
};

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

const EXCLUDABLE: readonly SearchFieldKey[] = ['action', 'resourceType', 'result', 'actorType', 'actor'] satisfies ExcludableFilter[];

// operatorsOf offers "is not" on the excludable fields, held in the filters' list of the fields that exclude.
const operatorsOf = (key: SearchFieldKey): FieldOperators<AuditEventFilterState> | undefined => EXCLUDABLE.includes(key)
    ? search.exclusionOperators<AuditEventFilterState>(key, filters => filters.excluded, (filters, keys) => ({ ...filters, excluded: keys as ExcludableFilter[] }))
    : undefined;

// listField is a field over one of the filters' value lists.
function listField<T extends string>(
    key: SearchFieldKey,
    title: string,
    queryKey: string,
    values: (filters: AuditEventFilterState) => T[],
    update: (filters: AuditEventFilterState, values: T[]) => AuditEventFilterState,
    options: (context: SearchContext) => SearchOption[],
    monospaceDescriptions = false,
): SearchField {
    return search.listField<AuditEventFilterState, SearchContext>({
        key,
        title,
        queryKey,
        suggestions: { kind: 'list', options, monospaceDescriptions },
        operators: operatorsOf(key),
        values,
        setValues: (filters, next) => update(filters, next as T[]),
        unknownLabel: value => value.toLowerCase(),
    });
}

// singleField is a field that holds at most one value, read and written as an option.
function singleField(
    field: Pick<SearchField, 'title' | 'queryKey' | 'validate' | 'available'> & { key: SearchFieldKey, suggestions: Suggestions<SearchContext> },
    read: (filters: AuditEventFilterState) => SearchOption | null,
    write: (filters: AuditEventFilterState, option: SearchOption | null) => AuditEventFilterState,
): SearchField {
    return search.singleField<AuditEventFilterState, SearchContext>({ ...field, operators: operatorsOf(field.key), read, write });
}

// SEARCH_FIELDS are every field the search bar can set, in the order their chips show. A field's availability may
// depend only on the fields before it, as the scope's does on the namespace's.
export const SEARCH_FIELDS: readonly SearchField[] = [
    listField('action', 'Action', 'action', f => f.actions, (f, actions) => ({ ...f, actions }),
        ({ catalogActions }) => actionOptions(catalogActions), true),
    listField('resourceType', 'Resource type', 'resource_type', f => f.resourceTypes, (f, resourceTypes) => ({ ...f, resourceTypes }),
        ({ catalogActions }) => resourceTypesOf(catalogActions).map(type => ({ value: type, label: humanize(type.toLowerCase()).toLowerCase() }))),
    listField('result', 'Result', 'result', f => f.results, (f, results) => ({ ...f, results }), () => RESULTS),
    listField('actorType', 'Actor type', 'type', f => f.actorTypes, (f, actorTypes) => ({ ...f, actorTypes }), () => ACTOR_TYPES),
    singleField({
        key: 'actor',
        title: 'Actor',
        queryKey: 'actor',
        suggestions: {
            kind: 'search',
            search: ACTOR_SEARCH,
            // The search can't take a UUID, so a pasted one gets the reason instead of "nothing matched".
            noMatchReason: text => isUUID(text) ? filterIDError('Actor', text) : undefined,
        },
        // A global ID or TRN can be pasted in place of a search, such as for a job or VCS provider.
        validate: text => filterIDError('Actor', text),
    }, f => f.actor ? { value: f.actor.principalId, label: f.actor.label } : null,
    (f, option) => ({ ...f, actor: option ? { principalId: option.value, label: option.label } : null })),
    singleField({
        key: 'target',
        title: 'Target',
        queryKey: 'target',
        suggestions: { kind: 'freeForm', hint: "a target's global ID or TRN" },
        validate: text => filterIDError('Target', text),
    }, f => f.target ? { value: f.target.resourceId, label: f.target.label } : null,
    (f, option) => ({ ...f, target: option ? { resourceId: option.value, label: option.label } : null })),
    singleField({
        key: 'request',
        title: 'Request',
        queryKey: 'request',
        suggestions: { kind: 'freeForm', hint: 'a request ID' },
        validate: requestIDError,
    }, f => f.requestId ? { value: f.requestId, label: f.requestId } : null,
    (f, option) => ({ ...f, requestId: option?.value ?? null })),
    singleField({
        key: 'ip',
        title: 'IP address',
        queryKey: 'ip',
        suggestions: { kind: 'freeForm', hint: 'an IP address or CIDR range' },
        validate: ipRangeError,
        available: context => !!context.ipSearch,
    }, f => f.actorIp ? { value: f.actorIp, label: f.actorIp } : null,
    (f, option) => ({ ...f, actorIp: option?.value ?? null })),
    singleField({
        key: 'adminMode',
        title: 'Admin mode',
        queryKey: 'admin',
        // The value is what admin:true types; the label is what the chip says.
        suggestions: { kind: 'list', options: () => [ADMIN_MODE_ON] },
    }, f => f.adminModeOnly ? ADMIN_MODE_ON : null, (f, option) => ({ ...f, adminModeOnly: !!option })),
    singleField({
        key: 'log',
        title: 'Log',
        queryKey: 'log',
        suggestions: { kind: 'list', options: () => [SYSTEM_LOG] },
        available: context => !!context.namespaceFilter,
    // The system log has no namespaces, so choosing it leaves any namespace.
    }, f => f.systemLogOnly ? SYSTEM_LOG : null,
    (f, option) => option ? { ...f, systemLogOnly: true, namespace: null, includeDescendants: true } : { ...f, systemLogOnly: false }),
    singleField({
        key: 'namespace',
        title: 'Namespace',
        queryKey: 'namespace',
        suggestions: { kind: 'search', search: NAMESPACE_SEARCH },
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
        available: context => !!context.descendantsLabel,
        // The value reads the same whatever the view calls it, so a link's scope can be read before it's offered.
        suggestions: { kind: 'list', options: ({ descendantsLabel }) => [{ value: 'own', label: descendantsLabel?.toLowerCase() ?? 'own events only' }] },
    }, f => f.includeDescendants ? null : { value: 'own', label: 'own events only' },
    (f, option) => ({ ...f, includeDescendants: !option })),
];

export function availableFields(context: SearchContext): SearchField[] {
    return search.availableFields(SEARCH_FIELDS, context);
}

export function fieldByKey(key: SearchFieldKey): SearchField {
    return SEARCH_FIELDS.find(field => field.key === key) as SearchField;
}

// fieldByQueryKey finds a field by the key typed for it, whether or not the view offers it.
export function fieldByQueryKey(queryKey: string): SearchField | undefined {
    return search.fieldByQueryKey(SEARCH_FIELDS, queryKey);
}

export function isExcluded(filters: AuditEventFilterState, field: SearchField): boolean {
    return search.selectedOperator(filters, field) === IS_NOT;
}

// applyTerm sets one of a field's values, as one it matches or, when excluded, one it leaves out.
export function applyTerm(
    filters: AuditEventFilterState,
    field: SearchField,
    option: SearchOption,
    excluded: boolean,
    context: SearchContext,
): { filters: AuditEventFilterState } | { error: string } {
    return search.applyTerm(filters, field, option, excluded ? IS_NOT : IS, context);
}

// actionOptions offers the catalog's actions by their friendly names, the rows' titles, sorted by them, with the
// action itself beside each. Typing either one finds it.
export function actionOptions(catalogActions: readonly string[]): SearchOption[] {
    return catalogActions
        .map(action => ({ value: action, label: actionTitle(action), description: action }))
        .sort((a, b) => a.label.localeCompare(b.label));
}

// matchingActions are every catalog action whose friendly name or catalog name contains the text.
export function matchingActions(catalogActions: readonly string[], text: string): SearchOption[] {
    return search.matchingOptions(actionOptions(catalogActions), text, Infinity);
}
