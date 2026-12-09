import DestroyIcon from '@mui/icons-material/DeleteForeverOutlined';
import ExistingConfigIcon from '@mui/icons-material/HistoryOutlined';
import ApplyIcon from '@mui/icons-material/PlayArrowOutlined';
import ConfigurationVersionIcon from '@mui/icons-material/UploadFileOutlined';
import PlanIcon from '@mui/icons-material/VisibilityOutlined';
import { Alert, Box, Divider, Stack, Typography } from "@mui/material";
import graphql from 'babel-plugin-relay/macro';
import { Suspense, useState } from "react";
import { ErrorBoundary } from "react-error-boundary";
import { useFragment } from "react-relay/hooks";
import { MutationError } from '../../../common/error';
import { TerraformIcon as ModuleIcon, VCSProviderIcon as VCSIcon } from '../../../common/Icons';
import PanelRadioGroup, { PanelRadioOption } from "../../../common/PanelRadioGroup";
import AdvancedRunOptions from "./AdvancedRunOptions";
import ConfigurationVersionSource from "./ConfigurationVersionSource";
import { ExistingConfigLoader } from "./ExistingConfigLoader";
import InheritedVariables, { DEFAULT_INHERITED_VARIABLES_VIEW, InheritedVariablesView } from "./InheritedVariables";
import ModuleSource from "./ModuleSource";
import OptionCheckbox from "./OptionCheckbox";
import RunVariableEditor from "./RunVariableEditor";
import SectionHeader from "./SectionHeader";
import VCSWorkspaceLinkSource from "./VCSWorkspaceLinkSource";
import { CreateRunFormFragment_workspace$key } from "./__generated__/CreateRunFormFragment_workspace.graphql";
import {
    CARD_COLUMNS,
    resolvedSource,
    RunFormData,
    RunMode,
    RunOptionErrors,
    RunSource,
    updateConfigVersionOptions,
    updateModuleOptions,
    updateVCSOptions,
    withExistingConfig,
    withRefreshOnly,
    withRunType,
    withSource
} from "./runForm";

interface Props {
    error?: MutationError
    data: RunFormData
    update: (change: (data: RunFormData) => RunFormData) => void
    existingConfig: ExistingConfigLoader
    fragmentRef: CreateRunFormFragment_workspace$key
    validationErrors: RunOptionErrors
}

const SOURCE_TYPES: PanelRadioOption<RunSource>[] = [
    { value: 'module', title: 'Module', description: 'Use a module from a registry', icon: ModuleIcon },
    { value: 'configuration_version', title: 'Configuration Version', description: 'Upload a configuration tar.gz', icon: ConfigurationVersionIcon },
    { value: 'vcs', title: 'VCS Workspace Link', description: 'Clone the linked repository', icon: VCSIcon },
    { value: 'existing_config', title: 'Use Existing Config', description: 'Reuse the last applied run\'s configuration', icon: ExistingConfigIcon }
];

const RUN_TYPES: PanelRadioOption<RunMode>[] = [
    { value: 'plan', title: 'Plan', description: 'A speculative plan that shows possible changes. It cannot be applied.', icon: PlanIcon },
    { value: 'apply', title: 'Apply', description: 'Create a plan, then apply its changes after approval.', icon: ApplyIcon },
    { value: 'destroy', title: 'Destroy', description: 'Plan the destruction of all resources in this workspace.', icon: DestroyIcon, tone: 'error' }
];

// The source and run type rows use the same columns, so their cards line up.

