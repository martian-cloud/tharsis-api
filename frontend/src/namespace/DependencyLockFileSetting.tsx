import { Box, FormControlLabel, Radio, RadioGroup, Typography } from '@mui/material';
import { MutationError } from '../common/error';
import InheritableSetting, { FormData as InheritableFormData } from '../common/InheritableSetting';

export type DependencyLockFilePrecedence = 'configuration_first' | 'workspace_first' | 'configuration_only';

export type FormData = InheritableFormData<DependencyLockFilePrecedence>;

const DEFAULT_PRECEDENCE: DependencyLockFilePrecedence = 'configuration_first';

const OPTIONS: { value: DependencyLockFilePrecedence, label: string, description: string }[] = [
    {
        value: 'configuration_first',
        label: 'Configuration first',
        description: "Use the lock file included with the configuration or module. If there isn't one, use the workspace's.",
    },
    {
        value: 'workspace_first',
        label: 'Workspace first',
        description: "Use the workspace's lock file, even if the configuration or module includes one. If the workspace has none, use the included one.",
    },
    {
        value: 'configuration_only',
        label: 'Configuration only',
        description: "Never use the workspace's lock file. Use the included one, or select the newest provider versions the configuration allows.",
    },
];

// toKnownPrecedence falls back to the default for a value this UI doesn't know, such as Relay's future value.
function toKnownPrecedence(value: string): DependencyLockFilePrecedence {
    return OPTIONS.some(option => option.value === value) ? value as DependencyLockFilePrecedence : DEFAULT_PRECEDENCE;
}

function precedenceLabel(value: string): string {
    return OPTIONS.find(option => option.value === value)?.label ?? value;
}

interface Setting {
    inherited: boolean
    namespacePath: string
    value: string
}

// dependencyLockFilePrecedenceFormData is the form's starting state for a setting.
export function dependencyLockFilePrecedenceFormData(setting: Setting): FormData {
    return { inherit: setting.inherited, value: toKnownPrecedence(setting.value) };
}

// dependencyLockFilePrecedenceInput is the mutation input for the form, which clears the value when it is inherited.
export function dependencyLockFilePrecedenceInput(formData: FormData) {
    return { inherit: formData.inherit, precedence: formData.inherit ? null : formData.value };
}

interface Props {
    namespacePath: string
    setting: Setting
    formData: FormData
    onChange: (data: FormData) => void
    onSave?: () => void
    isSaving?: boolean
    error?: MutationError
}

// DependencyLockFileSetting is the run setting for which dependency lock file a plan starts from.
function DependencyLockFileSetting({ setting, ...props }: Props) {
    return (
        <Box sx={{ mb: 4 }}>
            <Typography variant="subtitle1" gutterBottom>Dependency Lock File</Typography>
            <InheritableSetting
                {...props}
                setting={{ ...setting, value: toKnownPrecedence(setting.value) }}
                title="Lock file precedence"
                inheritedLabel="Lock file precedence inherited from group"
                valueLabel={precedenceLabel}
                description={<>
                    Chooses which dependency lock file (.terraform.lock.hcl) a plan's terraform init starts from. The lock file
                    the plan ends with is saved, and becomes the workspace's when the run is applied.
                </>}
            >
                <RadioGroup
                    aria-label="Lock file precedence"
                    value={props.formData.value}
                    onChange={event => props.onChange({ ...props.formData, value: event.target.value as DependencyLockFilePrecedence })}
                >
                    {OPTIONS.map(option => (
                        <FormControlLabel
                            key={option.value}
                            value={option.value}
                            sx={{ alignItems: 'flex-start', mb: 1 }}
                            control={<Radio color="secondary" size="small" sx={{ pt: 0.25 }} />}
                            label={<Box>
                                <Typography variant="body2">{option.label}</Typography>
                                <Typography variant="caption" color="textSecondary">{option.description}</Typography>
                            </Box>}
                        />
                    ))}
                </RadioGroup>
            </InheritableSetting>
        </Box>
    );
}

export default DependencyLockFileSetting;
