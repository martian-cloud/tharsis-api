// SearchOption is one value a search field can take.
export interface SearchOption {
    value: string
    label: string
    // description is shown beside the label in the suggestions, such as an actor's type.
    description?: string
}

// Subscribable is the part of an observable the bar uses, such as a Relay Observable. Unsubscribing should cancel the
// request.
export interface Subscribable<T> {
    subscribe: (observer: { next: (value: T) => void, error: (error: Error) => void }) => { unsubscribe: () => void }
}

// FieldSearch finds a field's values as text is typed, such as users by name. run reaches the API through what the
// context holds, so the bar doesn't depend on one.
export interface FieldSearch<C> {
    run: (text: string, context: C) => Subscribable<SearchOption[]>
    // searchesEmpty lists the first values as soon as the field is chosen, before anything is typed.
    searchesEmpty?: boolean
    // prompt is shown before anything is typed, for a search that needs text.
    prompt?: string
    noMatches: string
}

// FieldOperator is one way a field's values can compare, such as "is not" or "less than".
export interface FieldOperator {
    key: string
    label: string
    // severalLabel replaces the label for several values, as "is one of".
    severalLabel?: string
    // symbol typed before a value chooses the operator, as in version:>=5.0.0.
    symbol?: string
    // excludes marks the operator that leaves the values out; a leading - chooses it, as in -type:job.
    excludes?: boolean
}

// FieldOperators are the operators a field can choose from, the first being the default, and where the filters hold
// the one chosen. A field holds one only while it has values; the field builders reset it when the last value goes.
export interface FieldOperators<F> {
    options: readonly FieldOperator[]
    get: (filters: F) => string
    set: (filters: F, operator: string) => F
}

// Suggestions are where a field's values come from: a fixed or catalog list, a search, or the text as typed for
// values no list can offer.
export type Suggestions<C> =
    // monospaceDescriptions shows the options' descriptions as code, such as action names.
    | { kind: 'list', options: (context: C) => SearchOption[], monospaceDescriptions?: boolean }
    // noMatchReason explains text the search can't match, which isn't sent, rather than saying nothing matched.
    | { kind: 'search', search: FieldSearch<C>, noMatchReason?: (text: string) => string | undefined }
    // hint describes the text the field takes.
    | { kind: 'freeForm', hint: string };

// SearchField is a filter the search bar can set: how to read its values from the filters F, how to change them,
// and where its suggestions come from. C is what the view tells the fields, such as which values it offers. Build
// fields with listField or singleField, which keep the operator and values in step.
export interface SearchField<F, C> {
    key: string
    title: string
    // queryKey is the key that sets the field in typed text, as in result:denied.
    queryKey: string
    // multiple fields take several values, which are ORed; the others take one.
    multiple: boolean
    // operators the field can choose from; unset offers "is" alone.
    operators?: FieldOperators<F>
    suggestions: Suggestions<C>
    // validate says why typed text can't be the field's value with the operator, or is undefined when it can. A
    // search field with it also takes valid text as typed, such as a pasted ID.
    validate?: (text: string, operator: string) => string | undefined
    // available says whether the view offers the field; it is offered everywhere when unset.
    available?: (context: C) => boolean
    selected: (filters: F, context: C) => SearchOption[]
    add: (filters: F, option: SearchOption) => F
    remove: (filters: F, option: SearchOption) => F
    clear: (filters: F) => F
}

// FreeText is what words typed without a key set: the field's options they match, such as the actions whose names
// contain them, or else the field's value as typed.
export interface FreeText<C> {
    field: string
    match?: {
        find: (text: string, context: C) => SearchOption[]
        // one and many name the options matched, in the suggestions and errors.
        one: string
        many: string
    }
}

// QuickFilter is a filter offered in one click above the fields, such as hiding common events.
export interface QuickFilter<F, C> {
    key: string
    label: string
    checked: (filters: F, context: C) => boolean
    // available says whether it can be turned on; it is offered while on, to turn it off.
    available: (filters: F, context: C) => boolean
    set: (filters: F, checked: boolean, context: C) => F
}

export interface SearchConfig<F, C> {
    // fields are every field the bar can set, in the order their chips show. A field's availability may depend
    // only on the fields before it.
    fields: readonly SearchField<F, C>[]
    freeText?: FreeText<C>
    quickFilters?: readonly QuickFilter<F, C>[]
}

export const IS = 'is';
export const IS_NOT = 'is_not';

const IS_OPERATOR: FieldOperator = { key: IS, label: 'is', severalLabel: 'is one of' };
const IS_ONLY: readonly FieldOperator[] = [IS_OPERATOR];
const EXCLUSION_OPERATORS: readonly FieldOperator[] = [
    IS_OPERATOR,
    { key: IS_NOT, label: 'is not', severalLabel: 'is not one of', excludes: true },
];

