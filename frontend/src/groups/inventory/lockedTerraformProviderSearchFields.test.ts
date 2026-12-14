import { describe, expect, it } from 'vitest';
import { parseSearchQuery } from '../../common/search/searchQuery';
import { NO_LOCKED_TERRAFORM_PROVIDER_FILTERS, LOCKED_TERRAFORM_PROVIDER_SEARCH, lockedTerraformProviderFilterVariables } from './lockedTerraformProviderSearchFields';

const parse = (query: string) => parseSearchQuery(LOCKED_TERRAFORM_PROVIDER_SEARCH, query, NO_LOCKED_TERRAFORM_PROVIDER_FILTERS, {});

describe('LOCKED_TERRAFORM_PROVIDER_SEARCH', () => {
    it('reads a bare word as the provider and a symbol before the version as its operator', () => {
        expect(parse('hashicorp/aws version:>=5.0.0')).toEqual({
            filters: { provider: 'hashicorp/aws', version: '5.0.0', versionOperator: 'GREATER_THAN_OR_EQUAL' },
            errors: [],
        });
        expect(parse('version:<5.0.0').filters).toMatchObject({ version: '5.0.0', versionOperator: 'LESS_THAN' });
        expect(parse('version:<=5.0.0').filters).toMatchObject({ version: '5.0.0', versionOperator: 'LESS_THAN_OR_EQUAL' });
        expect(parse('version:1.2.3-beta1').filters).toMatchObject({ version: '1.2.3-beta1', versionOperator: null });
    });

    it('rejects comparisons with prereleases, operators without a version, and exclusions', () => {
        const parsed = parse('version:>5.0 version:<5.0.0-rc1 version:>= -aws a/b/c/d');
        expect(parsed.filters).toEqual(NO_LOCKED_TERRAFORM_PROVIDER_FILTERS);
        expect(parsed.errors).toEqual([
            'Version comparisons take a release version, such as 5.0.0',
            'Version comparisons take a release version, such as 5.0.0',
            '">=" has no value',
            "Provider can't be excluded",
            'Provider takes a type, namespace/type or hostname/namespace/type, such as hashicorp/aws',
        ]);
    });
});

describe('lockedTerraformProviderFilterVariables', () => {
    it('sends the operator only with a version', () => {
        expect(lockedTerraformProviderFilterVariables({ ...NO_LOCKED_TERRAFORM_PROVIDER_FILTERS, version: '5.0.0', versionOperator: 'LESS_THAN' })).toMatchObject({ version: '5.0.0', versionOperator: 'LESS_THAN' });
        expect(lockedTerraformProviderFilterVariables({ ...NO_LOCKED_TERRAFORM_PROVIDER_FILTERS, versionOperator: 'LESS_THAN' }).versionOperator).toBeNull();
    });

    it('sends every unset filter as null, since Relay keeps a refetch variable that is left out', () => {
        expect(lockedTerraformProviderFilterVariables(NO_LOCKED_TERRAFORM_PROVIDER_FILTERS)).toEqual({
            providerHostname: null, providerNamespace: null, providerType: null, version: null, versionOperator: null,
        });
    });

    it('reads the provider address from the right', () => {
        expect(lockedTerraformProviderFilterVariables({ ...NO_LOCKED_TERRAFORM_PROVIDER_FILTERS, provider: 'AWS' })).toMatchObject({ providerType: 'aws', providerNamespace: null });
        expect(lockedTerraformProviderFilterVariables({ ...NO_LOCKED_TERRAFORM_PROVIDER_FILTERS, provider: 'registry.terraform.io/hashicorp/aws' })).toMatchObject({
            providerHostname: 'registry.terraform.io', providerNamespace: 'hashicorp', providerType: 'aws',
        });
    });
});
