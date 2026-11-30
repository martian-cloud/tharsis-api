import { AuditEventSummary } from './AuditEventDetails';
import { humanize } from './AuditEventField';

// The past and present forms of the verbs catalog actions end in.
const VERBS: Record<string, [string, string]> = {
    create: ['created', 'create'],
    update: ['updated', 'update'],
    delete: ['deleted', 'delete'],
    lock: ['locked', 'lock'],
    unlock: ['unlocked', 'unlock'],
    apply: ['applied', 'apply'],
    plan: ['planned', 'plan'],
    cancel: ['canceled', 'cancel'],
    execute: ['ran', 'run'],
    claim: ['claimed', 'claim'],
    migrate: ['migrated', 'migrate'],
    login: ['signed in to', 'sign in to'],
    set: ['set', 'set'],
};

// Summaries for actions whose verb names the thing acted on, so the target isn't the sentence's object.
const ACTION_SUMMARIES: Record<string, AuditEventSummary> = {
    'user.admin_mode_activate': { past: 'activated', present: 'activate', object: 'admin mode' },
    'user.admin_mode_deactivate': { past: 'deactivated', present: 'deactivate', object: 'admin mode' },
};

// genericSummary describes an action from its catalog name and primary target, for an event whose details the
// UI has no summary for: namespace_membership.update on target "a" reads "updated namespace membership a".
export function genericSummary(action: string, targetName: string | null | undefined): AuditEventSummary {
    const known = ACTION_SUMMARIES[action];
    if (known) {
        return known;
    }

    const [category = action, verb = ''] = action.split('.');
    const words = verb.replace(/_/g, ' ');
    const [past, present] = VERBS[verb] ?? [`ran ${words} on`, `run ${words} on`];
    const resource = category.replace(/_/g, ' ');
    return { past, present, object: targetName ? `${resource} ${targetName}` : resource };
}

// summaryVerb is the verb phrase for an event's outcome: what the actor did, or what it tried to do.
export function summaryVerb(summary: AuditEventSummary, result: string): string {
    switch (result) {
        case 'SUCCESS':
            return summary.past;
        case 'DENIED':
            return `was denied permission to ${summary.present}`;
        default:
            return `failed to ${summary.present}`;
    }
}

// Short titles for actions a generic title would word poorly.
const ACTION_TITLES: Record<string, { done: string, attempted: string }> = {
    'namespace_membership.update': { done: 'Role changed', attempted: 'Role change' },
    'user.admin_mode_activate': { done: 'Admin mode activated', attempted: 'Admin mode activation' },
    'user.admin_mode_deactivate': { done: 'Admin mode deactivated', attempted: 'Admin mode deactivation' },
    'audit_log.recovered': { done: 'Audit log recovered', attempted: 'Audit log recovery' },
    'user.audit_pii_erase': { done: 'Personal data erased', attempted: 'Personal data erasure' },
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

    const words = verb.replace(/_/g, ' ');
    const resource = humanize(category);
    const past = VERBS[verb]?.[0];
    return done && past ? `${resource} ${past}` : `${resource} ${words}`.trim();
}

// actionTitle is an action's friendly name, such as "Role changed": the title its successful events' rows show. The
// action filter names actions by it, so a filter reads the way the rows it matches do.
export function actionTitle(action: string): string {
    return eventTitle(action, 'SUCCESS');
}
