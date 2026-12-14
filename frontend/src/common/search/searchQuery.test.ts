import { describe, expect, it } from 'vitest';
import { DEFAULT_AUDIT_EVENT_FILTERS } from '../../audit/search/AuditEventFilters';
import { AUDIT_EVENT_SEARCH } from '../../audit/search/auditEventQuery';
import { NO_LOCKED_TERRAFORM_PROVIDER_FILTERS, LOCKED_TERRAFORM_PROVIDER_SEARCH } from '../../groups/inventory/lockedTerraformProviderSearchFields';
import { formatSearchQuery, parseSearchQuery } from './searchQuery';

const AUDIT_CONTEXT = { catalogActions: ['run.create', 'job.claim'] };

describe('formatSearchQuery', () => {
    it('writes what parseSearchQuery reads back, with operator symbols and a leading - for exclusions', () => {
        const providers = parseSearchQuery(LOCKED_TERRAFORM_PROVIDER_SEARCH, 'hashicorp/aws version:<6.0.0', NO_LOCKED_TERRAFORM_PROVIDER_FILTERS, {});
        const text = formatSearchQuery(LOCKED_TERRAFORM_PROVIDER_SEARCH, providers.filters, {});
        expect(text).toBe('provider:hashicorp/aws version:<6.0.0');
        expect(parseSearchQuery(LOCKED_TERRAFORM_PROVIDER_SEARCH, text, NO_LOCKED_TERRAFORM_PROVIDER_FILTERS, {})).toEqual(providers);

        const audit = parseSearchQuery(AUDIT_EVENT_SEARCH, '-type:job result:denied result:failure', DEFAULT_AUDIT_EVENT_FILTERS, AUDIT_CONTEXT);
        const auditText = formatSearchQuery(AUDIT_EVENT_SEARCH, audit.filters, AUDIT_CONTEXT);
        expect(auditText).toBe('result:denied result:failure -type:job');
        expect(parseSearchQuery(AUDIT_EVENT_SEARCH, auditText, DEFAULT_AUDIT_EVENT_FILTERS, AUDIT_CONTEXT)).toEqual(audit);
    });

    it('leaves out the default operator and empty filters', () => {
        expect(formatSearchQuery(LOCKED_TERRAFORM_PROVIDER_SEARCH, { ...NO_LOCKED_TERRAFORM_PROVIDER_FILTERS, version: '5.0.0' }, {})).toBe('version:5.0.0');
        expect(formatSearchQuery(LOCKED_TERRAFORM_PROVIDER_SEARCH, NO_LOCKED_TERRAFORM_PROVIDER_FILTERS, {})).toBe('');
    });
});
