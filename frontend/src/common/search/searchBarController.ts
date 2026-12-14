import { Item, matchingOperators } from './searchBarItems';
import { SearchBarAction, SearchBarState } from './searchBarState';
import {
    applyTerm, fieldOperators, freeFormText, negation, SearchConfig, SearchField, SearchOption, selectedOperator, setOperator,
    typedOperator,
} from './searchFields';
import { parseSearchQuery } from './searchQuery';

// BarView is what the bar's handlers read: its config, the filters and what the bar shows.
export interface BarView<F, C> {
    config: SearchConfig<F, C>
    // fields are the fields the view offers.
    fields: readonly SearchField<F, C>[]
    filters: F
    context: C
    state: SearchBarState
    pending: SearchField<F, C> | null
    pendingOperator: string
    items: Item<F, C>[]
    // active is the highlighted item's index.
    active: number
}

// Outcome is what a handler does: the filters to report, if they changed, and an action for the bar's own state.
export interface Outcome<F> {
    filters?: F
    action?: SearchBarAction
}

export interface ChipState<F, C> {
    field: SearchField<F, C>
    selected: SearchOption[]
    operator: string
}

// chipsOf are the chips for the fields with values, in the fields' order.
export function chipsOf<F, C>(fields: readonly SearchField<F, C>[], filters: F, context: C): ChipState<F, C>[] {
    return fields
        .map(field => ({ field, selected: field.selected(filters, context), operator: selectedOperator(filters, field) }))
        .filter(chip => chip.selected.length > 0);
}

// pendingOperatorOf is the operator for the field being set: its chip's, or the bar's until it has a value.
export function pendingOperatorOf<F, C>(pending: SearchField<F, C> | null, state: SearchBarState, filters: F, context: C): string {
    return pending && pending.selected(filters, context).length > 0 ? selectedOperator(filters, pending) : state.pendingOperator;
}

export const operatorIndex = <F, C>(field: SearchField<F, C>, operator: string) =>
    Math.max(fieldOperators(field).findIndex(o => o.key === operator), 0);

// startField sets a field: from its operator where it has several, unless only its values are being edited. A
// free-form value, such as a version, is edited as text rather than typed again.
export function startField<F, C>(view: BarView<F, C>, field: SearchField<F, C>, fromValues = false): Outcome<F> {
    const operator = selectedOperator(view.filters, field);
    return {
        action: {
            type: 'startField',
            key: field.key,
            operator,
            operatorIndex: operatorIndex(field, operator),
            chooseOperator: fieldOperators(field).length > 1 && !fromValues,
            text: fromValues ? freeFormText(field, view.filters, view.context) : '',
        },
    };
}

// chooseOperator sets the operator of the field being set, which changes its chip's straight away. A field whose
// values the operator takes is done; a value it can't take, such as a prerelease for "less than", is dropped and left
// in the input to fix, and a field without values goes on to them.
export function chooseOperator<F, C>(view: BarView<F, C>, operator: string, typed = ''): Outcome<F> {
    const { pending, filters, context } = view;
    if (!pending) {
        return { action: { type: 'chooseOperator', operator, text: typed } };
    }
    const current = freeFormText(pending, filters, context);
    if (current && pending.validate?.(current, operator)) {
        return { filters: pending.clear(filters), action: { type: 'chooseOperator', operator, text: typed || current } };
    }
    const next = setOperator(filters, pending, operator, context);
    const done = !typed && pending.selected(filters, context).length > 0;
    return { filters: next, action: done ? { type: 'applied' } : { type: 'chooseOperator', operator, text: typed } };
}

// typeText reads typed text. While the operator is being chosen, text an operator starts with narrows them, and
// anything else is the value, taking the operator its symbol names or else the highlighted one.
export function typeText<F, C>(view: BarView<F, C>, typed: string): Outcome<F> {
    const { pending, state, items, active, pendingOperator } = view;
    if (!pending || !state.choosingOperator) {
        return { action: { type: 'type', text: typed } };
    }
    const negates = negation(pending);
    if ((typed === '-' || typed === '!') && negates) {
        return chooseOperator(view, negates.key);
    }
    if (matchingOperators(pending, typed).length > 0) {
        return { action: { type: 'type', text: typed } };
    }
    const parsed = typedOperator(pending, typed);
    const highlighted = items[active]?.kind === 'operator' ? items[active].operator.key : pendingOperator;
    return chooseOperator(view, parsed.symbol ? parsed.operator : highlighted, parsed.text);
}

