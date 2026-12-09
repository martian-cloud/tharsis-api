// Shared types and pure helpers for the create run form. Nothing here touches React or Relay so the
// rules can be unit tested directly. The server remains the authoritative validator.
import { nanoid } from 'nanoid';
import { isBlankVariable, mergeVariables, withoutCopiedVariables } from './existingConfig';
import type { ModuleOption } from './ModuleAutocomplete';

export type RunMode = 'plan' | 'apply' | 'destroy';

export type VariableCategory = 'terraform' | 'environment';

export type RunVariableRow = {
    key: string;
    value: string;
    category: VariableCategory;
    // Set on rows copied from the last applied run, to what was copied. Never sent to the API.
    copied?: RunVariableValue;
    /** Row key, stable for the lifetime of the row. Not sent to the backend. */
    _id: string;
};

export type RunAnnotationRow = {
    key: string;
    value: string;
    link: string;
    /** Row key, stable for the lifetime of the row. Not sent to the backend. */
    _id: string;
};

export type TargetAddressRow = {
    address: string;
    /** Row key, stable for the lifetime of the row. Not sent to the backend. */
    _id: string;
};

// The values sent to the API for each kind of row, without the form-only fields.
export type RunVariableValue = { key: string; value: string; category: VariableCategory };
export type RunAnnotationValue = { key: string; value: string; link?: string };

// Fresh rows. Every row needs its own _id, so these have to be functions rather than constants.
export function blankVariableRow(): RunVariableRow {
    return { key: '', value: '', category: 'terraform', _id: nanoid() };
}

export function blankAnnotationRow(): RunAnnotationRow {
    return { key: '', value: '', link: '', _id: nanoid() };
}

export function targetAddressRow(address = ''): TargetAddressRow {
    return { address, _id: nanoid() };
}

// The options every source shares.
export type CommonRunOptions = {
    runType: RunMode | '';
    autoApply: boolean;
    refresh: boolean;
    refreshOnly: boolean;
    // Empty string means "use the workspace's Terraform version".
    terraformVersion: string;
    targetAddresses: TargetAddressRow[];
    annotations: RunAnnotationRow[];
    variables: RunVariableRow[];
    includeModulePrereleases: boolean;
};

export const DEFAULT_COMMON_RUN_OPTIONS: CommonRunOptions = {
    runType: '',
    autoApply: false,
    refresh: true, // Terraform's default, and what the API resolves an unset value to.
    refreshOnly: false,
    terraformVersion: '',
    targetAddresses: [],
    annotations: [],
    variables: [],
    includeModulePrereleases: false,
};

// Mirrors MaxRunAnnotations, MaxRunAnnotationsSize and nameRegex in internal/models.
export const MAX_ANNOTATIONS = 10;
export const MAX_ANNOTATIONS_SIZE = 1024;
const NAME_REGEX = /^[0-9a-z](?:[0-9a-z-_]{0,62}[0-9a-z])?$/;

const isBlankAnnotation = (a: RunAnnotationRow) => a.key.trim() === '' && a.value.trim() === '' && a.link.trim() === '';

// The card rows on the create run page share this many columns, so they line up.
export const CARD_COLUMNS = 4;

// Applies the side effects of choosing a run type so the form can never hold a combination the
// API rejects: Plan cannot auto apply, and Destroy cannot be refresh only.
export function withRunType<T extends CommonRunOptions>(data: T, runType: RunMode): T {
    return {
        ...data,
        runType,
        autoApply: runType === 'plan' ? false : data.autoApply,
        refreshOnly: runType === 'destroy' ? false : data.refreshOnly,
    };
}

// Refresh Only needs a refresh, so turning it on also turns Refresh on.
export function withRefreshOnly<T extends CommonRunOptions>(data: T, refreshOnly: boolean): T {
    return { ...data, refreshOnly, refresh: refreshOnly ? true : data.refresh };
}

// Removes untouched placeholder rows and trims keys. Values are preserved exactly. Only the fields the
// API accepts are kept, so form-only fields such as _id and copied are never sent.
export function sanitizeVariables(rows: RunVariableRow[]): RunVariableValue[] {
    return rows
        .filter(row => !isBlankVariable(row))
        .map(row => ({ key: row.key.trim(), value: row.value, category: row.category }));
}

export function sanitizeTargetAddresses(rows: TargetAddressRow[]): string[] {
    return rows.map(row => row.address.trim()).filter(address => address !== '');
}

// Removes untouched placeholder rows and trims keys and links. Values are preserved exactly. An empty
// link is left out, since the link is optional.
export function sanitizeAnnotations(rows: RunAnnotationRow[]): RunAnnotationValue[] {
    return rows
        .filter(row => !isBlankAnnotation(row))
        .map(row => {
            const link = row.link.trim();
            return link ? { key: row.key.trim(), value: row.value, link } : { key: row.key.trim(), value: row.value };
        });
}

