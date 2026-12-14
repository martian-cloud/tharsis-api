import React, { useState } from 'react'
import { Alert, Box, Button } from '@mui/material'
import { MutationError } from '../../common/error';
import { FormData } from '../../common/InheritableToggleSetting';
import MaxJobDurationSetting from './MaxJobDurationSetting'
import TerraformCLIVersionSetting from './TerraformCLIVersionSetting'
import PreventDestroyRunSetting from './PreventDestroyRunSetting'
import DependencyLockFileSetting, { dependencyLockFileIgnoredInput } from '../../namespace/DependencyLockFileSetting';
import { useFragment, useMutation } from 'react-relay'
import { useSnackbar } from 'notistack';
import SettingsSection from '../../common/SettingsSection';
import graphql from 'babel-plugin-relay/macro'
import { WorkspaceRunSettingsFragment_workspace$key } from './__generated__/WorkspaceRunSettingsFragment_workspace.graphql'
import { WorkspaceRunSettingsUpdateMutation } from './__generated__/WorkspaceRunSettingsUpdateMutation.graphql'

interface Props {
    fragmentRef: WorkspaceRunSettingsFragment_workspace$key
}

interface RunSettings {
    maxJobDuration: any
    terraformVersion: string
    preventDestroyPlan: boolean
    dependencyLockFileIgnored: FormData
}

function WorkspaceRunSettings(props: Props) {
    const { enqueueSnackbar } = useSnackbar();

    const data = useFragment(
        graphql`
        fragment WorkspaceRunSettingsFragment_workspace on Workspace
        {
            name
            description
            fullPath
            maxJobDuration
            terraformVersion
            preventDestroyPlan
            dependencyLockFileIgnored {
                inherited
                namespacePath
                value
            }
            ...MaxJobDurationSettingFragment_workspace
        }
    `, props.fragmentRef
    )

    const [error, setError] = useState<MutationError>()
    const [disableSave, setDisableSave] = useState<boolean>(true)
    const [runSettings, setRunSettings] = useState<RunSettings>({
        maxJobDuration: data.maxJobDuration,
        terraformVersion: data.terraformVersion,
        preventDestroyPlan: data.preventDestroyPlan,
        dependencyLockFileIgnored: { inherit: data.dependencyLockFileIgnored.inherited, enabled: data.dependencyLockFileIgnored.value },
    })

    const [commit, isInFlight] = useMutation<WorkspaceRunSettingsUpdateMutation>(
        graphql`
        mutation WorkspaceRunSettingsUpdateMutation($input:UpdateWorkspaceInput!) {
            updateWorkspace(input: $input) {
                workspace {
                    fullPath
                    maxJobDuration
                    terraformVersion
                    preventDestroyPlan
                    dependencyLockFileIgnored {
                        inherited
                        namespacePath
                        value
                    }
                }
                problems {
                    message
                    field
                    type
                }
            }
        }`
    )

    const onUpdate = () => {
        if (isNaN(parseInt(runSettings.maxJobDuration))) {
            setError({
                severity: 'warning',
                message: 'Please reenter maximum job duration'
            })
        } else {
            commit({
                variables: {
                    input: {
                        workspacePath: data.fullPath,
                        maxJobDuration: parseInt(runSettings.maxJobDuration),
                        terraformVersion: runSettings.terraformVersion,
                        preventDestroyPlan: runSettings.preventDestroyPlan,
                        dependencyLockFileIgnored: dependencyLockFileIgnoredInput(runSettings.dependencyLockFileIgnored),
                    }
                },
                onCompleted: data => {
                    if (data.updateWorkspace.problems.length) {
                        setError({
                            severity: 'warning',
                            message: data.updateWorkspace.problems.map(problem => problem.message).join('; ')
                        })
                    } else if (!data.updateWorkspace.workspace) {
                        setError({
                            severity: 'error',
                            message: "Unexpected error occurred"
                        })
                    } else {
                        enqueueSnackbar('Settings updated', { variant: 'success' });
                        setDisableSave(true)
                    }
                },
                onError: error => {
                    setError({
                        severity: 'error',
                        message: `Unexpected error occurred: ${error.message}`
                    })
                }
            })
        }
    }

    const onChange = (data: RunSettings) => {
        setRunSettings(data)
        if (disableSave) {
            setDisableSave(false)
        }
        setError(undefined)
    }

    return (
        <Box>
            {error && <Alert sx={{ mb: 2 }} severity={error.severity}>
                {error.message}
            </Alert>}
            <SettingsSection section="runs" title="Run Settings" unmountOnExit={false}>
                <Box>
                    <MaxJobDurationSetting
                        fragmentRef={data}
                        data={runSettings.maxJobDuration}
                        onChange={(event: any) => onChange({ ...runSettings, maxJobDuration: event.target.value })
                        }
                    />
                    <TerraformCLIVersionSetting
                        data={runSettings.terraformVersion}
                        onChange={(event: any) => {
                            onChange({ ...runSettings, terraformVersion: event.target.value })
                        }}
                    />
                    <PreventDestroyRunSetting
                        data={runSettings.preventDestroyPlan}
                        onChange={(event: any) => {
                            onChange({ ...runSettings, preventDestroyPlan: event.target.checked })
                        }}
                    />
                    <DependencyLockFileSetting
                        namespacePath={data.fullPath}
                        setting={data.dependencyLockFileIgnored}
                        formData={runSettings.dependencyLockFileIgnored}
                        onChange={dependencyLockFileIgnored => onChange({ ...runSettings, dependencyLockFileIgnored })}
                    />
                    <Box>
                        <Button
                            size="small"
                            disabled={disableSave}
                            loading={isInFlight}
                            variant="outlined"
                            color="primary"
                            onClick={onUpdate}
                        >
                            Save changes
                        </Button>
                    </Box>
                </Box>
            </SettingsSection>
        </Box>
    );
}

export default WorkspaceRunSettings;
