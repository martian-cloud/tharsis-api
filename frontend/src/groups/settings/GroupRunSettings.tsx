import { Box } from '@mui/material';
import graphql from 'babel-plugin-relay/macro';
import { useSnackbar } from 'notistack';
import { useState } from 'react';
import { useFragment, useMutation } from 'react-relay/hooks';
import { MutationError } from '../../common/error';
import { FormData } from '../../common/InheritableToggleSetting';
import SettingsSection from '../../common/SettingsSection';
import DependencyLockFileSetting, { dependencyLockFileIgnoredInput } from '../../namespace/DependencyLockFileSetting';
import { GroupRunSettingsFragment_group$key } from './__generated__/GroupRunSettingsFragment_group.graphql';
import { GroupRunSettingsUpdateMutation } from './__generated__/GroupRunSettingsUpdateMutation.graphql';

interface Props {
    fragmentRef: GroupRunSettingsFragment_group$key
}

function GroupRunSettings({ fragmentRef }: Props) {
    const { enqueueSnackbar } = useSnackbar();
    const [error, setError] = useState<MutationError>();

    const data = useFragment<GroupRunSettingsFragment_group$key>(graphql`
        fragment GroupRunSettingsFragment_group on Group {
            fullPath
            dependencyLockFileIgnored {
                inherited
                namespacePath
                value
            }
        }
    `, fragmentRef);

    const [commit, isInFlight] = useMutation<GroupRunSettingsUpdateMutation>(graphql`
        mutation GroupRunSettingsUpdateMutation($input: UpdateGroupInput!) {
            updateGroup(input: $input) {
                group {
                    ...GroupRunSettingsFragment_group
                }
                problems {
                    message
                    field
                    type
                }
            }
        }
    `);

    const setting = data.dependencyLockFileIgnored;
    const [formData, setFormData] = useState<FormData>({ inherit: setting.inherited, enabled: setting.value });

    const onSave = () => {
        commit({
            variables: { input: { groupPath: data.fullPath, dependencyLockFileIgnored: dependencyLockFileIgnoredInput(formData) } },
            onCompleted: response => {
                const { problems, group } = response.updateGroup;
                if (problems.length) {
                    setError({ severity: 'warning', message: problems.map(problem => problem.message).join('; ') });
                } else if (!group) {
                    setError({ severity: 'error', message: 'Unexpected error occurred' });
                } else {
                    setError(undefined);
                    enqueueSnackbar('Settings updated', { variant: 'success' });
                }
            },
            onError: err => setError({ severity: 'error', message: `Unexpected error occurred: ${err.message}` }),
        });
    };

    return (
        <Box>
            <SettingsSection section="runs" title="Run Settings">
                <DependencyLockFileSetting
                    namespacePath={data.fullPath}
                    setting={setting}
                    formData={formData}
                    onChange={setFormData}
                    onSave={onSave}
                    isSaving={isInFlight}
                    error={error}
                />
            </SettingsSection>
        </Box>
    );
}

export default GroupRunSettings;
