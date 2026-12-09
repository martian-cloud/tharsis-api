import { describe, expect, it } from 'vitest';
import {
    blankAnnotationRow,
    blankVariableRow,
    buildCommonRunInput,
    canCreateRun,
    DEFAULT_CONFIG_VERSION_OPTIONS,
    DEFAULT_MODULE_OPTIONS,
    DEFAULT_RUN_FORM_DATA,
    CommonRunOptions,
    DEFAULT_COMMON_RUN_OPTIONS,
    hasErrors,
    isExactModuleVersion,
    MAX_ANNOTATIONS,
    MAX_ANNOTATIONS_SIZE,
    resolvedSource,
    RunFormData,
    updateConfigVersionOptions,
    updateModuleOptions,
    splitTargetAddresses,
    targetAddressesError,
    rowError,
    RunAnnotationRow,
    RunVariableRow,
    TargetAddressRow,
    targetAddressRow,
    validateAnnotationLimits,
    validateAnnotations,
    validateCommonRunOptions,
    validateTargetAddresses,
    validateVariables,
    variableKeyError,
    VariableCategory,
    withExistingConfig,
    withRefreshOnly,
    withRunType,
    withSource,
} from './runForm';

const options = (overrides: Partial<CommonRunOptions> = {}): CommonRunOptions => ({ ...DEFAULT_COMMON_RUN_OPTIONS, ...overrides });

const variable = (key: string, value: string, category: VariableCategory = 'terraform', extra: Partial<RunVariableRow> = {}): RunVariableRow =>
    ({ ...blankVariableRow(), key, value, category, ...extra });

const annotation = (key: string, value: string, link = ''): RunAnnotationRow => ({ ...blankAnnotationRow(), key, value, link });

const targets = (...addresses: string[]): TargetAddressRow[] => addresses.map(address => targetAddressRow(address));

describe('withRunType', () => {
    it('turns Auto Apply off for a plan', () => {
        expect(withRunType(options({ autoApply: true }), 'plan')).toMatchObject({ runType: 'plan', autoApply: false });
    });

    it('turns Refresh Only off for a destroy', () => {
        expect(withRunType(options({ refreshOnly: true }), 'destroy')).toMatchObject({ runType: 'destroy', refreshOnly: false });
    });

    it('keeps Auto Apply and Refresh Only for an apply', () => {
        expect(withRunType(options({ autoApply: true, refreshOnly: true }), 'apply'))
            .toMatchObject({ runType: 'apply', autoApply: true, refreshOnly: true });
    });

    it('keeps Auto Apply for a destroy', () => {
        expect(withRunType(options({ autoApply: true }), 'destroy')).toMatchObject({ autoApply: true });
    });
});

describe('withRefreshOnly', () => {
    it('turns Refresh on when Refresh Only is turned on', () => {
        expect(withRefreshOnly(options({ refresh: false }), true)).toMatchObject({ refreshOnly: true, refresh: true });
    });

    it('leaves Refresh unchanged when Refresh Only is turned off', () => {
        expect(withRefreshOnly(options({ refresh: false, refreshOnly: true }), false)).toMatchObject({ refreshOnly: false, refresh: false });
    });
});

describe('row factories', () => {
    it('gives every new row its own key', () => {
        expect(blankVariableRow()._id).not.toBe(blankVariableRow()._id);
        expect(blankAnnotationRow()._id).not.toBe(blankAnnotationRow()._id);
        expect(targetAddressRow()._id).not.toBe(targetAddressRow()._id);
    });
});

describe('validateVariables', () => {
    it('accepts the same key in different categories', () => {
        expect(validateVariables([variable('region', 'a'), variable('region', 'b', 'environment')])).toEqual([]);
    });

    it('flags the repeated row when a key appears twice in one category, ignoring surrounding spaces', () => {
        expect(validateVariables([variable('region', 'a'), variable(' region ', 'b')]))
            .toEqual([{ index: 1, field: 'key', message: 'Duplicate terraform variable' }]);
    });

    it('flags a value without a key', () => {
        expect(validateVariables([variable('', 'a')])).toEqual([{ index: 0, field: 'key', message: 'Key is required' }]);
    });

    it('ignores untouched rows but keeps the positions of the rows after them', () => {
        expect(validateVariables([variable('', ''), variable('', 'a')]))
            .toEqual([{ index: 1, field: 'key', message: 'Key is required' }]);
    });
});