// A problem with one field of one row, in the same shape LabelEditor uses. index is the row's
// position in the list the user sees, so untouched placeholder rows keep their positions.
export type RowError<F extends string> = {
    index: number;
    field: F;
    message: string;
};

// Returns the error for a field of a row, if there is one.
export function rowError<F extends string>(errors: RowError<F>[], index: number, field: F): string | undefined {
    return errors.find(e => e.index === index && e.field === field)?.message;
}

export function validateVariables(rows: RunVariableRow[]): RowError<'key'>[] {
    const errors: RowError<'key'>[] = [];
    const seen = new Set<string>();
    rows.forEach((row, index) => {
        if (isBlankVariable(row)) {
            return;
        }
        const key = row.key.trim();
        if (!key) {
            errors.push({ index, field: 'key', message: 'Key is required' });
            return;
        }
        const id = `${row.category}:${key}`;
        if (seen.has(id)) {
            errors.push({ index, field: 'key', message: `Duplicate ${row.category} variable` });
        }
        seen.add(id);
    });
    return errors;
}

// The error for a variable's key in the variable dialog, or null when it can be saved.
export function variableKeyError(variable: RunVariableValue, others: RunVariableRow[]): string | null {
    const key = variable.key.trim();
    if (!key) {
        return 'Key is required';
    }
    if (others.some(row => row.category === variable.category && row.key.trim() === key)) {
        return `A ${variable.category} variable with this key already exists`;
    }
    return null;
}

export function validateTargetAddresses(rows: TargetAddressRow[]): RowError<'address'>[] {
    const errors: RowError<'address'>[] = [];
    const seen = new Set<string>();
    rows.forEach((row, index) => {
        const target = row.address.trim();
        if (!target) {
            return;
        }
        if (seen.has(target)) {
            errors.push({ index, field: 'address', message: 'Duplicate target address' });
        }
        seen.add(target);
    });
    return errors;
}

// The number of bytes UTF-8 uses for one code point.
function utf8CharLength(code: number): number {
    if (code < 0x80) {
        return 1;
    }
    if (code < 0x800) {
        return 2;
    }
    if (code < 0x10000) {
        return 3;
    }
    return 4;
}

function utf8Length(value: string): number {
    let bytes = 0;
    for (const char of value) {
        bytes += utf8CharLength(char.codePointAt(0) as number);
    }
    return bytes;
}

// Approximates the size the API stores: Go's json.Marshal puts the link first and omits it when empty, and
// escapes <, >, &, U+2028 and U+2029 as six-byte sequences, which JSON.stringify doesn't.
function annotationsPayloadSize(annotations: RunAnnotationValue[]): number {
    const json = JSON.stringify(annotations.map(a => a.link ? { link: a.link, key: a.key, value: a.value } : { key: a.key, value: a.value }));
    const htmlEscapes = (json.match(/[<>&]/g) || []).length;
    const lineSeparatorEscapes = (json.match(/[\u2028\u2029]/g) || []).length;
    return utf8Length(json) + htmlEscapes * 5 + lineSeparatorEscapes * 3;
}

export function validateAnnotations(rows: RunAnnotationRow[]): RowError<'key' | 'value'>[] {
    const errors: RowError<'key' | 'value'>[] = [];
    rows.forEach((row, index) => {
        if (isBlankAnnotation(row)) {
            return;
        }
        const key = row.key.trim();
        if (!key) {
            errors.push({ index, field: 'key', message: 'Key is required' });
        } else if (!NAME_REGEX.test(key)) {
            errors.push({ index, field: 'key', message: 'Use lowercase letters, numbers, - and _, starting and ending with a letter or number. Max 64 characters.' });
        }
        // The API only rejects an empty value, but a value of only spaces is almost certainly a mistake.
        if (row.value.trim() === '') {
            errors.push({ index, field: 'value', message: 'Value is required' });
        }
    });
    return errors;
}

// Checks the limits that apply to the annotations as a whole rather than to one row.
export function validateAnnotationLimits(rows: RunAnnotationRow[]): string | null {
    const annotations = sanitizeAnnotations(rows);
    if (annotations.length > MAX_ANNOTATIONS) {
        return `A maximum of ${MAX_ANNOTATIONS} annotations is allowed`;
    }
    if (annotations.length > 0 && annotationsPayloadSize(annotations) > MAX_ANNOTATIONS_SIZE) {
        return `Annotations cannot be larger than ${MAX_ANNOTATIONS_SIZE} bytes in total`;
    }
    return null;
}

