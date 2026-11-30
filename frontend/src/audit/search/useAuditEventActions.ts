import graphql from 'babel-plugin-relay/macro';
import { useLazyLoadQuery } from 'react-relay/hooks';
import { AuditEventTargetType } from './AuditEventFilters';
import { useAuditEventActionsQuery } from './__generated__/useAuditEventActionsQuery.graphql';

// useAuditEventActions returns every action in the audit event catalog. It suspends until they load.
export function useAuditEventActions(): readonly string[] {
    const { auditEventActions } = useLazyLoadQuery<useAuditEventActionsQuery>(graphql`
        query useAuditEventActionsQuery {
            auditEventActions
        }
    `, {}, { fetchPolicy: 'store-or-network' });
    return auditEventActions;
}

// resourceTypesOf returns the resource types the catalog has actions on, the categories of its action names, as
// GraphQL enum values.
export function resourceTypesOf(actions: readonly string[]): AuditEventTargetType[] {
    return [...new Set(actions.map(action => action.split('.')[0].toUpperCase() as AuditEventTargetType))].sort();
}