describe('validateTargetAddresses', () => {
    it('flags the repeated row, ignoring surrounding spaces', () => {
        expect(validateTargetAddresses(targets('module.vpc', '', ' module.vpc ')))
            .toEqual([{ index: 2, field: 'address', message: 'Duplicate target address' }]);
    });

    it('ignores blank rows', () => {
        expect(validateTargetAddresses(targets('module.vpc', '', '  '))).toEqual([]);
    });
});

describe('rowError', () => {
    it('finds the message for a row and field', () => {
        const errors = [{ index: 1, field: 'key' as const, message: 'Key is required' }];
        expect(rowError(errors, 1, 'key')).toBe('Key is required');
        expect(rowError(errors, 0, 'key')).toBeUndefined();
    });
});

describe('validateAnnotations', () => {
    it('accepts duplicate keys, which the API allows', () => {
        expect(validateAnnotations([annotation('ticket', 'a'), annotation('ticket', 'b')])).toEqual([]);
    });

    it('flags a missing value, including a value of only spaces', () => {
        expect(validateAnnotations([annotation('ticket', ''), annotation('other', '   ')])).toEqual([
            { index: 0, field: 'value', message: 'Value is required' },
            { index: 1, field: 'value', message: 'Value is required' },
        ]);
    });

    it('flags a missing key', () => {
        expect(validateAnnotations([annotation('', 'x')])).toEqual([{ index: 0, field: 'key', message: 'Key is required' }]);
    });

    it.each(['Ticket', '-ticket', 'ticket-', 'ticket key', 'a'.repeat(65)])('flags the invalid key %s', key => {
        expect(validateAnnotations([annotation(key, 'v')])).toEqual([expect.objectContaining({ index: 0, field: 'key' })]);
    });

    it.each(['a', 'ticket-id', 'ticket_id', 'a'.repeat(64)])('accepts the valid key %s', key => {
        expect(validateAnnotations([annotation(key, 'v')])).toEqual([]);
    });

    it('ignores untouched rows', () => {
        expect(validateAnnotations([annotation('', '')])).toEqual([]);
    });
});

describe('validateAnnotationLimits', () => {
    const annotations = (count: number) => Array.from({ length: count }, (_, i) => annotation(`k${i}`, 'v'));

    it(`accepts exactly ${MAX_ANNOTATIONS} annotations and rejects ${MAX_ANNOTATIONS + 1}`, () => {
        expect(validateAnnotationLimits(annotations(MAX_ANNOTATIONS))).toBeNull();
        expect(validateAnnotationLimits(annotations(MAX_ANNOTATIONS + 1))).toMatch(/maximum/);
    });

    // The byte counts below were measured with Go's json.Marshal of models.RunAnnotation, which the API
    // checks against MaxRunAnnotationsSize (1024), so these cases pin the estimate to the real limit.
    it(`accepts exactly ${MAX_ANNOTATIONS_SIZE} bytes and rejects ${MAX_ANNOTATIONS_SIZE + 1}`, () => {
        // [{"key":"k","value":"..."}] is 24 bytes plus the value.
        expect(validateAnnotationLimits([annotation('k', 'v'.repeat(1000))])).toBeNull();
        expect(validateAnnotationLimits([annotation('k', 'v'.repeat(1001))])).toMatch(/bytes/);
    });

    it('counts the link in the size', () => {
        // With a 20 character link, [{"link":"...","key":"k","value":"..."}] is 54 bytes plus the value.
        const link = 'https://example.com/';
        expect(validateAnnotationLimits([annotation('k', 'v'.repeat(970), link)])).toBeNull();
        expect(validateAnnotationLimits([annotation('k', 'v'.repeat(971), link)])).toMatch(/bytes/);
        // The same value without the link is well within the limit (995 bytes).
        expect(validateAnnotationLimits([annotation('k', 'v'.repeat(971))])).toBeNull();
    });

    it('rejects annotations larger than the size limit', () => {
        expect(validateAnnotationLimits([annotation('k', 'v'.repeat(1100))])).toMatch(/bytes/);
    });

    it('counts multi-byte characters by their UTF-8 size', () => {
        // 400 three-byte characters are 1200 bytes, over the limit despite being 400 characters.
        expect(validateAnnotationLimits([annotation('k', '€'.repeat(400))])).toMatch(/bytes/);
    });

    it('counts the six-byte escapes Go uses for <, > and &', () => {
        // 200 '&' characters become 1200 bytes once escaped as \u0026.
        expect(validateAnnotationLimits([annotation('k', '&'.repeat(200))])).toMatch(/bytes/);
    });

    it('counts the six-byte escapes Go uses for U+2028 and U+2029', () => {
        // 200 line separators are 600 bytes as UTF-8, but 1200 bytes once escaped as \u2028.
        expect(validateAnnotationLimits([annotation('k', '\u2028'.repeat(200))])).toMatch(/bytes/);
    });

    it('accepts annotations within the limits', () => {
        expect(validateAnnotationLimits([annotation('k', 'v')])).toBeNull();
    });
});