export type RunOptionErrors = {
    variables: RowError<'key'>[];
    targetAddresses: RowError<'address'>[];
    annotations: RowError<'key' | 'value'>[];
    annotationLimits: string | null;
};

export function validateCommonRunOptions(data: CommonRunOptions): RunOptionErrors {
    return {
        variables: validateVariables(data.variables),
        targetAddresses: validateTargetAddresses(data.targetAddresses),
        annotations: validateAnnotations(data.annotations),
        annotationLimits: validateAnnotationLimits(data.annotations),
    };
}

export function hasErrors(errors: RunOptionErrors): boolean {
    return errors.variables.length > 0 ||
        errors.targetAddresses.length > 0 ||
        errors.annotations.length > 0 ||
        errors.annotationLimits !== null;
}

// The run input fields shared by createRun and createVCSRun. Empty lists and the workspace-default
// Terraform version are sent as undefined so the API applies its own defaults.
export type CommonRunInput = {
    speculative: boolean;
    isDestroy: boolean;
    autoApply: boolean;
    refresh: boolean;
    refreshOnly: boolean;
    terraformVersion?: string;
    targetAddresses?: string[];
    annotations?: RunAnnotationValue[];
    variables?: RunVariableValue[];
};

export function buildCommonRunInput(data: CommonRunOptions): CommonRunInput {
    const targetAddresses = sanitizeTargetAddresses(data.targetAddresses);
    const annotations = sanitizeAnnotations(data.annotations);
    const variables = sanitizeVariables(data.variables);

    return {
        speculative: data.runType === 'plan',
        isDestroy: data.runType === 'destroy',
        autoApply: data.runType === 'plan' ? false : data.autoApply,
        refresh: data.refreshOnly ? true : data.refresh,
        refreshOnly: data.runType === 'destroy' ? false : data.refreshOnly,
        terraformVersion: data.terraformVersion || undefined,
        targetAddresses: targetAddresses.length ? targetAddresses : undefined,
        annotations: annotations.length ? annotations : undefined,
        variables: variables.length ? variables : undefined,
    };
}

// Splits the text entered in the target address dialog into addresses, one per non-empty line, so several
// addresses can be typed or pasted at once.
export function splitTargetAddresses(text: string): string[] {
    return text.split(/\r?\n/).map(line => line.trim()).filter(line => line !== '');
}

// The error for the addresses entered in the target address dialog, or null when they can be saved. At
// least one is needed, and none may repeat each other or an address already in the list.
export function targetAddressesError(addresses: string[], others: TargetAddressRow[]): string | null {
    if (addresses.length === 0) {
        return 'Enter at least one address';
    }
    const existing = new Set(others.map(row => row.address.trim()));
    const seen = new Set<string>();
    for (const address of addresses) {
        if (existing.has(address) || seen.has(address)) {
            return `Duplicate target address: ${address}`;
        }
        seen.add(address);
    }
    return null;
}

// Whether a module version is one exact version, such as 1.2.0, rather than empty or a range such as ~> 1.2.
// The API ignores includeModulePrereleases for an exact version.
export function isExactModuleVersion(version: string | null | undefined): boolean {
    return /^v?\d+(\.\d+){0,2}(-[0-9A-Za-z.-]+)?(\+[0-9A-Za-z.-]+)?$/.test((version ?? '').trim());
}

export type ModuleRunDataOptions = {
    moduleSource: string;
    moduleRegistryType: '' | 'Tharsis' | 'External';
    // null while the latest version of a newly picked module may still be filled in. Empty means latest.
    moduleVersion: string | null;
    // The Tharsis module picked, so the picker can show it.
    selectedModule: ModuleOption | null;
};

export type ConfigVersionRunDataOptions = {
    file: File | null;
    // An uploaded configuration version to use instead of a file, from the last applied run.
    existingId: string;
};

export type VCSRunDataOptions = {
    referenceName: string | null;
};

export const DEFAULT_MODULE_OPTIONS: ModuleRunDataOptions = { moduleSource: '', moduleRegistryType: '', moduleVersion: '', selectedModule: null };
export const DEFAULT_CONFIG_VERSION_OPTIONS: ConfigVersionRunDataOptions = { file: null, existingId: '' };
export const DEFAULT_VCS_OPTIONS: VCSRunDataOptions = { referenceName: null };

// What "Use existing config" fills the form in with. It is always a module or configuration version run.
export type ExistingConfig =
    | { kind: 'module'; module: ModuleRunDataOptions }
    | { kind: 'configuration_version'; configVersion: ConfigVersionRunDataOptions }
    | { kind: 'unavailable'; reason: string };

export type RunSource = 'module' | 'configuration_version' | 'vcs' | 'existing_config';

