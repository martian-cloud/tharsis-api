import { describe, expect, it } from 'vitest';
import { existingConfigFromQuery, withTharsisModule } from './ExistingConfigLoader';
import { toModuleOption } from './ModuleAutocomplete';

// Only the fields the conversion reads.
const query = (run: object | null, variables: object[] = []) => ({
    node: { variables, currentStateVersion: run ? { run } : null }
}) as Parameters<typeof existingConfigFromQuery>[0];

const run = (fields: object) => ({
    isDestroy: false,
    moduleSource: null,
    moduleVersion: null,
    configurationVersion: null,
    variables: [],
    ...fields
});

describe('existingConfigFromQuery', () => {
    it('reports a workspace with no last applied run', () => {
        expect(existingConfigFromQuery(query(null)).existing).toEqual({ kind: 'unavailable', reason: expect.stringContaining('no last applied run') });
    });

    it('reports a run with neither a module nor a configuration version', () => {
        expect(existingConfigFromQuery(query(run({}))).existing)
            .toEqual({ kind: 'unavailable', reason: expect.stringContaining('no module or configuration version') });
    });

    it('fills in the configuration version when the run has one', () => {
        const loaded = existingConfigFromQuery(query(run({ configurationVersion: { id: 'cv-1' } })));
        expect(loaded.existing).toEqual({ kind: 'configuration_version', configVersion: { file: null, existingId: 'cv-1' } });
    });

    it('fills in the module as an external module, with its version', () => {
        const loaded = existingConfigFromQuery(query(run({ moduleSource: 'example.com/a/b/c', moduleVersion: '1.2.3' })));
        expect(loaded.existing).toEqual({
            kind: 'module',
            module: { moduleSource: 'example.com/a/b/c', moduleRegistryType: 'External', moduleVersion: '1.2.3', selectedModule: null }
        });
    });

    it('treats a missing module version as the latest', () => {
        const loaded = existingConfigFromQuery(query(run({ moduleSource: 'example.com/a/b/c' })));
        expect(loaded.existing).toMatchObject({ module: { moduleVersion: '' } });
    });

    it('copies the run variables and lists those it could not copy', () => {
        const loaded = existingConfigFromQuery(query(run({
            moduleSource: 'example.com/a/b/c',
            variables: [
                { key: 'region', value: 'eu-west-1', category: 'terraform', namespacePath: null, sensitive: false },
                { key: 'secret', value: null, category: 'terraform', namespacePath: null, sensitive: true }
            ]
        })));
        expect(loaded.variables.map(v => v.key)).toEqual(['region']);
        expect(loaded.excludedVariableLabels).toEqual(['secret']);
    });
});

describe('withTharsisModule', () => {
    const tharsisModule = toModuleOption({
        id: 'm-1', source: 'host/ns/name/aws', resourcePath: 'g/m', groupPath: 'g', registryNamespace: 'ns', name: 'name', system: 'aws', private: false
    });
    const loaded = existingConfigFromQuery(query(run({ moduleSource: 'host/ns/name/aws', moduleVersion: '1.0.0' })));

    it('shows a module from the Tharsis registry in the Tharsis picker', () => {
        expect(withTharsisModule(loaded, tharsisModule).existing).toEqual({
            kind: 'module',
            module: { moduleSource: 'host/ns/name/aws', moduleRegistryType: 'Tharsis', moduleVersion: '1.0.0', selectedModule: tharsisModule }
        });
    });

    it('leaves any other module as an external module', () => {
        expect(withTharsisModule(loaded, null)).toBe(loaded);
    });
});