// exclusionOperators offer "is" and "is not" for a field, held in the filters as the keys of the fields that exclude.
export function exclusionOperators<F>(key: string, keys: (filters: F) => readonly string[], withKeys: (filters: F, keys: string[]) => F): FieldOperators<F> {
    return {
        options: EXCLUSION_OPERATORS,
        get: filters => keys(filters).includes(key) ? IS_NOT : IS,
        set: (filters, operator) => {
            const current = keys(filters);
            if (current.includes(key) === (operator === IS_NOT)) {
                return filters;
            }
            const others = current.filter(k => k !== key);
            return withKeys(filters, operator === IS_NOT ? [...others, key] : others);
        },
    };
}

// FieldInfo is what the field builders take besides how a field reads and writes its values.
type FieldInfo<F, C> = Pick<SearchField<F, C>, 'key' | 'title' | 'queryKey' | 'suggestions' | 'operators' | 'validate' | 'available'>;

// resetOperator puts an emptied field back on its default operator, so its next value starts from it.
function resetOperator<F>(operators: FieldOperators<F> | undefined, filters: F, empty: boolean): F {
    const fallback = operators?.options[0]?.key;
    return empty && operators && fallback && operators.get(filters) !== fallback ? operators.set(filters, fallback) : filters;
}

// listField is a field over a list of values, which are ORed. A value without an option in the list is labelled by
// unknownLabel.
export function listField<F, C>({ values, setValues, unknownLabel = value => value, ...info }: FieldInfo<F, C> & {
    values: (filters: F) => readonly string[]
    setValues: (filters: F, values: string[]) => F
    unknownLabel?: (value: string) => string
}): SearchField<F, C> {
    const label = (value: string, context: C) =>
        (info.suggestions.kind === 'list' ? info.suggestions.options(context).find(option => option.value === value)?.label : undefined)
        ?? unknownLabel(value);
    const set = (filters: F, next: string[]) => resetOperator(info.operators, setValues(filters, next), next.length === 0);
    return {
        ...info,
        multiple: true,
        selected: (filters, context) => values(filters).map(value => ({ value, label: label(value, context) })),
        add: (filters, option) => values(filters).includes(option.value) ? filters : set(filters, [...values(filters), option.value]),
        remove: (filters, option) => set(filters, values(filters).filter(value => value !== option.value)),
        clear: filters => set(filters, []),
    };
}

// singleField is a field that holds at most one value, read and written as an option.
export function singleField<F, C>({ read, write, ...info }: FieldInfo<F, C> & {
    read: (filters: F) => SearchOption | null
    write: (filters: F, option: SearchOption | null) => F
}): SearchField<F, C> {
    const set = (filters: F, option: SearchOption | null) => resetOperator(info.operators, write(filters, option), !option);
    return {
        ...info,
        multiple: false,
        selected: filters => {
            const option = read(filters);
            return option ? [option] : [];
        },
        add: set,
        remove: filters => set(filters, null),
        clear: filters => set(filters, null),
    };
}

export function availableFields<F, C>(fields: readonly SearchField<F, C>[], context: C): SearchField<F, C>[] {
    return fields.filter(field => field.available?.(context) ?? true);
}

// fieldByQueryKey finds a field by the key typed for it, whether or not the view offers it.
export function fieldByQueryKey<F, C>(fields: readonly SearchField<F, C>[], queryKey: string): SearchField<F, C> | undefined {
    return fields.find(field => field.queryKey === queryKey);
}

export function fieldOperators<F, C>(field: SearchField<F, C>): readonly FieldOperator[] {
    return field.operators?.options ?? IS_ONLY;
}

export function defaultOperator<F, C>(field: SearchField<F, C>): string {
    return fieldOperators(field)[0].key;
}

export function findOperator<F, C>(field: SearchField<F, C>, key: string): FieldOperator | undefined {
    return fieldOperators(field).find(o => o.key === key);
}

// negation is the field's operator that leaves its values out, if it has one.
export function negation<F, C>(field: SearchField<F, C>): FieldOperator | undefined {
    return fieldOperators(field).find(o => o.excludes);
}

// selectedOperator is the operator the filters hold for a field.
export function selectedOperator<F, C>(filters: F, field: SearchField<F, C>): string {
    return field.operators?.get(filters) ?? IS;
}

export function excludes<F, C>(field: SearchField<F, C>, operator: string): boolean {
    return !!findOperator(field, operator)?.excludes;
}

// setOperator sets a field's operator. Only a field with values holds one; the others take it with their value.
export function setOperator<F, C>(filters: F, field: SearchField<F, C>, operator: string, context: C): F {
    return field.operators && field.selected(filters, context).length > 0 ? field.operators.set(filters, operator) : filters;
}

