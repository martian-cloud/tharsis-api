import {
    excludes, FieldOperator, fieldOperators, FreeText, IS, matchingOptions, negation, QuickFilter, SearchConfig, SearchField,
    SearchOption,
} from './searchFields';

// The number of free-text matches offered while typing before a field is chosen.
const MATCHES_SUGGESTED = 5;

export type Match<C> = NonNullable<FreeText<C>['match']>;

// Item is one row of the suggestions: a field to filter by, a quick filter, an operator or a value of the field being
// set, the text as typed for a free-form field, every free-text match, or one match to filter by straight away. Text
// typed with a leading - offers the fields and matches to exclude, with the field's negation as their operator.
export type Item<F, C> =
    // operator is set for a field typed with a leading -, whose operator is then already chosen.
    | { kind: 'field', field: SearchField<F, C>, operator: string | null }
    | { kind: 'quickFilter', filter: QuickFilter<F, C>, checked: boolean }
    | { kind: 'operator', field: SearchField<F, C>, operator: FieldOperator, checked: boolean }
    | { kind: 'value', field: SearchField<F, C>, option: SearchOption, checked: boolean }
    // asTerm is set for free text typed before any field was chosen, which the item names the field for.
    | { kind: 'freeForm', field: SearchField<F, C>, text: string, operator: string, asTerm: boolean }
    | { kind: 'allMatches', field: SearchField<F, C>, match: Match<C>, text: string, options: SearchOption[], operator: string }
    | { kind: 'match', field: SearchField<F, C>, match: Match<C>, option: SearchOption, operator: string };

// sectionOf is the heading an item is listed under: quick filters have their own, at the top, and the rest go under
// the list's heading.
export const sectionOf = <F, C>(item: Item<F, C>, heading: string) => item.kind === 'quickFilter' ? 'Quick filters' : heading;

export const itemKey = <F, C>(item: Item<F, C>) => {
    switch (item.kind) {
        case 'field': return `field:${item.field.key}`;
        case 'quickFilter': return `quickFilter:${item.filter.key}`;
        case 'operator': return `operator:${item.operator.key}`;
        case 'value': return `value:${item.option.value}`;
        case 'freeForm': return 'freeForm';
        case 'allMatches': return 'allMatches';
        case 'match': return `match:${item.option.value}`;
    }
};

export const itemLabel = <F, C>(item: Item<F, C>) => {
    switch (item.kind) {
        case 'field': return item.operator ? `${item.field.title} ${negation(item.field)?.label}` : item.field.title;
        case 'quickFilter': return item.filter.label;
        case 'operator': return item.operator.label;
        case 'freeForm': return item.asTerm ? `${item.field.title} “${item.text}”` : `Use “${item.text}”`;
        case 'allMatches': return `${excludes(item.field, item.operator) ? 'Exclude all' : 'All'} ${item.match.many} matching “${item.text}”`;
        case 'match': return excludes(item.field, item.operator) ? `Exclude ${item.option.label}` : item.option.label;
        case 'value': return item.option.label;
    }
};

export const itemDescription = <F, C>(item: Item<F, C>) => {
    switch (item.kind) {
        case 'match': return item.match.one;
        case 'allMatches': return `${item.options.length} ${item.match.many}`;
        case 'value': return item.option.description;
        case 'operator': return item.operator.symbol;
        default: return undefined;
    }
};

// matchingOperators are the field's operators whose label or symbol starts with the text typed.
export function matchingOperators<F, C>(field: SearchField<F, C>, text: string): readonly FieldOperator[] {
    const typed = text.trim().toLowerCase();
    return fieldOperators(field).filter(o => !typed || o.label.toLowerCase().startsWith(typed) || !!o.symbol?.startsWith(typed));
}

