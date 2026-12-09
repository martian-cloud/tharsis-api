import graphql from 'babel-plugin-relay/macro';
import { useCallback, useRef, useState } from "react";
import { fetchQuery, useRelayEnvironment } from "react-relay/hooks";
import { IEnvironment } from "relay-runtime";
import { selectReusableVariables } from "./existingConfig";
import { ModuleOption, toModuleOption } from "./ModuleAutocomplete";
import { DEFAULT_CONFIG_VERSION_OPTIONS, DEFAULT_MODULE_OPTIONS, LoadedExistingConfig } from "./runForm";
import { ExistingConfigLoaderModuleQuery } from "./__generated__/ExistingConfigLoaderModuleQuery.graphql";
import { ExistingConfigLoaderQuery, ExistingConfigLoaderQuery$data } from "./__generated__/ExistingConfigLoaderQuery.graphql";

const unavailable = (reason: string): LoadedExistingConfig => ({ existing: { kind: 'unavailable', reason }, variables: [], excludedVariableLabels: [] });

const existingConfigQuery = graphql`
    query ExistingConfigLoaderQuery($id: String!) {
        node(id: $id) {
            ... on Workspace {
                # The same fields as InheritedVariablesQuery, so that list reads them from the store.
                variables {
                    id
                    key
                    value
                    category
                    sensitive
                    namespacePath
                }
                currentStateVersion {
                    run {
                        isDestroy
                        moduleSource
                        moduleVersion
                        configurationVersion {
                            id
                        }
                        variables {
                            key
                            value
                            category
                            namespacePath
                            sensitive
                        }
                    }
                }
            }
        }
    }
`;

// A module is filled in as an External module until it is found in the Tharsis registry.
export function existingConfigFromQuery(data: ExistingConfigLoaderQuery$data): LoadedExistingConfig {
    const run = data.node?.currentStateVersion?.run;
    if (!run) {
        return unavailable('This workspace has no last applied run to reuse.');
    }
    if (!(run.configurationVersion || run.moduleSource)) {
        return unavailable('The last applied run has no module or configuration version to reuse.');
    }

    const { variables, excludedLabels } = selectReusableVariables(run.variables, data.node?.variables ?? [], { sourceIsDestroy: run.isDestroy });
    const existing: LoadedExistingConfig['existing'] = run.configurationVersion
        ? { kind: 'configuration_version', configVersion: { ...DEFAULT_CONFIG_VERSION_OPTIONS, existingId: run.configurationVersion.id } }
        : { kind: 'module', module: { ...DEFAULT_MODULE_OPTIONS, moduleRegistryType: 'External', moduleSource: run.moduleSource ?? '', moduleVersion: run.moduleVersion ?? '' } };
    return { existing, variables, excludedVariableLabels: excludedLabels };
}

// Shows the module in the Tharsis module picker when it is one from the Tharsis registry.
export function withTharsisModule(loaded: LoadedExistingConfig, tharsisModule: ModuleOption | null): LoadedExistingConfig {
    if (!tharsisModule || loaded.existing.kind !== 'module') {
        return loaded;
    }
    return { ...loaded, existing: { kind: 'module', module: { ...loaded.existing.module, moduleRegistryType: 'Tharsis', selectedModule: tharsisModule } } };
}

const moduleQuery = graphql`
    query ExistingConfigLoaderModuleQuery($registryNamespace: String!, $moduleName: String!, $system: String!) {
        terraformModule(registryNamespace: $registryNamespace, moduleName: $moduleName, system: $system) {
            id
            name
            source
            private
            resourcePath
            groupPath
            registryNamespace
            system
        }
    }
`;

// Looks up a "host/namespace/name/system" source in the Tharsis registry. Returns null for any other module.
async function findTharsisModule(environment: IEnvironment, moduleSource: string): Promise<ModuleOption | null> {
    const [registryNamespace, moduleName, system] = moduleSource.split('/').slice(-3);
    if (!registryNamespace || !moduleName || !system) {
        return null;
    }
    try {
        const response = await fetchQuery<ExistingConfigLoaderModuleQuery>(
            environment, moduleQuery, { registryNamespace, moduleName, system }, { fetchPolicy: 'network-only' }
        ).toPromise();
        const registryModule = response?.terraformModule;
        return registryModule && registryModule.source === moduleSource ? toModuleOption(registryModule) : null;
    } catch {
        return null;
    }
}

// Loads the last applied run before the form switches to "Use existing config", so the form changes once.
export function useExistingConfigLoader(workspaceId: string) {
    const environment = useRelayEnvironment();
    const [loading, setLoading] = useState(false);
    // Ignores a load that finishes after another source was picked.
    const latestLoad = useRef(0);

    const load = useCallback((onLoaded: (loaded: LoadedExistingConfig) => void) => {
        const thisLoad = ++latestLoad.current;
        setLoading(true);
        fetchQuery<ExistingConfigLoaderQuery>(environment, existingConfigQuery, { id: workspaceId }, { fetchPolicy: 'network-only' })
            .toPromise()
            .then(async response => {
                const loaded = response ? existingConfigFromQuery(response) : unavailable('This workspace has no last applied run to reuse.');
                return loaded.existing.kind === 'module'
                    ? withTharsisModule(loaded, await findTharsisModule(environment, loaded.existing.module.moduleSource))
                    : loaded;
            })
            // Covers only the lookup, not the form's own handling below.
            .catch(error => unavailable(`Unable to load the last applied run: ${error.message}`))
            .then(loaded => {
                if (thisLoad === latestLoad.current) {
                    onLoaded(loaded);
                }
            })
            .finally(() => {
                if (thisLoad === latestLoad.current) {
                    setLoading(false);
                }
            });
    }, [environment, workspaceId]);

    const cancel = useCallback(() => {
        latestLoad.current++;
        setLoading(false);
    }, []);

    return { loading, load, cancel };
}

export type ExistingConfigLoader = ReturnType<typeof useExistingConfigLoader>;
