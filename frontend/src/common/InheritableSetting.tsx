import { ReactNode, useMemo } from 'react';
import { Alert, Box, Button, Checkbox, Chip, FormControlLabel, Paper, Typography } from '@mui/material';
import { MutationError } from './error';
import Link from '../routes/Link';

export interface FormData<T> {
    inherit: boolean;
    value: T;
}

interface Setting<T> {
    inherited: boolean;
    namespacePath: string;
    value: T;
}

interface Props<T> {
    namespacePath: string;
    setting: Setting<T>;
    formData: FormData<T>;
    onChange: (data: FormData<T>) => void;
    // Without onSave there is no Save button, for a setting that is saved with the rest of its form.
    onSave?: () => void;
    isSaving?: boolean;
    error?: MutationError;
    title: string;
    inheritedLabel: string;
    inheritedLinkTo?: string;
    description?: ReactNode;
    // valueLabel names a value on the inherited setting's chip.
    valueLabel: (value: T) => string;
    // children edit formData.value when the setting isn't inherited.
    children: ReactNode;
}

// InheritableSetting is a namespace setting that is either inherited from the parent group or set directly.
function InheritableSetting<T>({
    namespacePath,
    setting,
    formData,
    onChange,
    onSave,
    isSaving,
    error,
    title,
    inheritedLabel,
    inheritedLinkTo,
    description,
    valueLabel,
    children
}: Props<T>) {
    // A root namespace has no parent to inherit from.
    const showInherit = namespacePath.includes('/');

    const noChanges = useMemo(
        () => setting.inherited === formData.inherit && setting.value === formData.value,
        [setting, formData]
    );

    // Snap the value to the inherited one so the form never shows a value that saving wouldn't keep.
    const onInheritChanged = (inherit: boolean) => {
        onChange({ inherit, value: inherit ? setting.value : formData.value });
    };

    return (
        <Box>
            {error && <Alert sx={{ mb: 2 }} severity={error.severity}>
                {error.message}
            </Alert>}
            {description && <Typography
                sx={{ mb: 1, pr: 8 }}
                variant="body2"
                color="textSecondary"
            >
                {description}
            </Typography>}
            {showInherit && <Box sx={{ mt: description ? 2 : 0, mb: 2 }}>
                <FormControlLabel
                    control={
                        <Checkbox
                            color="secondary"
                            checked={formData.inherit}
                            onChange={event => onInheritChanged(event.target.checked)}
                        />
                    }
                    label="Inherit from parent group"
                />
                {formData.inherit && setting.inherited && <Paper sx={{ p: 2 }}>
                    <Box
                        sx={{
                            display: "flex",
                            gap: 0.5
                        }}>
                        <Typography variant="body2" color="textSecondary">{inheritedLabel}</Typography>
                        <Link
                            to={inheritedLinkTo ?? `/groups/${setting.namespacePath}`}
                            variant="body2" color="secondary">
                            {setting.namespacePath}
                        </Link>
                    </Box>
                    <Chip
                        sx={{ mt: 2 }}
                        size="xs"
                        color="info"
                        label={valueLabel(setting.value)}
                        variant="outlined"
                    />
                </Paper>}
            </Box>}
            {!formData.inherit && <Box sx={{ mt: 2 }}>
                <Typography variant="subtitle1" sx={{ mb: 1 }}>{title}</Typography>
                {children}
            </Box>}
            {onSave && <Box>
                <Button
                    sx={{ mt: 2 }}
                    size="small"
                    disabled={noChanges}
                    loading={isSaving}
                    variant="outlined"
                    color="primary"
                    onClick={onSave}
                >
                    Save changes
                </Button>
            </Box>}
        </Box>
    );
}

export default InheritableSetting;