// operatorLabel is what an operator says in a chip or heading, as "is one of" for several values.
export function operatorLabel<F, C>(field: SearchField<F, C>, operator: string, several: boolean): string {
    const found = findOperator(field, operator);
    return (several && found?.severalLabel) || found?.label || operator;
}

// typedOperator reads an operator's symbol from the start of typed text, as ">=" in ">=5.0.0". symbol is false when
// the text has none, and the operator is then the default.
export function typedOperator<F, C>(field: SearchField<F, C>, text: string): { operator: string, text: string, symbol: boolean } {
    // The longest symbol wins, so ">=" isn't read as ">".
    const match = fieldOperators(field)
        .filter(o => o.symbol && text.startsWith(o.symbol))
        .sort((a, b) => (b.symbol?.length ?? 0) - (a.symbol?.length ?? 0))[0];
    return match
        ? { operator: match.key, text: text.slice(match.symbol?.length ?? 0).trimStart(), symbol: true }
        : { operator: defaultOperator(field), text, symbol: false };
}

// chipText is what a field's chip says: its title, the operator, and its values, as "Result is one of failure,
// denied".
export function chipText<F, C>(field: SearchField<F, C>, selected: SearchOption[], operator: string): { title: string, operator: string, values: string } {
    return {
        title: field.title,
        operator: operatorLabel(field, operator, selected.length > 1),
        values: selected.map(option => option.label).join(', '),
    };
}

// freeFormText is a free-form field's value as text, to edit, or empty for other fields.
export function freeFormText<F, C>(field: SearchField<F, C>, filters: F, context: C): string {
    return field.suggestions.kind === 'freeForm' ? field.selected(filters, context)[0]?.label ?? '' : '';
}

// applyTerm sets one of a field's values with an operator. A field holds its values one way, which loses nothing:
// excluding a value the field includes removes it, and including one while the field excludes others replaces them,
// as the results matched are the same. A different comparison replaces the value.
export function applyTerm<F, C>(
    filters: F,
    field: SearchField<F, C>,
    option: SearchOption,
    operator: string,
    context: C,
): { filters: F } | { error: string } {
    const wanted = findOperator(field, operator);
    if (!wanted) {
        return { error: operator === IS_NOT ? `${field.title} can't be excluded` : `${field.title} can't be compared that way` };
    }
    const selected = field.selected(filters, context);
    const current = selectedOperator(filters, field);
    if (selected.length === 0 || current === operator) {
        return { filters: setOperator(field.add(filters, option), field, operator, context) };
    }
    if (!wanted.excludes && !excludes(field, current)) {
        return { filters: setOperator(field.add(field.clear(filters), option), field, operator, context) };
    }

    const holds = selected.some(s => s.value === option.value);
    if (wanted.excludes) {
        if (!holds) {
            // The field matches other values only, so this one is already left out.
            return { filters };
        }
        return selected.length > 1
            ? { filters: field.remove(filters, option) }
            : { error: `${field.title} is only ${option.label}, so excluding it leaves nothing` };
    }
    return holds
        ? { error: `${field.title} already excludes ${option.label}` }
        : { filters: setOperator(field.add(field.clear(filters), option), field, operator, context) };
}

// matchingOptions filters a field's options by the text typed, matching anywhere in the label or value.
export function matchingOptions(options: SearchOption[], text: string, limit = 50): SearchOption[] {
    const needle = text.trim().toLowerCase();
    return (needle ? options.filter(option => option.label.toLowerCase().includes(needle) || option.value.toLowerCase().includes(needle)) : options)
        .slice(0, limit);
}

// searchConfigErrors are mistakes in a config that would leave fields unreachable or unreadable, such as two fields
// with one query key.
export function searchConfigErrors<F, C>(config: SearchConfig<F, C>): string[] {
    const errors: string[] = [];
    const seen = (values: string[], what: string) => values
        .filter((value, index) => values.indexOf(value) !== index)
        .forEach(value => errors.push(`Two fields have the ${what} "${value}"`));
    seen(config.fields.map(field => field.key), 'key');
    seen(config.fields.map(field => field.queryKey), 'query key');

    if (config.freeText && !config.fields.some(field => field.key === config.freeText?.field)) {
        errors.push(`The free-text field "${config.freeText.field}" isn't one of the fields`);
    }
    for (const field of config.fields) {
        const operators = fieldOperators(field);
        if (operators.length === 0) {
            errors.push(`${field.title} has no operators`);
        }
        // Typed text names an operator by its symbol, or by a leading - for the negation.
        operators.slice(1).filter(o => !o.symbol && !o.excludes)
            .forEach(o => errors.push(`${field.title}'s operator "${o.label}" has no symbol to type it with`));
    }
    return errors;
}
