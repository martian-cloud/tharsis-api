// Pure helpers for "Use existing config", which copies the run-scoped variables of the last applied run.
import { nanoid } from 'nanoid';
import type { RunVariableRow, VariableCategory } from './runForm';

export type SourceRunVariable = {
    readonly key: string;
    readonly value: string | null | undefined;
    readonly category: string;
    readonly namespacePath: string | null | undefined;
    readonly sensitive: boolean;
};

export type CurrentNamespaceVariable = {
    readonly key: string;
    readonly category: string;
    readonly value: string | null | undefined;
    readonly sensitive: boolean;
};

const isVariableCategory = (category: string): category is VariableCategory =>
    category === 'terraform' || category === 'environment';

// For example "region" or "TF_LOG (environment)".
const variableLabel = (key: string, category: string) => category === 'terraform' ? key : `${key} (${category})`;

// Picks the variables from a previous run that are safe to send again as run-scoped variables.
//
// Skipped, because the new run gets the same value anyway: a variable with a namespace path (inherited),
// and one whose key, category and value match a current workspace or group variable.
//
// Left out and returned in excludedLabels, so the user can add them by hand:
// - a sensitive variable or one with no readable value, since a run variable can't carry sensitivity;
// - a variable matching a current workspace or group variable whose value differs or can't be read, when
//   the source run is derived or the current value is sensitive, since it may be a stale copy.
//
// A derived run (destroy, reconcile or assessment) stores every inherited variable with its namespace path
// cleared. The API only marks destroy runs, so a run is also treated as derived when none of its variables
// has a namespace path but some match current workspace or group variables.
export function selectReusableVariables(
    runVariables: readonly SourceRunVariable[],
    currentNamespaceVariables: readonly CurrentNamespaceVariable[],
    options: { sourceIsDestroy: boolean }
): { variables: RunVariableRow[]; excludedLabels: string[] } {
    const inherited = new Map(currentNamespaceVariables.map(v => [`${v.category}:${v.key}`, v]));
    const variables: RunVariableRow[] = [];
    const excludedLabels: string[] = [];

    const sourceIsDerived = options.sourceIsDestroy || (
        !runVariables.some(v => v.namespacePath) &&
        runVariables.some(v => inherited.has(`${v.category}:${v.key}`))
    );

    for (const v of runVariables) {
        if (v.namespacePath) {
            continue;
        }
        const { category, value } = v;
        if (v.sensitive || value === null || value === undefined || !isVariableCategory(category)) {
            excludedLabels.push(variableLabel(v.key, category));
            continue;
        }
        const current = inherited.get(`${category}:${v.key}`);
        if (current && current.value === value) {
            continue;
        }
        if (current && (sourceIsDerived || current.sensitive || current.value === null || current.value === undefined)) {
            excludedLabels.push(variableLabel(v.key, category));
            continue;
        }
        variables.push({ key: v.key, value, category, copied: { key: v.key, value, category }, _id: nanoid() });
    }

    return { variables, excludedLabels };
}

// Whether a copied row still has the key, value and category it was copied with.
export function isUnchangedCopy(row: RunVariableRow): boolean {
    return row.copied !== undefined &&
        row.key.trim() === row.copied.key &&
        row.value === row.copied.value &&
        row.category === row.copied.category;
}

// Keeps only the variables the user added or changed, for when another source is picked. An edited copy
// becomes the user's own row.
export function withoutCopiedVariables(rows: RunVariableRow[]): RunVariableRow[] {
    return rows
        .filter(row => !isUnchangedCopy(row))
        .map(row => {
            const own = { ...row };
            delete own.copied;
            return own;
        });
}

// A variable row the user hasn't filled in.
export const isBlankVariable = (v: RunVariableRow) => v.key.trim() === '' && v.value === '';

// Adds copied variables without overwriting rows the user already has, and drops blank rows.
export function mergeVariables(current: RunVariableRow[], copied: RunVariableRow[]): RunVariableRow[] {
    const kept = current.filter(row => !isBlankVariable(row));
    const existing = new Set(kept.map(v => `${v.category}:${v.key.trim()}`));
    return [...kept, ...copied.filter(v => !existing.has(`${v.category}:${v.key}`))];
}