// removeLastValue removes a field's last value, and its filter with it.
export function removeLastValue<F, C>(view: BarView<F, C>, field: SearchField<F, C>): F {
    const selected = field.selected(view.filters, view.context);
    return selected.length > 1 ? field.remove(view.filters, selected[selected.length - 1]) : field.clear(view.filters);
}

// backspace is Backspace in an empty input: it removes the field being set's values one at a time, then steps back
// to its operator and out of it; with no field being set, it removes the last chip's values.
export function backspace<F, C>(view: BarView<F, C>): Outcome<F> {
    const { pending, state, filters, context, pendingOperator } = view;
    if (pending && !state.choosingOperator) {
        if (pending.selected(filters, context).length > 0) {
            return { filters: removeLastValue(view, pending) };
        }
        if (fieldOperators(pending).length > 1) {
            return { action: { type: 'backToOperator', operatorIndex: operatorIndex(pending, pendingOperator) } };
        }
    }
    if (pending) {
        return { action: { type: 'finishField' } };
    }
    const chips = chipsOf(view.fields, filters, context);
    return chips.length > 0 ? { filters: removeLastValue(view, chips[chips.length - 1].field) } : {};
}

// addMatches applies free-text matches picked from the suggestions as typed terms are.
function addMatches<F, C>(view: BarView<F, C>, field: SearchField<F, C>, options: SearchOption[], operator: string): Outcome<F> {
    const errors: string[] = [];
    const next = options.reduce((filters, option) => {
        const applied = applyTerm(filters, field, option, operator, view.context);
        if ('error' in applied) {
            errors.push(applied.error);
            return filters;
        }
        return applied.filters;
    }, view.filters);
    return { filters: next, action: errors.length > 0 ? { type: 'submitted', errors } : { type: 'clearText' } };
}

// activate applies a suggestion.
export function activate<F, C>(view: BarView<F, C>, item: Item<F, C>): Outcome<F> {
    const { filters, context, pendingOperator } = view;
    switch (item.kind) {
        case 'field':
            if (item.operator) {
                // Typed with a leading -, so the operator is already chosen.
                return {
                    filters: setOperator(filters, item.field, item.operator, context),
                    action: { type: 'startField', key: item.field.key, operator: item.operator, operatorIndex: operatorIndex(item.field, item.operator), chooseOperator: false },
                };
            }
            return startField(view, item.field);
        case 'operator':
            return chooseOperator(view, item.operator.key);
        case 'quickFilter':
            return { filters: item.filter.set(filters, !item.checked, context), action: { type: 'clearText' } };
        case 'match':
            return addMatches(view, item.field, [item.option], item.operator);
        case 'allMatches':
            return addMatches(view, item.field, item.options, item.operator);
        case 'freeForm':
            // Free-form fields take one value, so the menu closes once it's set, whether or not the field was chosen first.
            return {
                filters: setOperator(item.field.add(filters, { value: item.text, label: item.text }), item.field, item.operator, context),
                action: { type: 'applied' },
            };
        case 'value': {
            const next = item.checked && item.field.multiple ? item.field.remove(filters, item.option) : item.field.add(filters, item.option);
            // A field with several values stays open for the next; one with a single value closes the menu.
            return { filters: setOperator(next, item.field, pendingOperator, context), action: { type: item.field.multiple ? 'clearText' : 'applied' } };
        }
    }
}

// submitText applies typed text as a query: key:value terms, or free-text words.
export function submitText<F, C>(view: BarView<F, C>): Outcome<F> {
    const parsed = parseSearchQuery(view.config, view.state.text, view.filters, view.context);
    return { filters: parsed.filters, action: { type: 'submitted', errors: parsed.errors } };
}

// enter is Enter: typed key:value text is applied as a query, else the highlighted suggestion, else free text.
export function enter<F, C>(view: BarView<F, C>): Outcome<F> {
    const { pending, state, items, active } = view;
    if (!pending && state.text.includes(':')) {
        return submitText(view);
    }
    if (state.open && items[active]) {
        return activate(view, items[active]);
    }
    return !pending && state.text.trim() ? submitText(view) : {};
}

export function clearField<F, C>(view: BarView<F, C>, field: SearchField<F, C>): Outcome<F> {
    return { filters: field.clear(view.filters), action: { type: 'fieldCleared', key: field.key } };
}

export function clearAll<F, C>(view: BarView<F, C>): Outcome<F> {
    return { filters: view.fields.reduce((filters, field) => field.clear(filters), view.filters), action: { type: 'allCleared' } };
}
