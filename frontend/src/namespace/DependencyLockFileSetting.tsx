import { Box, Typography } from '@mui/material';
import { MutationError } from '../common/error';
import InheritableToggleSetting, { FormData } from '../common/InheritableToggleSetting';

interface Props {
    namespacePath: string
    setting: { inherited: boolean, namespacePath: string, value: boolean }
    formData: FormData
    onChange: (data: FormData) => void
    onSave?: () => void
    isSaving?: boolean
    error?: MutationError
}

// dependencyLockFileIgnoredInput is the mutation input for the form, which clears the value when it is inherited.
export function dependencyLockFileIgnoredInput(formData: FormData) {
    return { inherit: formData.inherit, ignored: formData.inherit ? null : formData.enabled };
}

// DependencyLockFileSetting is the run setting for whether plans ignore the workspace's dependency lock file.
function DependencyLockFileSetting(props: Props) {
    return (
        <Box sx={{ mb: 4 }}>
            <Typography variant="subtitle1" gutterBottom>Dependency Lock File</Typography>
            <InheritableToggleSetting
                {...props}
                toggleTitle="Ignore Dependency Lock File"
                inheritedLabel="Ignore dependency lock file inherited from group"
                description={<>
                    When enabled, plan runs ignore the workspace's dependency lock file (.terraform.lock.hcl). They use the lock file
                    committed with the configuration or module if there is one, and otherwise select the newest provider versions the
                    configuration allows. The lock file each run writes is still saved, and replaces the workspace's when the run is
                    applied. When disabled, the workspace's lock file is used even if the configuration or module includes one.
                </>}
            />
        </Box>
    );
}

export default DependencyLockFileSetting;
