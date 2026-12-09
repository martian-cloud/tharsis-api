import ExternalRegistryIcon from '@mui/icons-material/PublicOutlined';
import { Box, Checkbox, FormControlLabel, Stack, TextField, Typography } from "@mui/material";
import graphql from 'babel-plugin-relay/macro';
import { useFragment, useRelayEnvironment } from "react-relay/hooks";
import { fetchQuery } from "relay-runtime";
import { TharsisIcon as TharsisRegistryIcon } from "../../../common/Icons";
import PanelRadioGroup, { PanelRadioOption } from "../../../common/PanelRadioGroup";
import { StyledCode } from "../../../common/StyledCode";
import ModuleAutocomplete, { ModuleOption } from "./ModuleAutocomplete";
import ModuleVersionAutocomplete from "./ModuleVersionAutocomplete";
import SectionHeader from "./SectionHeader";
import { CARD_COLUMNS, isExactModuleVersion, ModuleRunDataOptions } from "./runForm";
import { ModuleSourceFragment_workspace$key } from "./__generated__/ModuleSourceFragment_workspace.graphql";
import { ModuleSourceLatestVersionQuery } from "./__generated__/ModuleSourceLatestVersionQuery.graphql";

type Registry = Exclude<ModuleRunDataOptions['moduleRegistryType'], ''>;

const REGISTRIES: PanelRadioOption<Registry>[] = [
    { value: 'Tharsis', title: 'Tharsis', description: 'A module published in the Tharsis registry', icon: TharsisRegistryIcon },
    { value: 'External', title: 'External', description: 'A module from any other source', icon: ExternalRegistryIcon }
];

interface Props {
    data: ModuleRunDataOptions
    // Takes an update, so a lookup that finishes later applies to the current options.
    onChange: (update: (options: ModuleRunDataOptions) => ModuleRunDataOptions) => void
    includePrereleases: boolean
    onIncludePrereleasesChange: (include: boolean) => void
    fromLastAppliedRun?: boolean
    fragmentRef: ModuleSourceFragment_workspace$key
}

function ModuleSource({ data, onChange, includePrereleases, onIncludePrereleasesChange, fromLastAppliedRun, fragmentRef }: Props) {
    const environment = useRelayEnvironment();

    const workspace = useFragment<ModuleSourceFragment_workspace$key>(
        graphql`
        fragment ModuleSourceFragment_workspace on Workspace
        {
            fullPath
        }
    `, fragmentRef);

    // Fills in the latest version, unless the user picked another module or chose a version meanwhile.
    const loadLatestVersion = (module: ModuleOption) => {
        fetchQuery<ModuleSourceLatestVersionQuery>(environment, graphql`
            query ModuleSourceLatestVersionQuery($registryNamespace: String!, $moduleName: String!, $system: String!) {
                terraformModule(registryNamespace: $registryNamespace, moduleName: $moduleName, system: $system) {
                    latestVersion {
                        version
                    }
                }
            }
        `, { registryNamespace: module.registryNamespace, moduleName: module.name, system: module.system })
            .toPromise()
            .then(response => {
                const version = response?.terraformModule?.latestVersion?.version;
                if (version) {
                    onChange(options => options.moduleSource === module.source && options.moduleVersion === null
                        ? { ...options, moduleVersion: version }
                        : options);
                }
            })
            // Without it the field stays empty, and the run uses the latest version anyway.
            .catch(() => undefined);
    };

    // The API ignores prereleases for an exact version. The user's choice is kept for when the version is cleared.
    const prereleasesApply = !isExactModuleVersion(data.moduleVersion);
    const showPrereleases = data.moduleRegistryType === 'External' || (data.moduleRegistryType === 'Tharsis' && !!data.moduleSource);
    const module = data.selectedModule;

    return (
        <Stack spacing={4}>
            <Box>
                <SectionHeader
                    title="Module Registry"
                    description={fromLastAppliedRun ? 'Filled in from the last applied run. You can change the module or version before creating the run.' : undefined} />
                <PanelRadioGroup
                    label="Module registry"
                    value={data.moduleRegistryType}
                    options={REGISTRIES}
                    columns={CARD_COLUMNS}
                    sx={{ mt: 2 }}
                    // Picking the current registry again keeps the module as it is.
                    onChange={registry => onChange(options => options.moduleRegistryType === registry
                        ? options
                        : { ...options, moduleRegistryType: registry, moduleSource: '', moduleVersion: '', selectedModule: null })} />
            </Box>
            {data.moduleRegistryType && <Box>
                <SectionHeader title="Select Module Source" />
                <Stack spacing={2} sx={{ mt: 2 }}>
                    {data.moduleRegistryType === 'Tharsis' && <>
                        <Box>
                            <ModuleAutocomplete
                                workspacePath={workspace.fullPath}
                                value={module}
                                onSelected={(value: ModuleOption | null) => {
                                    onChange(options => ({ ...options, selectedModule: value, moduleSource: value?.source || '', moduleVersion: null }));
                                    if (value) {
                                        loadLatestVersion(value);
                                    }
                                }} />
                            <Typography color="textSecondary" variant="caption">Select one of the Terraform modules available within Tharsis</Typography>
                        </Box>
                        {data.moduleSource && module && <Box>
                            <ModuleVersionAutocomplete
                                registryNamespace={module.registryNamespace}
                                moduleName={module.name}
                                system={module.system}
                                value={data.moduleVersion || null}
                                // A cleared version is empty, not null, so the latest version isn't filled in again.
                                onSelected={(value: string | null) => onChange(options => ({ ...options, moduleVersion: value ?? '' }))}
                            />
                            <Typography sx={{ mt: 1 }} color="textSecondary" variant="caption">The latest version is selected by default. Select a different version, or clear it to use the latest version when the run is created.</Typography>
                        </Box>}
                    </>}
                    {data.moduleRegistryType === 'External' && <>
                        <Box>
                            <TextField
                                autoComplete="off"
                                size="small"
                                fullWidth
                                label="Module"
                                value={data.moduleSource}
                                onChange={event => onChange(options => ({ ...options, moduleSource: event.target.value }))} />
                            <Typography color="textSecondary" variant="caption" sx={{ marginTop: 1 }}>
                                Enter the path to a Terraform module, for example: <StyledCode>example.com/path/to/module_source</StyledCode>
                            </Typography>
                        </Box>
                        <Stack>
                            <TextField
                                sx={{ maxWidth: 300 }}
                                autoComplete="off"
                                size="small"
                                label="Version"
                                value={data.moduleVersion ?? ''}
                                onChange={event => onChange(options => ({ ...options, moduleVersion: event.target.value }))}
                            />
                            <Typography color="textSecondary" variant="caption" sx={{ marginTop: 1 }}>
                                Optional. Enter a version number for this module, for example: <StyledCode>0.3.0</StyledCode>
                            </Typography>
                        </Stack>
                    </>}
                    {showPrereleases && <Box>
                        <FormControlLabel
                            control={<Checkbox
                                checked={prereleasesApply && includePrereleases}
                                disabled={!prereleasesApply}
                                onChange={e => onIncludePrereleasesChange(e.target.checked)} />}
                            label="Include prereleases"
                        />
                        <Typography variant="caption" color="textSecondary" sx={{ display: 'block' }}>
                            {prereleasesApply
                                ? 'Also consider prerelease versions when the run uses the latest version or a version range.'
                                : 'Not available while an exact version is selected. Clear the version to use the latest, including prereleases.'}
                        </Typography>
                    </Box>}
                </Stack>
            </Box>}
        </Stack>
    );
}

export default ModuleSource