describe('validateCommonRunOptions and hasErrors', () => {
    it('reports no errors for the defaults', () => {
        expect(hasErrors(validateCommonRunOptions(DEFAULT_COMMON_RUN_OPTIONS))).toBe(false);
    });

    it('reports an error from any section', () => {
        expect(hasErrors(validateCommonRunOptions(options({ targetAddresses: targets('a', 'a') })))).toBe(true);
    });
});

describe('buildCommonRunInput', () => {
    it.each([
        ['plan', { speculative: true, isDestroy: false }],
        ['apply', { speculative: false, isDestroy: false }],
        ['destroy', { speculative: false, isDestroy: true }],
    ] as const)('derives the run flags for %s', (runType, expected) => {
        expect(buildCommonRunInput(options({ runType }))).toMatchObject(expected);
    });

    it('omits empty lists and the workspace default Terraform version', () => {
        const input = buildCommonRunInput(options({ runType: 'apply', targetAddresses: targets(''), annotations: [annotation('', '')] }));
        expect(input.terraformVersion).toBeUndefined();
        expect(input.targetAddresses).toBeUndefined();
        expect(input.annotations).toBeUndefined();
        expect(input.variables).toBeUndefined();
        expect(input.refresh).toBe(true);
    });

    it('trims keys and addresses but sends variable values exactly as typed', () => {
        const input = buildCommonRunInput(options({
            runType: 'apply',
            terraformVersion: '1.9.5',
            variables: [variable(' region ', ' us-east-1 ')],
            targetAddresses: targets(' module.vpc '),
        }));
        expect(input.terraformVersion).toBe('1.9.5');
        expect(input.variables).toEqual([{ key: 'region', value: ' us-east-1 ', category: 'terraform' }]);
        expect(input.targetAddresses).toEqual(['module.vpc']);
    });

    it('omits an empty annotation link and sends annotation values exactly as typed', () => {
        const input = buildCommonRunInput(options({ runType: 'apply', annotations: [annotation(' a ', ' b '), annotation('c', 'd', 'https://example.com')] }));
        expect(input.annotations).toEqual([{ key: 'a', value: ' b ' }, { key: 'c', value: 'd', link: 'https://example.com' }]);
    });

    it('never sends the form-only row keys or copied values', () => {
        const input = buildCommonRunInput(options({
            runType: 'apply',
            variables: [variable('region', 'v', 'terraform', { copied: { key: 'region', value: 'v', category: 'terraform' } })],
            annotations: [annotation('a', 'b')],
            targetAddresses: targets('module.vpc'),
        }));
        expect(input.variables).toEqual([{ key: 'region', value: 'v', category: 'terraform' }]);
        expect(input.annotations).toEqual([{ key: 'a', value: 'b' }]);
        expect(input.targetAddresses).toEqual(['module.vpc']);
    });

    it('never sends a combination the API rejects, even from inconsistent state', () => {
        const plan = buildCommonRunInput(options({ runType: 'plan', autoApply: true }));
        expect(plan.autoApply).toBe(false);

        const destroy = buildCommonRunInput(options({ runType: 'destroy', refreshOnly: true }));
        expect(destroy.refreshOnly).toBe(false);

        const refreshOnly = buildCommonRunInput(options({ runType: 'apply', refreshOnly: true, refresh: false }));
        expect(refreshOnly.refresh).toBe(true);
    });
});

