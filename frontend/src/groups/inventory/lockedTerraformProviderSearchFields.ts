import { FieldOperator, SearchConfig, SearchOption, singleField } from '../../common/search/searchFields';

export type VersionOperator = 'EQUAL' | 'LESS_THAN' | 'LESS_THAN_OR_EQUAL' | 'GREATER_THAN' | 'GREATER_THAN_OR_EQUAL';

// LockedTerraformProviderFilters are the inventory's filters: a provider address and a version, each unset when null. A null
// versionOperator compares the version as equal.
export interface LockedTerraformProviderFilters {
    provider: string | null
    version: string | null
    versionOperator: Exclude<VersionOperator, 'EQUAL'> | null
}

// LockedTerraformProviderSearchContext is empty: every field is always offered.
export type LockedTerraformProviderSearchContext = Record<string, never>;

export const NO_LOCKED_TERRAFORM_PROVIDER_FILTERS: LockedTerraformProviderFilters = { provider: null, version: null, versionOperator: null };

const PROVIDER_ADDRESS = /^[^/\s]+(\/[^/\s]+){0,2}$/;
const RELEASE_VERSION = /^\d+\.\d+\.\d+$/;
// An equal version may be a prerelease, which the comparisons can't take.
const VERSION = /^\d+\.\d+\.\d+(-[0-9A-Za-z.-]+)?$/;

const VERSION_OPERATORS: readonly (FieldOperator & { key: VersionOperator })[] = [
    { key: 'EQUAL', label: 'equals', symbol: '=' },
    { key: 'LESS_THAN', label: 'less than', symbol: '<' },
    { key: 'LESS_THAN_OR_EQUAL', label: 'less than or equal to', symbol: '<=' },
    { key: 'GREATER_THAN', label: 'greater than', symbol: '>' },
    { key: 'GREATER_THAN_OR_EQUAL', label: 'greater than or equal to', symbol: '>=' },
];

const asOption = (value: string | null): SearchOption | null => value ? { value, label: value } : null;

// LOCKED_TERRAFORM_PROVIDER_SEARCH is the search bar over the inventory. A word typed without a key is the provider.
export const LOCKED_TERRAFORM_PROVIDER_SEARCH: SearchConfig<LockedTerraformProviderFilters, LockedTerraformProviderSearchContext> = {
    fields: [
        singleField<LockedTerraformProviderFilters, LockedTerraformProviderSearchContext>({
            key: 'provider',
            title: 'Provider',
            queryKey: 'provider',
            suggestions: { kind: 'freeForm', hint: 'a provider such as aws, hashicorp/aws or registry.terraform.io/hashicorp/aws' },
            validate: text => text.length <= 255 && PROVIDER_ADDRESS.test(text)
                ? undefined
                : 'Provider takes a type, namespace/type or hostname/namespace/type, such as hashicorp/aws',
            read: filters => asOption(filters.provider),
            write: (filters, option) => ({ ...filters, provider: option?.value ?? null }),
        }),
        singleField<LockedTerraformProviderFilters, LockedTerraformProviderSearchContext>({
            key: 'version',
            title: 'Version',
            queryKey: 'version',
            suggestions: { kind: 'freeForm', hint: 'a version such as 5.0.0' },
            operators: {
                options: VERSION_OPERATORS,
                get: filters => filters.versionOperator ?? 'EQUAL',
                set: (filters, operator) => ({
                    ...filters,
                    versionOperator: operator === 'EQUAL' ? null : operator as LockedTerraformProviderFilters['versionOperator'],
                }),
            },
            validate: (text, operator) => {
                if (operator === 'EQUAL') {
                    return VERSION.test(text) ? undefined : 'Version takes a version such as 5.0.0';
                }
                return RELEASE_VERSION.test(text) ? undefined : 'Version comparisons take a release version, such as 5.0.0';
            },
            read: filters => asOption(filters.version),
            write: (filters, option) => ({ ...filters, version: option?.value ?? null }),
        }),
    ],
    freeText: { field: 'provider' },
};

// Unset filters must be null, not undefined: Relay merges refetch variables, so a missing key keeps the old filter.
export function lockedTerraformProviderFilterVariables(filters: LockedTerraformProviderFilters) {
    const parts = (filters.provider ?? '').toLowerCase().split('/').filter(part => part !== '');
    const providerType = parts.pop() ?? null;
    const providerNamespace = parts.pop() ?? null;
    const providerHostname = parts.pop() ?? null;
    return {
        providerHostname,
        providerNamespace,
        providerType,
        version: filters.version,
        versionOperator: filters.version ? filters.versionOperator : null,
    };
}
