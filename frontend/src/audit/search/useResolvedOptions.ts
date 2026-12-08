import graphql from 'babel-plugin-relay/macro';
import { useCallback, useEffect } from 'react';
import { fetchQuery, useRelayEnvironment } from 'react-relay/hooks';
import { Environment } from 'relay-runtime';
import { shortID, targetLabel } from '../AuditEventField';
import { AuditEventFilterState } from './AuditEventFilters';
import { KnownOptions, optionKey } from './auditEventFilterParams';
import { fieldByKey, SearchField, SearchOption } from './auditEventSearchFields';
import { useResolvedOptionsActorQuery } from './__generated__/useResolvedOptionsActorQuery.graphql';
import { useResolvedOptionsNamespaceQuery } from './__generated__/useResolvedOptionsNamespaceQuery.graphql';
import { useResolvedOptionsTargetQuery } from './__generated__/useResolvedOptionsTargetQuery.graphql';

// Where a target's label is looked up: the view's log and time range, which hold the events the target filter finds.
export interface TargetLookupScope {
    namespacePath: string | null
    timeRangeStart: string | null
    timeRangeEnd: string | null
}

const isTRN = (value: string) => value.startsWith('trn:');

// An actor's label is what the actor search shows for it: a user's username or a service account's path.
async function actorLabel(environment: Environment, id: string): Promise<string | null> {
    const data = await fetchQuery<useResolvedOptionsActorQuery>(environment, graphql`
        query useResolvedOptionsActorQuery($id: String!) {
            node(id: $id) {
                ... on User {
                    username
                }
                ... on ServiceAccount {
                    resourcePath
                }
            }
        }
    `, { id }).toPromise();
    return data?.node?.username ?? data?.node?.resourcePath ?? null;
}

// A target's label is the one its events recorded, as the cards show it, so a deleted target still has one.
async function targetLabelOf(environment: Environment, id: string, scope: TargetLookupScope): Promise<string | null> {
    const data = await fetchQuery<useResolvedOptionsTargetQuery>(environment, graphql`
        query useResolvedOptionsTargetQuery($namespacePath: String, $filter: AuditEventFilter!) {
            auditEvents(first: 1, namespacePath: $namespacePath, filter: $filter) {
                edges {
                    node {
                        targets {
                            resourceId
                            name
                            groupPath
                        }
                    }
                }
            }
        }
    `, {
        namespacePath: scope.namespacePath,
        filter: { targetId: id, timeRangeStart: scope.timeRangeStart, timeRangeEnd: scope.timeRangeEnd },
    }).toPromise();
    const target = data?.auditEvents.edges?.[0]?.node?.targets.find(t => t.resourceId === id);
    return target ? targetLabel(target) : null;
}

async function namespaceType(environment: Environment, fullPath: string): Promise<string | undefined> {
    const data = await fetchQuery<useResolvedOptionsNamespaceQuery>(environment, graphql`
        query useResolvedOptionsNamespaceQuery($fullPath: String!) {
            namespace(fullPath: $fullPath) {
                __typename
            }
        }
    `, { fullPath }).toPromise();
    switch (data?.namespace?.__typename) {
        case 'Group': return 'group';
        case 'Workspace': return 'workspace';
        default: return undefined;
    }
}

// useLookup looks up the option for value once, when it's set and not yet known, and calls back with it. A failed
// lookup calls back with the fallback, so it isn't tried again.
function useLookup(
    field: SearchField,
    value: string | null,
    lookup: (value: string) => Promise<SearchOption>,
    fallback: (value: string) => SearchOption,
    onResolved: (field: SearchField, option: SearchOption) => void,
) {
    useEffect(() => {
        if (!value) {
            return;
        }
        let active = true;
        lookup(value)
            .catch(() => fallback(value))
            .then(option => {
                if (active) {
                    onResolved(field, option);
                }
            });
        return () => {
            active = false;
        };
    }, [field, value, lookup, fallback, onResolved]);
}

const ACTOR_FIELD = fieldByKey('actor');
const TARGET_FIELD = fieldByKey('target');
const NAMESPACE_FIELD = fieldByKey('namespace');

const idFallback = (value: string): SearchOption => ({ value, label: shortID(value) });
const pathFallback = (value: string): SearchOption => ({ value, label: value });

// useResolvedOptions looks up what a link's filters can't say, once each, for filters read from a URL opened fresh:
// the actor's and target's labels for their global IDs, and whether the namespace is a group or a workspace. A TRN
// is its own label. onResolved must be stable.
export function useResolvedOptions(
    filters: AuditEventFilterState,
    known: KnownOptions,
    scope: TargetLookupScope,
    onResolved: (field: SearchField, option: SearchOption) => void,
) {
    const environment = useRelayEnvironment();
    const unknown = (field: SearchField, value: string | undefined) =>
        value && !isTRN(value) && !known.has(optionKey(field, value)) ? value : null;

    const actorId = unknown(ACTOR_FIELD, filters.actor?.principalId);
    const targetId = unknown(TARGET_FIELD, filters.target?.resourceId);
    const namespacePath = filters.namespace?.type === null ? unknown(NAMESPACE_FIELD, filters.namespace.fullPath) : null;
    const { namespacePath: scopePath, timeRangeStart, timeRangeEnd } = scope;

    useLookup(ACTOR_FIELD, actorId, useCallback(async (id: string) => {
        const label = await actorLabel(environment, id);
        return label ? { value: id, label } : idFallback(id);
    }, [environment]), idFallback, onResolved);

    useLookup(TARGET_FIELD, targetId, useCallback(async (id: string) => {
        const label = await targetLabelOf(environment, id, { namespacePath: scopePath, timeRangeStart, timeRangeEnd });
        return label ? { value: id, label } : idFallback(id);
    }, [environment, scopePath, timeRangeStart, timeRangeEnd]), idFallback, onResolved);

    useLookup(NAMESPACE_FIELD, namespacePath, useCallback(async (path: string) => (
        { value: path, label: path, description: await namespaceType(environment, path) }
    ), [environment]), pathFallback, onResolved);
}
