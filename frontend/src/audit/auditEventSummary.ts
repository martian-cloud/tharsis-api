// Words kept in a fixed case when a catalog name is turned into words.
const WORDS: Record<string, string> = {
    api: 'API',
    aws: 'AWS',
    cli: 'CLI',
    github: 'GitHub',
    gitlab: 'GitLab',
    hcl: 'HCL',
    id: 'ID',
    ids: 'IDs',
    idp: 'IdP',
    ip: 'IP',
    jws: 'JWS',
    oauth: 'OAuth',
    oidc: 'OIDC',
    opa: 'OPA',
    scim: 'SCIM',
    sha: 'SHA',
    sha256: 'SHA-256',
    ui: 'UI',
    url: 'URL',
    vcs: 'VCS',
};

// words turns a catalog name, such as managed_identity, into sentence-case words, keeping acronyms and product
// names as they're written.
export function words(value: string): string {
    const parts = value.toLowerCase().split(/[_.\s]+/).filter(Boolean).map(word => WORDS[word] ?? word);
    if (parts.length === 0) {
        return value;
    }
    const first = parts[0];
    parts[0] = first === first.toLowerCase() ? first.charAt(0).toUpperCase() + first.slice(1) : first;
    return parts.join(' ');
}

// The past forms of the verbs catalog actions end in, for their titles, such as Workspace updated.
const VERBS: Record<string, string> = {
    create: 'created',
    update: 'updated',
    delete: 'deleted',
    lock: 'locked',
    unlock: 'unlocked',
    apply: 'applied',
    plan: 'planned',
    cancel: 'canceled',
    execute: 'ran',
    claim: 'claimed',
    migrate: 'migrated',
    set: 'set',
    discard: 'discarded',
    undiscard: 'undiscarded',
    approve: 'approved',
    reject: 'rejected',
    override: 'overrode',
    upload: 'uploaded',
    move: 'moved',
    assign: 'assigned',
    unassign: 'unassigned',
    enable: 'enabled',
    disable: 'disabled',
    revoke: 'revoked',
    closed: 'closed',
    recovered: 'recovered',
};

// Short titles for actions a generic title would word poorly.
const ACTION_TITLES: Record<string, { done: string, attempted: string }> = {
    'namespace_membership.create': { done: 'Member added', attempted: 'Member addition' },
    'namespace_membership.update': { done: 'Role changed', attempted: 'Role change' },
    'namespace_membership.delete': { done: 'Member removed', attempted: 'Member removal' },
    'group.migrated_out': { done: 'Group moved out', attempted: 'Group move' },
    'group.migrated_in': { done: 'Group moved in', attempted: 'Group move' },
    'variable.set': { done: 'Variables set', attempted: 'Variables set' },
    'run.auto_apply_set': { done: 'Auto-apply changed', attempted: 'Auto-apply change' },
    'run.node_retry': { done: 'Run stage retried', attempted: 'Run stage retry' },
    'workspace.dependency_lock_file_delete': { done: 'Dependency lock file deleted', attempted: 'Dependency lock file deletion' },
    'managed_identity.alias_create': { done: 'Alias created', attempted: 'Alias creation' },
    'managed_identity.alias_delete': { done: 'Alias deleted', attempted: 'Alias deletion' },
    'managed_identity.credentials_issue': { done: 'Credentials issued', attempted: 'Credentials request' },
    'team.member_add': { done: 'Team member added', attempted: 'Team member addition' },
    'team.member_update': { done: 'Team member updated', attempted: 'Team member update' },
    'team.member_remove': { done: 'Team member removed', attempted: 'Team member removal' },
    'service_account.client_credentials_reset': { done: 'Client secret reset', attempted: 'Client secret reset' },
    'runner.service_account_assign': { done: 'Service account assigned', attempted: 'Service account assignment' },
    'runner.service_account_unassign': { done: 'Service account unassigned', attempted: 'Service account unassignment' },
    'vcs_provider.oauth_token_reset': { done: 'OAuth token reset', attempted: 'OAuth token reset' },
    'vcs_provider.oauth_authorize': { done: 'OAuth authorized', attempted: 'OAuth authorization' },
    'federated_registry.tokens_issue': { done: 'Registry tokens issued', attempted: 'Registry token request' },
    'user.logout': { done: 'Signed out', attempted: 'Sign-out' },
    'user_session.revoke': { done: 'Session revoked', attempted: 'Session revocation' },
    'user.admin_status_update': { done: 'Admin status changed', attempted: 'Admin status change' },
    'user.password_set': { done: 'Password set', attempted: 'Password change' },
    'scim_token.create': { done: 'SCIM token issued', attempted: 'SCIM token request' },
    'asym_signing_key.status_change': { done: 'Signing key status changed', attempted: 'Signing key status change' },
    'user.admin_mode_activate': { done: 'Admin mode activated', attempted: 'Admin mode activation' },
    'user.admin_mode_deactivate': { done: 'Admin mode deactivated', attempted: 'Admin mode deactivation' },
    'audit_log.recovered': { done: 'Audit log recovered', attempted: 'Audit log recovery' },
    'user.audit_pii_erase': { done: 'Personal data erased', attempted: 'Personal data erasure' },
    'user.audit_pii_decrypt': { done: 'Personal data read', attempted: 'Personal data access' },
};

// eventTitle is the short title of an event's row: what happened, such as "Workspace updated", or for an event
// that was denied or failed, what was tried, such as "Workspace update".
export function eventTitle(action: string, result: string): string {
    const done = result === 'SUCCESS';
    const known = ACTION_TITLES[action];
    if (known) {
        return done ? known.done : known.attempted;
    }

    const [category = action, verb = ''] = action.split('.');
    if (verb === 'login') {
        return done ? 'Signed in' : 'Sign-in';
    }

    const verbWords = verb.replace(/_/g, ' ');
    const resource = words(category);
    const past = VERBS[verb];
    return done && past ? `${resource} ${past}` : `${resource} ${verbWords}`.trim();
}

// actionTitle is an action's friendly name, such as "Role changed": the title its successful events' rows show. The
// action filter names actions by it, so a filter reads the way the rows it matches do.
export function actionTitle(action: string): string {
    return eventTitle(action, 'SUCCESS');
}
