import { describe, expect, it } from 'vitest';
import { isUnchangedCopy, mergeVariables, selectReusableVariables, withoutCopiedVariables } from './existingConfig';
import { blankVariableRow, RunVariableRow, VariableCategory } from './runForm';

const variable = (key: string, value: string, category: VariableCategory = 'terraform', extra: Partial<RunVariableRow> = {}): RunVariableRow =>
    ({ ...blankVariableRow(), key, value, category, ...extra });

// A copied variable as selectReusableVariables returns it; its row key is generated, so any string matches.
const copied = (key: string, value: string, category: VariableCategory = 'terraform') =>
    ({ key, value, category, copied: { key, value, category }, _id: expect.any(String) });

describe('selectReusableVariables', () => {
    const runVariable = (key: string, overrides: Partial<{ value: string | null, category: string, namespacePath: string | null, sensitive: boolean }> = {}) => ({
        key,
        value: 'v',
        category: 'terraform',
        namespacePath: null,
        sensitive: false,
        ...overrides,
    });

    const current = (key: string, value: string | null, overrides: Partial<{ category: string, sensitive: boolean }> = {}) => ({
        key,
        value,
        category: 'terraform',
        sensitive: false,
        ...overrides,
    });

    const apply = { sourceIsDestroy: false };

    it('copies run-scoped variables, marking each with the value it was copied with', () => {
        const result = selectReusableVariables([runVariable('region'), runVariable('TF_LOG', { category: 'environment' })], [], apply);
        expect(result.variables).toEqual([copied('region', 'v'), copied('TF_LOG', 'v', 'environment')]);
        expect(result.variables[0]._id).not.toBe(result.variables[1]._id);
        expect(result.excludedLabels).toEqual([]);
    });

    it('skips inherited variables without listing them, since they still apply', () => {
        const result = selectReusableVariables([runVariable('region', { namespacePath: 'group/workspace' })], [], apply);
        expect(result).toEqual({ variables: [], excludedLabels: [] });
    });

    it('lists sensitive variables and variables without a value, naming the category when not terraform', () => {
        const result = selectReusableVariables(
            [runVariable('secret', { sensitive: true }), runVariable('TOKEN', { value: null, category: 'environment' })], [], apply);
        expect(result).toEqual({ variables: [], excludedLabels: ['secret', 'TOKEN (environment)'] });
    });

    // A run a user created keeps the namespace path on every inherited variable it didn't override.
    const inheritedFromGroup = runVariable('size', { namespacePath: 'group' });

    it('copies a deliberate override of a workspace or group variable', () => {
        const result = selectReusableVariables(
            [runVariable('region', { value: 'eu-west-1' }), inheritedFromGroup], [current('region', 'us-east-1')], apply);
        expect(result).toEqual({ variables: [copied('region', 'eu-west-1')], excludedLabels: [] });
    });

    it('lists a changed value from a reconcile run, which clears every namespace path', () => {
        // The API doesn't mark reconcile runs, so a run whose variables have no namespace path but match
        // current workspace or group variables is treated as one.
        const result = selectReusableVariables(
            [runVariable('ami', { value: 'ami-old' }), runVariable('only_run', { value: '42' })], [current('ami', 'ami-new')], apply);
        expect(result).toEqual({ variables: [copied('only_run', '42')], excludedLabels: ['ami'] });
    });

    it('still skips, without listing, an unchanged value from a reconcile run', () => {
        const result = selectReusableVariables([runVariable('ami', { value: 'ami-same' })], [current('ami', 'ami-same')], apply);
        expect(result).toEqual({ variables: [], excludedLabels: [] });
    });

    it('skips, without listing, a variable with the same value as the workspace or group variable', () => {
        // Reconcile and destroy runs clear the namespace path of every variable they copy.
        const result = selectReusableVariables([runVariable('region', { value: 'us-east-1' })], [current('region', 'us-east-1')], apply);
        expect(result).toEqual({ variables: [], excludedLabels: [] });
    });

    it('lists a changed value from a destroy run, which may be a stale copy', () => {
        const result = selectReusableVariables(
            [runVariable('region', { value: 'eu-west-1' })], [current('region', 'us-east-1')], { sourceIsDestroy: true });
        expect(result).toEqual({ variables: [], excludedLabels: ['region'] });
    });

    it('lists a variable whose workspace or group value is sensitive, since it cannot be compared', () => {
        const result = selectReusableVariables([runVariable('region')], [current('region', null, { sensitive: true })], apply);
        expect(result).toEqual({ variables: [], excludedLabels: ['region'] });
    });

    it('matches on category as well as key', () => {
        const result = selectReusableVariables(
            [runVariable('region', { category: 'environment' })], [current('region', 'v')], { sourceIsDestroy: true });
        expect(result.variables).toEqual([copied('region', 'v', 'environment')]);
    });
});

// A row copied from the last run as region = eu-west-1 (terraform), then given these fields.
const copiedRow = (overrides: Partial<RunVariableRow> = {}): RunVariableRow =>
    variable('region', 'eu-west-1', 'terraform', { copied: { key: 'region', value: 'eu-west-1', category: 'terraform' }, ...overrides });

describe('isUnchangedCopy', () => {
    it('is true for a copied row with the copied key, value and category', () => {
        expect(isUnchangedCopy(copiedRow())).toBe(true);
    });

    it('ignores spaces around the key, which are trimmed when the run is created', () => {
        expect(isUnchangedCopy(copiedRow({ key: ' region ' }))).toBe(true);
    });

    it('is false once the value, key or category changes', () => {
        expect(isUnchangedCopy(copiedRow({ value: 'ap-south-1' }))).toBe(false);
        expect(isUnchangedCopy(copiedRow({ key: 'zone' }))).toBe(false);
        expect(isUnchangedCopy(copiedRow({ category: 'environment' }))).toBe(false);
    });

    it('is false for a row the user added', () => {
        expect(isUnchangedCopy(variable('region', 'eu-west-1'))).toBe(false);
    });
});

describe('withoutCopiedVariables', () => {
    it('removes rows copied from the last run that were not changed', () => {
        const rows = [copiedRow(), variable('typed', 'x')];
        expect(withoutCopiedVariables(rows).map(row => row.key)).toEqual(['typed']);
    });

    it('keeps an edited copied row as the user\'s own row, without the copied tag', () => {
        const edited = copiedRow({ value: 'ap-south-1' });
        const [kept] = withoutCopiedVariables([edited]);
        expect(kept).toEqual({ key: 'region', value: 'ap-south-1', category: 'terraform', _id: edited._id });
        expect('copied' in kept).toBe(false);
    });

    it('keeps a copied row whose key or category was changed', () => {
        const renamed = copiedRow({ key: 'zone' });
        const recategorised = copiedRow({ category: 'environment' });
        expect(withoutCopiedVariables([renamed, recategorised]).map(row => `${row.category}:${row.key}`))
            .toEqual(['terraform:zone', 'environment:region']);
    });

    it('keeps rows the user added, including blank ones', () => {
        const rows = [variable('typed', 'x'), variable('', '')];
        expect(withoutCopiedVariables(rows)).toEqual(rows);
    });
});

describe('mergeVariables', () => {
    it('keeps what the user typed and adds only new prefilled variables', () => {
        const typed = variable('region', 'typed');
        const size = variable('size', 'm');
        expect(mergeVariables([typed, variable('', '')], [variable('region', 'prefilled'), size])).toEqual([typed, size]);
    });

    it('keeps the copied tag on rows that were already copied', () => {
        const row = copiedRow();
        expect(mergeVariables([row], [])).toEqual([row]);
    });
});