describe('variableKeyError', () => {
    const value = (key: string, category: VariableCategory = 'terraform') => ({ key, value: 'v', category });

    it('requires a key', () => {
        expect(variableKeyError(value('  '), [])).toBe('Key is required');
    });

    it('rejects a key already used for the same category, ignoring spaces', () => {
        expect(variableKeyError(value(' region '), [variable('region', 'x')])).toMatch(/already exists/);
    });

    it('allows the same key in the other category', () => {
        expect(variableKeyError(value('region', 'environment'), [variable('region', 'x', 'terraform')])).toBeNull();
    });
});

describe('splitTargetAddresses', () => {
    it('turns each non-empty line into one address, without the spaces around it', () => {
        expect(splitTargetAddresses('module.a\r\n\n  module.b  \n')).toEqual(['module.a', 'module.b']);
    });

    it('returns nothing for blank text', () => {
        expect(splitTargetAddresses(' \n ')).toEqual([]);
    });
});

describe('targetAddressesError', () => {
    it('needs at least one address', () => {
        expect(targetAddressesError([], [])).toMatch(/at least one/);
    });

    it('rejects an address already in the list, ignoring its spaces', () => {
        expect(targetAddressesError(['module.a'], targets(' module.a '))).toMatch(/Duplicate target address: module.a/);
    });

    it('rejects an address entered twice', () => {
        expect(targetAddressesError(['module.a', 'module.a'], [])).toMatch(/Duplicate/);
    });

    it('accepts new addresses', () => {
        expect(targetAddressesError(['module.a', 'module.b'], targets('module.c'))).toBeNull();
    });
});

describe('isExactModuleVersion', () => {
    it.each(['1.2.0', 'v1.2.0', ' 1.2.0 ', '1.2', '1', '1.2.0-rc.1', '1.2.0+build.5'])('treats %j as one exact version', version => {
        expect(isExactModuleVersion(version)).toBe(true);
    });

    it.each(['', '   ', null, undefined, '~> 1.2', '>= 1.0, < 2.0', '!= 1.0.0', 'latest'])('treats %j as not an exact version', version => {
        expect(isExactModuleVersion(version)).toBe(false);
    });
});

const moduleForm = (moduleSource = 'host/ns/name/aws', extra: Partial<RunFormData> = {}): RunFormData =>
    ({ ...DEFAULT_RUN_FORM_DATA, runType: 'apply', source: 'module', options: { ...DEFAULT_MODULE_OPTIONS, moduleSource }, ...extra } as RunFormData);

const existingForm = (existing: Extract<RunFormData, { source: 'existing_config' }>['existing']): RunFormData =>
    ({ ...DEFAULT_RUN_FORM_DATA, runType: 'plan', source: 'existing_config', existing, excludedVariableLabels: [] });

const workspace = { vcsLinked: true, preventDestroyPlan: false };
const noErrors = validateCommonRunOptions(DEFAULT_COMMON_RUN_OPTIONS);

describe('resolvedSource', () => {
    it('is null until a source is picked', () => {
        expect(resolvedSource(DEFAULT_RUN_FORM_DATA)).toBeNull();
    });

    it('resolves "Use existing config" to the module or configuration version it filled in', () => {
        const module = { ...DEFAULT_MODULE_OPTIONS, moduleSource: 'host/ns/name/aws' };
        expect(resolvedSource(existingForm({ kind: 'module', module }))).toEqual({ kind: 'module', options: module });
        const configVersion = { ...DEFAULT_CONFIG_VERSION_OPTIONS, existingId: 'cv-1' };
        expect(resolvedSource(existingForm({ kind: 'configuration_version', configVersion }))).toEqual({ kind: 'configuration_version', options: configVersion });
        expect(resolvedSource(existingForm({ kind: 'unavailable', reason: 'none' }))).toBeNull();
    });
});

describe('updateModuleOptions and updateConfigVersionOptions', () => {
    it('update the options of the source, or of what "Use existing config" filled in', () => {
        const setVersion = (data: RunFormData) => updateModuleOptions(data, options => ({ ...options, moduleVersion: '2.0.0' }));
        expect(resolvedSource(setVersion(moduleForm()))?.options).toMatchObject({ moduleVersion: '2.0.0' });
        expect(resolvedSource(setVersion(existingForm({ kind: 'module', module: DEFAULT_MODULE_OPTIONS }))))
            .toMatchObject({ kind: 'module', options: { moduleVersion: '2.0.0' } });

        const removeExisting = updateConfigVersionOptions(
            existingForm({ kind: 'configuration_version', configVersion: { ...DEFAULT_CONFIG_VERSION_OPTIONS, existingId: 'cv-1' } }),
            options => ({ ...options, existingId: '' }));
        expect(resolvedSource(removeExisting)?.options).toEqual(DEFAULT_CONFIG_VERSION_OPTIONS);
    });

    it('leave a form with another source unchanged', () => {
        const data = moduleForm();
        expect(updateConfigVersionOptions(data, options => ({ ...options, existingId: 'x' }))).toBe(data);
    });
});