function CreateRunForm({ error, data, update, existingConfig, fragmentRef, validationErrors }: Props) {
    const workspace = useFragment<CreateRunFormFragment_workspace$key>(
        graphql`
        fragment CreateRunFormFragment_workspace on Workspace
        {
            id
            fullPath
            preventDestroyPlan
            workspaceVcsProviderLink {
                id
            }
            ...ModuleSourceFragment_workspace
            ...VCSWorkspaceLinkSourceFragment_workspace
            ...InheritedVariablesFragment_workspace
            ...AdvancedRunOptionsFragment_workspace
        }
    `, fragmentRef);

    const [inheritedVariablesView, setInheritedVariablesView] = useState<InheritedVariablesView>(DEFAULT_INHERITED_VARIABLES_VIEW);

    const source = resolvedSource(data);
    const showRunSections = source !== null && !(source.kind === 'vcs' && !workspace.workspaceVcsProviderLink);

    const selectSource = (selected: RunSource) => {
        // Any pick cancels a pending load. Picking the current source again keeps the form as it is, except
        // that an unavailable existing config is loaded again, so a failed load can be retried.
        existingConfig.cancel();
        if (selected === data.source && !(data.source === 'existing_config' && data.existing.kind === 'unavailable')) {
            return;
        }
        if (selected === 'existing_config') {
            // The last applied run is loaded first, then the form switches once with it filled in.
            existingConfig.load(loaded => update(current => withExistingConfig(current, loaded)));
        } else {
            update(current => withSource(current, selected));
        }
    };

    const sourceOptions = SOURCE_TYPES.map(option => option.value === 'existing_config' ? { ...option, loading: existingConfig.loading } : option);
    const runTypeOptions = RUN_TYPES.map(option => option.value === 'destroy' && workspace.preventDestroyPlan
        ? { ...option, disabledReason: 'This workspace prevents destroy plans.' }
        : option);

    return (
        <Stack spacing={4} sx={{ mt: 4 }}>
            {error && <Alert severity={error.severity}>{error.message}</Alert>}

            <Box>
                <SectionHeader title="Select Source" />
                <PanelRadioGroup label="Source" value={data.source} options={sourceOptions} columns={CARD_COLUMNS} sx={{ mt: 2 }} onChange={selectSource} />
            </Box>

            {data.source === 'vcs' &&
                <VCSWorkspaceLinkSource
                    onChange={change => update(current => updateVCSOptions(current, change))}
                    fragmentRef={workspace} />}

            {data.source === 'existing_config' && data.existing.kind === 'unavailable' && <Alert severity="warning">
                This option is not available. {data.existing.reason}
            </Alert>}
            {data.source === 'existing_config' && data.excludedVariableLabels.length > 0 && <Alert severity="info">
                Not copied from the last applied run: <strong>{data.excludedVariableLabels.join(', ')}</strong>. A sensitive or
                unreadable value can't be reused, and a value that may be a copy of a workspace or group variable is left to its
                current value. Add any you need below.
            </Alert>}

            {/* While the last applied run loads, the run sections can't be edited, since the load replaces them. */}
            {showRunSections && <Stack spacing={4} inert={existingConfig.loading} sx={{ opacity: existingConfig.loading ? 0.5 : 1, transition: 'opacity 150ms' }}>
                <Box>
                    <SectionHeader title="Select Run Type" />
                    <PanelRadioGroup label="Run type" value={data.runType} options={runTypeOptions} columns={CARD_COLUMNS} sx={{ mt: 2 }}
                        onChange={runType => update(current => withRunType(current, runType))} />
                </Box>

                <Box>
                    <SectionHeader title="Options" />
                    <Box sx={{ display: 'flex', flexWrap: 'wrap', columnGap: 4, rowGap: 1, mt: 1 }}>
                        <OptionCheckbox
                            label="Auto Apply"
                            description="Automatically apply the run once the plan completes successfully, without waiting for manual approval."
                            disabledReason="Not available for plan-only runs."
                            checked={data.autoApply}
                            disabled={data.runType === 'plan'}
                            onChange={autoApply => update(current => ({ ...current, autoApply }))}
                        />
                        <OptionCheckbox
                            label="Refresh"
                            description="Update Terraform state to match real infrastructure before planning."
                            disabledReason="Always on for refresh only runs."
                            checked={data.refresh}
                            disabled={data.refreshOnly}
                            onChange={refresh => update(current => ({ ...current, refresh }))}
                        />
                        <OptionCheckbox
                            label="Refresh Only"
                            description="Only update Terraform state to reflect real infrastructure. No resources will be created, changed, or destroyed."
                            disabledReason="Not available for destroy runs."
                            checked={data.refreshOnly}
                            disabled={data.runType === 'destroy'}
                            onChange={refreshOnly => update(current => withRefreshOnly(current, refreshOnly))}
                        />
                    </Box>
                    {data.runType === 'destroy' && data.autoApply && <Alert severity="warning" sx={{ mt: 1 }}>
                        Auto Apply is on for a destroy run, so resources will be destroyed as soon as the plan completes, without a manual approval.
                    </Alert>}
                </Box>

                {source.kind === 'module' &&
                    <ModuleSource
                        data={source.options}
                        onChange={change => update(current => updateModuleOptions(current, change))}
                        includePrereleases={data.includeModulePrereleases}
                        onIncludePrereleasesChange={includeModulePrereleases => update(current => ({ ...current, includeModulePrereleases }))}
                        fromLastAppliedRun={data.source === 'existing_config'}
                        fragmentRef={workspace} />}
                {source.kind === 'configuration_version' &&
                    <ConfigurationVersionSource
                        data={source.options}
                        workspacePath={workspace.fullPath}
                        onChange={change => update(current => updateConfigVersionOptions(current, change))} />}

                <Box>
                    <SectionHeader
                        title="Variables"
                        description="Optional. Run variables apply to this run only and override a workspace or group variable with the same key and category." />
                    <Box sx={{ mt: 2 }}>
                        <RunVariableEditor variables={data.variables} errors={validationErrors.variables} onChange={variables => update(current => ({ ...current, variables }))} />
                    </Box>
                </Box>
                {/* A failed lookup, for example with no permission to view variables, only affects this list. */}
                <ErrorBoundary fallbackRender={({ error }) => (
                    <Alert severity="warning">Unable to load the workspace and group variables: {error.message}</Alert>
                )}>
                    <Suspense fallback={<Typography variant="body2" color="textSecondary">Loading the workspace and group variables...</Typography>}>
                        <InheritedVariables fragmentRef={workspace} runVariables={data.variables} view={inheritedVariablesView} onViewChange={setInheritedVariablesView} />
                    </Suspense>
                </ErrorBoundary>

                <AdvancedRunOptions
                    fragmentRef={workspace}
                    data={data}
                    validationErrors={validationErrors}
                    onChange={patch => update(current => ({ ...current, ...patch }))} />
            </Stack>}
            <Divider sx={{ opacity: 0.6 }} />
        </Stack>
    );
}

export default CreateRunForm
