import { render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { useState } from 'react';
import { describe, expect, it } from 'vitest';
import { NO_LOCKED_TERRAFORM_PROVIDER_FILTERS, LOCKED_TERRAFORM_PROVIDER_SEARCH, LockedTerraformProviderFilters } from '../../groups/inventory/lockedTerraformProviderSearchFields';
import FilterableSearchBar from './FilterableSearchBar';

const CONTEXT = {};

function setup(initial: LockedTerraformProviderFilters = NO_LOCKED_TERRAFORM_PROVIDER_FILTERS) {
    let filters = initial;
    function Harness() {
        const [value, setValue] = useState(initial);
        return <FilterableSearchBar config={LOCKED_TERRAFORM_PROVIDER_SEARCH} value={value} context={CONTEXT} placeholder="Filter" aria-label="Filter" hintText="" onChange={next => {
            filters = next;
            setValue(next);
        }} />;
    }
    render(<Harness />);
    return { input: screen.getByRole('combobox'), filters: () => filters };
}

describe('FilterableSearchBar', () => {
    it('removes the last filter on Backspace in an empty input', async () => {
        const { input, filters } = setup({ provider: 'hashicorp/aws', version: '5.0.0', versionOperator: null });
        await userEvent.click(input);
        await userEvent.keyboard('{Backspace}');
        expect(filters()).toEqual({ provider: 'hashicorp/aws', version: null, versionOperator: null });
        await userEvent.keyboard('{Backspace}');
        expect(filters()).toEqual(NO_LOCKED_TERRAFORM_PROVIDER_FILTERS);
    });

    it('closes the suggestions once a provider typed without a field is applied', async () => {
        const { input, filters } = setup();
        await userEvent.type(input, 'aws');
        await userEvent.keyboard('{Enter}');
        expect(filters().provider).toBe('aws');
        expect(input.getAttribute('aria-expanded')).toBe('false');
        expect(input).toHaveProperty('value', '');
    });

    it('takes a version operator from its symbol typed in the operator step', async () => {
        const { input, filters } = setup();
        await userEvent.type(input, 'vers');
        await userEvent.keyboard('{Enter}');
        expect(screen.getByRole('option', { name: /greater than or equal to/ })).toBeTruthy();
        await userEvent.keyboard('>=5.0.0{Enter}');
        expect(filters()).toEqual({ provider: null, version: '5.0.0', versionOperator: 'GREATER_THAN_OR_EQUAL' });
        expect(screen.getByRole('button', { name: 'Change operator greater than or equal to' })).toBeTruthy();
    });

    it('edits a version as text, and drops one the new operator cannot take', async () => {
        const { input, filters } = setup({ provider: null, version: '5.0.0-beta1', versionOperator: null });
        await userEvent.click(screen.getByRole('button', { name: 'Edit values 5.0.0-beta1' }));
        expect(input).toHaveProperty('value', '5.0.0-beta1');

        await userEvent.click(screen.getByRole('button', { name: 'Change operator equals' }));
        await userEvent.click(screen.getByRole('option', { name: /^less than\s*<$/ }));
        expect(filters().version).toBeNull();
        expect(input).toHaveProperty('value', '5.0.0-beta1');
        expect(screen.getByText('Version comparisons take a release version, such as 5.0.0')).toBeTruthy();
    });
});