export type RunFormData = CommonRunOptions & (
    | { source: '' }
    | { source: 'module'; options: ModuleRunDataOptions }
    | { source: 'configuration_version'; options: ConfigVersionRunDataOptions }
    | { source: 'vcs'; options: VCSRunDataOptions }
    | { source: 'existing_config'; existing: ExistingConfig; excludedVariableLabels: string[] }
);

export const DEFAULT_RUN_FORM_DATA: RunFormData = { ...DEFAULT_COMMON_RUN_OPTIONS, source: '' };

// The source a run is created from, with "Use existing config" resolved to the module or configuration version.
export type ResolvedSource =
    | { kind: 'module'; options: ModuleRunDataOptions }
    | { kind: 'configuration_version'; options: ConfigVersionRunDataOptions }
    | { kind: 'vcs'; options: VCSRunDataOptions };

export function resolvedSource(data: RunFormData): ResolvedSource | null {
    switch (data.source) {
        case 'module':
            return { kind: 'module', options: data.options };
        case 'configuration_version':
            return { kind: 'configuration_version', options: data.options };
        case 'vcs':
            return { kind: 'vcs', options: data.options };
        case 'existing_config':
            switch (data.existing.kind) {
                case 'module':
                    return { kind: 'module', options: data.existing.module };
                case 'configuration_version':
                    return { kind: 'configuration_version', options: data.existing.configVersion };
                default:
                    return null;
            }
        default:
            return null;
    }
}

export function updateModuleOptions(data: RunFormData, update: (options: ModuleRunDataOptions) => ModuleRunDataOptions): RunFormData {
    if (data.source === 'module') {
        return { ...data, options: update(data.options) };
    }
    if (data.source === 'existing_config' && data.existing.kind === 'module') {
        return { ...data, existing: { kind: 'module', module: update(data.existing.module) } };
    }
    return data;
}

export function updateConfigVersionOptions(data: RunFormData, update: (options: ConfigVersionRunDataOptions) => ConfigVersionRunDataOptions): RunFormData {
    if (data.source === 'configuration_version') {
        return { ...data, options: update(data.options) };
    }
    if (data.source === 'existing_config' && data.existing.kind === 'configuration_version') {
        return { ...data, existing: { kind: 'configuration_version', configVersion: update(data.existing.configVersion) } };
    }
    return data;
}

export function updateVCSOptions(data: RunFormData, update: (options: VCSRunDataOptions) => VCSRunDataOptions): RunFormData {
    return data.source === 'vcs' ? { ...data, options: update(data.options) } : data;
}

// Picks a source. Only the variables the user added or changed are kept; everything else starts fresh.
export function withSource(data: RunFormData, source: Exclude<RunSource, 'existing_config'>): RunFormData {
    const common = { ...DEFAULT_COMMON_RUN_OPTIONS, variables: withoutCopiedVariables(data.variables) };
    switch (source) {
        case 'module':
            return { ...common, source, options: DEFAULT_MODULE_OPTIONS };
        case 'configuration_version':
            return { ...common, source, options: DEFAULT_CONFIG_VERSION_OPTIONS };
        case 'vcs':
            // The VCS source has never asked for a run type.
            return { ...common, runType: 'apply', source, options: DEFAULT_VCS_OPTIONS };
    }
}

export type LoadedExistingConfig = {
    existing: ExistingConfig;
    variables: RunVariableRow[];
    excludedVariableLabels: string[];
};

// Switches to "Use existing config" once the last applied run has loaded, keeping the user's variables.
export function withExistingConfig(data: RunFormData, loaded: LoadedExistingConfig): RunFormData {
    return {
        ...DEFAULT_COMMON_RUN_OPTIONS,
        variables: mergeVariables(data.variables, loaded.variables),
        source: 'existing_config',
        existing: loaded.existing,
        excludedVariableLabels: loaded.excludedVariableLabels
    };
}

// Whether everything the source and run type need is filled in and valid.
export function canCreateRun(data: RunFormData, workspace: { vcsLinked: boolean, preventDestroyPlan: boolean }, errors: RunOptionErrors): boolean {
    const source = resolvedSource(data);
    if (!source || !data.runType) {
        return false;
    }
    switch (source.kind) {
        case 'module':
            if (source.options.moduleSource.trim() === '') {
                return false;
            }
            break;
        case 'configuration_version':
            if (!source.options.file && !source.options.existingId) {
                return false;
            }
            break;
        case 'vcs':
            if (!workspace.vcsLinked) {
                return false;
            }
            break;
    }
    if (data.runType === 'destroy' && workspace.preventDestroyPlan) {
        return false;
    }
    return !hasErrors(errors);
}
