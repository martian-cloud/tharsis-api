import { describe, expect, it } from 'vitest';
import { AuditEventFilterState, DEFAULT_AUDIT_EVENT_FILTERS } from '../../audit/search/AuditEventFilters';
import { AUDIT_EVENT_SEARCH } from '../../audit/search/auditEventQuery';
import { NO_LOCKED_TERRAFORM_PROVIDER_FILTERS, LOCKED_TERRAFORM_PROVIDER_SEARCH, LockedTerraformProviderFilters } from '../../groups/inventory/lockedTerraformProviderSearchFields';
import { activate, backspace, BarView, pendingOperatorOf, typeText } from './searchBarController';
import { buildItems } from './searchBarItems';
import { INITIAL_SEARCH_BAR_STATE, SearchBarState } from './searchBarState';
import { availableFields, SearchConfig } from './searchFields';

const AUDIT_CONTEXT = { catalogActions: ['run.create', 'job.claim'] };

function viewOf<F, C>(config: SearchConfig<F, C>, filters: F, context: C, state: Partial<SearchBarState> = {}): BarView<F, C> {
    const full = { ...INITIAL_SEARCH_BAR_STATE, open: true, ...state };
    const fields = availableFields(config.fields, context);
    const pending = fields.find(field => field.key === full.pendingKey) ?? null;
    const pendingOperator = pendingOperatorOf(pending, full, filters, context);
    const items = buildItems({
        config, fields, filters, context, pending, choosingOperator: full.choosingOperator, pendingOperator, text: full.text, searchOptions: [],
    });
    return { config, fields, filters, context, state: full, pending, pendingOperator, items, active: Math.min(full.highlight, Math.max(items.length - 1, 0)) };
}

const providers = (filters: LockedTerraformProviderFilters, state: Partial<SearchBarState> = {}) => viewOf(LOCKED_TERRAFORM_PROVIDER_SEARCH, filters, {}, state);
const audit = (filters: AuditEventFilterState, state: Partial<SearchBarState> = {}) => viewOf(AUDIT_EVENT_SEARCH, filters, AUDIT_CONTEXT, state);

describe('backspace', () => {
    it('removes the last chip\'s values one at a time with no field being set', () => {
        const filters = { ...DEFAULT_AUDIT_EVENT_FILTERS, results: ['DENIED', 'FAILURE'] as AuditEventFilterState['results'], excluded: ['result' as const] };
        const once = backspace(audit(filters)).filters!;
        expect(once).toMatchObject({ results: ['DENIED'], excluded: ['result'] });
        // The last value takes the exclusion with it.
        expect(backspace(audit(once)).filters).toEqual(DEFAULT_AUDIT_EVENT_FILTERS);
        expect(backspace(audit(DEFAULT_AUDIT_EVENT_FILTERS))).toEqual({});
    });

    it('steps from the field being set\'s values to its operator, then out of it', () => {
        const values = { pendingKey: 'version', pendingOperator: 'LESS_THAN' };
        expect(backspace(providers({ ...NO_LOCKED_TERRAFORM_PROVIDER_FILTERS, version: '5.0.0', versionOperator: 'LESS_THAN' }, values)).filters).toEqual(NO_LOCKED_TERRAFORM_PROVIDER_FILTERS);
        expect(backspace(providers(NO_LOCKED_TERRAFORM_PROVIDER_FILTERS, values)).action).toEqual({ type: 'backToOperator', operatorIndex: 1 });
        expect(backspace(providers(NO_LOCKED_TERRAFORM_PROVIDER_FILTERS, { ...values, choosingOperator: true })).action).toEqual({ type: 'finishField' });
        // A field with one operator has no operator step.
        expect(backspace(providers(NO_LOCKED_TERRAFORM_PROVIDER_FILTERS, { pendingKey: 'provider', pendingOperator: 'is' })).action).toEqual({ type: 'finishField' });
    });
});

describe('typeText', () => {
    const choosing = { pendingKey: 'version', pendingOperator: 'EQUAL', choosingOperator: true };

    it('narrows the operators by what they start with, and takes a value with its symbol', () => {
        expect(typeText(providers(NO_LOCKED_TERRAFORM_PROVIDER_FILTERS, choosing), '>').action).toEqual({ type: 'type', text: '>' });
        expect(typeText(providers(NO_LOCKED_TERRAFORM_PROVIDER_FILTERS, choosing), '>=5.0.0').action)
            .toEqual({ type: 'chooseOperator', operator: 'GREATER_THAN_OR_EQUAL', text: '5.0.0' });
    });

    it('takes text no operator starts with as the value, with the highlighted operator', () => {
        expect(typeText(providers(NO_LOCKED_TERRAFORM_PROVIDER_FILTERS, { ...choosing, highlight: 1 }), '5').action)
            .toEqual({ type: 'chooseOperator', operator: 'LESS_THAN', text: '5' });
    });

    it('chooses "is not" for a - typed on an excludable field', () => {
        const view = audit(DEFAULT_AUDIT_EVENT_FILTERS, { pendingKey: 'result', pendingOperator: 'is', choosingOperator: true });
        expect(typeText(view, '-').action).toEqual({ type: 'chooseOperator', operator: 'is_not', text: '' });
    });

    it('drops a value the new operator cannot take, and leaves it to fix', () => {
        const filters = { ...NO_LOCKED_TERRAFORM_PROVIDER_FILTERS, version: '5.0.0-beta1' };
        const outcome = typeText(providers(filters, choosing), '<5');
        expect(outcome.filters).toEqual(NO_LOCKED_TERRAFORM_PROVIDER_FILTERS);
        expect(outcome.action).toEqual({ type: 'chooseOperator', operator: 'LESS_THAN', text: '5' });
    });
});

describe('chooseOperator', () => {
    it('finishes a field whose value the new operator takes', () => {
        const view = providers({ ...NO_LOCKED_TERRAFORM_PROVIDER_FILTERS, version: '3.0.0', versionOperator: 'GREATER_THAN_OR_EQUAL' }, { pendingKey: 'version', choosingOperator: true });
        const lessThan = view.items.find(item => item.kind === 'operator' && item.operator.key === 'LESS_THAN')!;
        expect(activate(view, lessThan)).toEqual({ filters: { ...NO_LOCKED_TERRAFORM_PROVIDER_FILTERS, version: '3.0.0', versionOperator: 'LESS_THAN' }, action: { type: 'applied' } });
    });
});

describe('activate', () => {
    it('applies a value with the field being set\'s operator, keeping a multiple field open', () => {
        const view = audit(DEFAULT_AUDIT_EVENT_FILTERS, { pendingKey: 'result', pendingOperator: 'is_not' });
        const denied = view.items.find(item => item.kind === 'value' && item.option.value === 'DENIED')!;
        const outcome = activate(view, denied);
        expect(outcome.filters).toMatchObject({ results: ['DENIED'], excluded: ['result'] });
        expect(outcome.action).toEqual({ type: 'clearText' });
    });

    it('starts a field typed with a leading - on its negation', () => {
        const view = audit(DEFAULT_AUDIT_EVENT_FILTERS, { text: '-resu' });
        expect(view.items.map(item => item.kind === 'field' && item.field.key)).toEqual(['result']);
        expect(activate(view, view.items[0]).action).toMatchObject({ type: 'startField', key: 'result', operator: 'is_not', chooseOperator: false });
    });
});