export interface ItemsInput<F, C> {
    config: SearchConfig<F, C>
    // fields are the fields the view offers.
    fields: readonly SearchField<F, C>[]
    filters: F
    context: C
    pending: SearchField<F, C> | null
    choosingOperator: boolean
    pendingOperator: string
    text: string
    // searchOptions are the results of the field being set's search, for the text typed.
    searchOptions: SearchOption[]
}

// buildItems lists the suggestions for what the bar shows: fields, quick filters and free-text matches before a field
// is chosen, then the field's operators, then its values.
export function buildItems<F, C>({ config, fields, filters, context, pending, choosingOperator, pendingOperator, text, searchOptions }: ItemsInput<F, C>): Item<F, C>[] {
    const typed = text.trim();
    if (!pending) {
        return beforeField(config, fields, filters, context, typed);
    }

    if (choosingOperator) {
        return matchingOperators(pending, text).map(operator => ({ kind: 'operator', field: pending, operator, checked: operator.key === pendingOperator }));
    }

    const selected = pending.selected(filters, context).map(option => option.value);
    const valueItem = (option: SearchOption): Item<F, C> => ({ kind: 'value', field: pending, option, checked: selected.includes(option.value) });
    const typedItems: Item<F, C>[] = typed && !pending.validate?.(typed, pendingOperator)
        ? [{ kind: 'freeForm', field: pending, text: typed, operator: pendingOperator, asTerm: false }]
        : [];
    switch (pending.suggestions.kind) {
        case 'list':
            return matchingOptions(pending.suggestions.options(context), text).map(valueItem);
        case 'search':
            // A search field that validates text, such as for a pasted ID, offers it as typed ahead of the results.
            return [...(pending.validate ? typedItems : []), ...searchOptions.map(valueItem)];
        default:
            return typedItems;
    }
}

function beforeField<F, C>(config: SearchConfig<F, C>, fields: readonly SearchField<F, C>[], filters: F, context: C, typed: string): Item<F, C>[] {
    const negated = typed.startsWith('-');
    const search = negated ? typed.slice(1) : typed;
    const needle = search.toLowerCase();
    // A leading - offers only the fields that can exclude, with that operator chosen.
    const operatorOf = (field: SearchField<F, C>) => negated ? negation(field)?.key ?? null : IS;
    const matchingFields: Item<F, C>[] = fields
        .filter(field => operatorOf(field) !== null && field.title.toLowerCase().includes(needle))
        .map(field => ({ kind: 'field', field, operator: negated ? operatorOf(field) : null }));
    // A quick filter is offered while it can be turned on, or to turn it off.
    const quickFilters: Item<F, C>[] = negated ? [] : (config.quickFilters ?? []).flatMap(filter => {
        const checked = filter.checked(filters, context);
        return (checked || filter.available(filters, context)) && filter.label.toLowerCase().includes(needle)
            ? [{ kind: 'quickFilter' as const, filter, checked }]
            : [];
    });

    const freeTextField = config.freeText && fields.find(field => field.key === config.freeText?.field);
    const operator = freeTextField ? operatorOf(freeTextField) : null;
    if (!freeTextField || operator === null || !needle || needle.includes(':')) {
        return [...quickFilters, ...matchingFields];
    }
    const match = config.freeText?.match;
    if (!match) {
        const term: Item<F, C>[] = freeTextField.validate?.(search, operator)
            ? []
            : [{ kind: 'freeForm', field: freeTextField, text: search, operator, asTerm: true }];
        return [...quickFilters, ...matchingFields, ...term];
    }
    if (needle.length < 2) {
        return [...quickFilters, ...matchingFields];
    }
    const matches = match.find(needle, context);
    const allMatches: Item<F, C>[] = matches.length > 1 ? [{ kind: 'allMatches', field: freeTextField, match, text: search, options: matches, operator }] : [];
    return [
        ...quickFilters,
        ...matchingFields,
        ...allMatches,
        ...matches.slice(0, MATCHES_SUGGESTED).map(option => ({ kind: 'match' as const, field: freeTextField, match, option, operator })),
    ];
}
