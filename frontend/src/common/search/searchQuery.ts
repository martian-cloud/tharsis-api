import {
    applyTerm, availableFields, defaultOperator, fieldByQueryKey, findOperator, negation, SearchConfig, SearchField, SearchOption,
    selectedOperator, typedOperator,
} from './searchFields';

export interface ParsedQuery<F> {
    filters: F
    errors: string[]
}

// Typed list values match an option's value or label, ignoring case, with underscores for spaces.
export const normalize = (text: string) => text.toLowerCase().replace(/ /g, '_');

// The most options an unknown list value's error lists.
const MAX_LISTED_OPTIONS = 8;

// termOption reads a typed value as one of the field's values with the operator, or says why it can't be one.
export function termOption<F, C>(field: SearchField<F, C>, value: string, context: C, operator = defaultOperator(field)): { option: SearchOption } | { error: string } {
    if (field.suggestions.kind !== 'list') {
        const error = field.validate?.(value, operator);
        return error ? { error } : { option: { value, label: value } };
    }

    const options = field.suggestions.options(context);
    const wanted = normalize(value);
    const option = options.find(o => normalize(o.value) === wanted || normalize(o.label) === wanted);
    if (option) {
        return { option };
    }
    const hint = options.length <= MAX_LISTED_OPTIONS ? `: use ${options.map(o => normalize(o.value)).join(', ')}` : '';
    return { error: `Unknown ${field.title.toLowerCase()} "${value}"${hint}` };
}

// termOperator reads a term's operator: the field's negation for a leading -, the one whose symbol the value starts
// with, or the default. text is the value without the symbol.
function termOperator<F, C>(field: SearchField<F, C>, value: string, negated: boolean): { operator: string, text: string } | { error: string } {
    if (!negated) {
        return typedOperator(field, value);
    }
    const operator = negation(field);
    return operator ? { operator: operator.key, text: value } : { error: `${field.title} can't be excluded` };
}

// parseSearchQuery applies typed terms such as "-type:job version:>=5.0.0" the way choosing them in the bar would, and
// returns an error for each term it couldn't use rather than dropping the whole query.
export function parseSearchQuery<F, C>(config: SearchConfig<F, C>, query: string, filters: F, context: C): ParsedQuery<F> {
    let result = filters;
    const errors: string[] = [];
    const fields = availableFields(config.fields, context);
    const freeTextField = config.freeText && fields.find(field => field.key === config.freeText?.field);

    const apply = (field: SearchField<F, C>, option: SearchOption, operator: string) => {
        const applied = applyTerm(result, field, option, operator, context);
        if ('error' in applied) {
            errors.push(applied.error);
        } else {
            result = applied.filters;
        }
    };

    const applyValue = (field: SearchField<F, C>, value: string, negated: boolean) => {
        const typed = termOperator(field, value, negated);
        if ('error' in typed) {
            errors.push(typed.error);
            return;
        }
        if (!typed.text) {
            errors.push(`"${value}" has no value`);
            return;
        }
        const parsed = termOption(field, typed.text, context, typed.operator);
        if ('error' in parsed) {
            errors.push(parsed.error);
        } else {
            apply(field, parsed.option, typed.operator);
        }
    };

    for (const word of query.trim().split(/\s+/).filter(Boolean)) {
        const negated = word.length > 1 && word.startsWith('-');
        const term = negated ? word.slice(1) : word;
        const separator = term.indexOf(':');
        const key = separator > 0 ? term.slice(0, separator).toLowerCase() : null;
        const value = separator > 0 ? term.slice(separator + 1) : term;

        if (!value) {
            errors.push(`"${term}" has no value`);
            continue;
        }

        if (key === null) {
            const match = config.freeText?.match;
            if (!freeTextField) {
                errors.push(`"${term}" has no key: use ${fields.map(f => f.queryKey).join(', ')}`);
            } else if (!match) {
                applyValue(freeTextField, value, negated);
            } else {
                const operator = termOperator(freeTextField, value, negated);
                const matches = match.find(value, context);
                if ('error' in operator) {
                    errors.push(operator.error);
                } else if (matches.length === 0) {
                    errors.push(`No ${match.one} matches "${value}"`);
                } else {
                    matches.forEach(option => apply(freeTextField, option, operator.operator));
                }
            }
            continue;
        }

        const field = fieldByQueryKey(config.fields, key);
        if (!field || !fields.includes(field)) {
            errors.push(field
                ? `${field.title} isn't available here`
                : `Unknown key "${key}": use ${fields.map(f => f.queryKey).join(', ')}`);
            continue;
        }
        applyValue(field, value, negated);
    }

    return { filters: result, errors };
}

// formatSearchQuery writes the filters as the text parseSearchQuery reads back, as "provider:hashicorp/aws
// version:>=5.0.0" or "-type:job". Values are written as typed, so a list value is written normalized.
export function formatSearchQuery<F, C>(config: SearchConfig<F, C>, filters: F, context: C): string {
    return availableFields(config.fields, context).flatMap(field => {
        const operator = findOperator(field, selectedOperator(filters, field));
        const prefix = operator?.excludes ? '-' : '';
        const symbol = operator && !operator.excludes && operator.key !== defaultOperator(field) ? operator.symbol ?? '' : '';
        return field.selected(filters, context).map(option =>
            `${prefix}${field.queryKey}:${symbol}${field.suggestions.kind === 'list' ? normalize(option.value) : option.value}`);
    }).join(' ');
}
