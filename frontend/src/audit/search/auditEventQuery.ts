import { AuditEventFilterState } from './AuditEventFilters';
import {
    applyTerm, availableFields, fieldByKey, fieldByQueryKey, matchingActions, SearchContext, SearchField, SearchOption,
} from './auditEventSearchFields';

export interface ParsedQuery {
    filters: AuditEventFilterState
    errors: string[]
}

// Typed list values match an option's value or label, ignoring case, with underscores for spaces.
export const normalize = (text: string) => text.toLowerCase().replace(/ /g, '_');

// The most options an unknown list value's error lists.
const MAX_LISTED_OPTIONS = 8;

// termOption reads a typed value as one of the field's values, or says why it can't be one.
export function termOption(field: SearchField, value: string, context: SearchContext): { option: SearchOption } | { error: string } {
    if (field.suggestions !== 'list') {
        const error = field.validate?.(value);
        return error ? { error } : { option: { value, label: value } };
    }

    const options = field.options?.(context) ?? [];
    const wanted = normalize(value);
    const option = options.find(o => normalize(o.value) === wanted || normalize(o.label) === wanted);
    if (option) {
        return { option };
    }
    const hint = options.length <= MAX_LISTED_OPTIONS ? `: use ${options.map(o => normalize(o.value)).join(', ')}` : '';
    return { error: `Unknown ${field.title.toLowerCase()} "${value}"${hint}` };
}

// parseAuditEventQuery applies a query such as "result:denied type:service_account membership" to the filters:
// each key:value sets one of the search bar's fields, and each other word adds the catalog actions it matches, as
// the bar's suggestions do. A leading - excludes the term's values instead, as in -type:job or -membership. It
// returns the updated filters and an error for each term it couldn't use.
export function parseAuditEventQuery(query: string, filters: AuditEventFilterState, context: SearchContext): ParsedQuery {
    let result = filters;
    const errors: string[] = [];
    const fields = availableFields(context);
    const actionField = fieldByKey('action');

    const apply = (field: SearchField, option: SearchOption, excluded: boolean) => {
        const applied = applyTerm(result, field, option, excluded, context);
        if ('error' in applied) {
            errors.push(applied.error);
        } else {
            result = applied.filters;
        }
    };

    for (const word of query.trim().split(/\s+/).filter(Boolean)) {
        const excluded = word.length > 1 && word.startsWith('-');
        const term = excluded ? word.slice(1) : word;
        const separator = term.indexOf(':');
        const key = separator > 0 ? term.slice(0, separator).toLowerCase() : null;
        const value = separator > 0 ? term.slice(separator + 1) : term;

        if (!value) {
            errors.push(`"${term}" has no value`);
            continue;
        }

        if (key === null) {
            const matches = matchingActions(context.catalogActions, value);
            if (matches.length === 0) {
                errors.push(`No action matches "${value}"`);
            }
            matches.forEach(option => apply(actionField, option, excluded));
            continue;
        }

        const field = fieldByQueryKey(key);
        if (!field || !fields.includes(field)) {
            errors.push(field
                ? `${field.title} isn't available here`
                : `Unknown key "${key}": use ${fields.map(f => f.queryKey).join(', ')}`);
            continue;
        }

        const parsed = termOption(field, value, context);
        if ('error' in parsed) {
            errors.push(parsed.error);
        } else {
            apply(field, parsed.option, excluded);
        }
    }

    return { filters: result, errors };
}