describe('withSource', () => {
    it('starts the new source fresh, keeping only the user\'s own variables', () => {
        const typed = variable('typed', 'x');
        const copiedRow = variable('region', 'r', 'terraform', { copied: { key: 'region', value: 'r', category: 'terraform' } });
        const next = withSource(moduleForm('host/ns/name/aws', { autoApply: true, variables: [typed, copiedRow] }), 'configuration_version');
        expect(next).toMatchObject({ source: 'configuration_version', options: DEFAULT_CONFIG_VERSION_OPTIONS, runType: '', autoApply: false });
        expect(next.variables).toEqual([typed]);
    });

    it('starts a VCS run as an apply', () => {
        expect(withSource(DEFAULT_RUN_FORM_DATA, 'vcs')).toMatchObject({ source: 'vcs', runType: 'apply' });
    });
});

describe('withExistingConfig', () => {
    it('switches to "Use existing config", adding copied variables to the user\'s own', () => {
        const typed = variable('typed', 'x');
        const copiedRow = variable('region', 'r');
        const loaded = { existing: { kind: 'unavailable' as const, reason: 'none' }, variables: [copiedRow], excludedVariableLabels: ['secret'] };
        const next = withExistingConfig(moduleForm('host/ns/name/aws', { runType: 'apply', variables: [typed] }), loaded);
        expect(next).toMatchObject({ source: 'existing_config', existing: loaded.existing, excludedVariableLabels: ['secret'], runType: '' });
        expect(next.variables).toEqual([typed, copiedRow]);
    });
});

describe('canCreateRun', () => {
    it('needs a source and a run type', () => {
        expect(canCreateRun(DEFAULT_RUN_FORM_DATA, workspace, noErrors)).toBe(false);
        expect(canCreateRun(moduleForm('host/ns/name/aws', { runType: '' }), workspace, noErrors)).toBe(false);
        expect(canCreateRun(moduleForm(), workspace, noErrors)).toBe(true);
    });

    it('needs a module source, a file or an existing configuration version', () => {
        expect(canCreateRun(moduleForm('  '), workspace, noErrors)).toBe(false);
        const configVersion = { ...DEFAULT_RUN_FORM_DATA, runType: 'apply', source: 'configuration_version', options: DEFAULT_CONFIG_VERSION_OPTIONS } as RunFormData;
        expect(canCreateRun(configVersion, workspace, noErrors)).toBe(false);
        expect(canCreateRun(existingForm({ kind: 'configuration_version', configVersion: { ...DEFAULT_CONFIG_VERSION_OPTIONS, existingId: 'cv-1' } }), workspace, noErrors)).toBe(true);
        expect(canCreateRun(existingForm({ kind: 'unavailable', reason: 'none' }), workspace, noErrors)).toBe(false);
    });

    it('needs a VCS link for a VCS run', () => {
        const vcs = withRunType(withSource(DEFAULT_RUN_FORM_DATA, 'vcs'), 'apply');
        expect(canCreateRun(vcs, workspace, noErrors)).toBe(true);
        expect(canCreateRun(vcs, { ...workspace, vcsLinked: false }, noErrors)).toBe(false);
    });

    it('blocks a destroy run when the workspace prevents destroy plans, and any invalid option', () => {
        const destroy = moduleForm('host/ns/name/aws', { runType: 'destroy' });
        expect(canCreateRun(destroy, workspace, noErrors)).toBe(true);
        expect(canCreateRun(destroy, { ...workspace, preventDestroyPlan: true }, noErrors)).toBe(false);
        const invalid = validateCommonRunOptions(options({ variables: [variable('', 'value only')] }));
        expect(canCreateRun(moduleForm(), workspace, invalid)).toBe(false);
    });
});
