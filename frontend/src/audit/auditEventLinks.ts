import { createContext, useContext } from 'react';
import { useHref } from 'react-router-dom';

// AuditEventsPathContext is the path of the page listing the view's events, such as /groups/acme/-/audit_events.
// Each event's own page is under it, by the event's global ID.
export const AuditEventsPathContext = createContext<string | null>(null);

export const auditEventPath = (eventsPath: string, id: string) => `${eventsPath}/${encodeURIComponent(id)}`;

// useAuditEventURL is the full URL of an event's own page, to share or open in another tab, or null outside an
// audit event page.
export function useAuditEventURL(id: string): string | null {
    const eventsPath = useContext(AuditEventsPathContext);
    // useHref adds the app's base path, if it has one.
    const href = useHref(eventsPath ? auditEventPath(eventsPath, id) : '.');
    return eventsPath ? new URL(href, window.location.origin).toString() : null;
}

// TargetResource is the fields of a target's resource that its page's path is built from.
export interface TargetResource {
    readonly __typename: string
    readonly id?: string
    readonly fullPath?: string
    readonly groupPath?: string
    readonly name?: string
    readonly registryNamespace?: string
    readonly system?: string
    readonly type?: string
    readonly namespacePath?: string
    readonly group?: { readonly fullPath: string } | null
    readonly namespace?: { readonly fullPath: string } | null
}

// targetPath returns the path of a target's page, or null when it has none or its resource is gone or can't be
// viewed. workspacePath is the event's workspace, where the events of runs, jobs and versions are recorded, since
// those resources don't name it. A shared runner's page is in the admin area, which only admins can open.
export function targetPath(resource: TargetResource | null | undefined, workspacePath: string | null | undefined, admin: boolean): string | null {
    if (!resource?.id) {
        return null;
    }
    const { id } = resource;
    const inGroup = (path: string | null | undefined, page: string) => (path ? `/groups/${path}/-/${page}` : null);
    const inWorkspace = (page: string) => inGroup(workspacePath, `${page}/${id}`);

    switch (resource.__typename) {
        case 'Group':
        case 'Workspace':
            return resource.fullPath ? `/groups/${resource.fullPath}` : null;
        case 'ServiceAccount':
            return inGroup(resource.groupPath, `service_accounts/${id}`);
        case 'ManagedIdentity':
            return inGroup(resource.groupPath, `managed_identities/${id}`);
        case 'Policy':
            return inGroup(resource.groupPath, `policies/${id}`);
        case 'VCSProvider':
            return inGroup(resource.groupPath, `vcs_providers/${id}`);
        case 'Package':
            return inGroup(resource.groupPath, `packages/${id}`);
        case 'FederatedRegistry':
            return inGroup(resource.group?.fullPath, `federated_registries/${id}`);
        case 'Runner':
            if (resource.type === 'shared') {
                return admin ? `/admin/runners/${id}` : null;
            }
            return inGroup(resource.groupPath, `runners/${id}`);
        case 'TerraformModule':
            return resource.registryNamespace && resource.name && resource.system
                ? `/module-registry/${resource.registryNamespace}/${resource.name}/${resource.system}`
                : null;
        case 'TerraformProvider':
            return resource.registryNamespace && resource.name ? `/provider-registry/${resource.registryNamespace}/${resource.name}` : null;
        case 'Team':
            return resource.name ? `/teams/${resource.name}` : null;
        case 'NamespaceMembership':
            return inGroup(resource.namespace?.fullPath, 'members');
        case 'NamespaceVariable':
            return inGroup(resource.namespacePath, 'variables');
        case 'CleanupPolicy':
            return inGroup(resource.namespacePath, 'cleanup_policies');
        case 'Run':
            return inWorkspace('runs');
        case 'Job':
            return inWorkspace('jobs');
        case 'StateVersion':
            return inWorkspace('state_versions');
        case 'ConfigurationVersion':
            return inWorkspace('configuration_versions');
        default:
            return null;
    }
}
