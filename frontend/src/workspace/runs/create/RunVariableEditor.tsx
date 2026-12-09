import { Box, MenuItem, TextField, Typography } from '@mui/material';
import { useState } from 'react';
import { monoFontFamily } from '../../../common/DataTableCell';
import CopiedVariableChip from './CopiedVariableChip';
import EditableList, { ListItemDialog, upsertRow } from './EditableList';
import { blankVariableRow, RowError, rowError, RunVariableRow, VariableCategory, variableKeyError } from './runForm';

interface Props {
    variables: RunVariableRow[]
    errors: RowError<'key'>[]
    onChange: (variables: RunVariableRow[]) => void
}

const CATEGORY_LABELS = { terraform: 'Terraform', environment: 'Environment' } as const;

// Adds or edits one run variable. The category is picked here because both categories are listed together.
function RunVariableDialog({ variable, rows, onClose }: {
    variable: RunVariableRow
    rows: RunVariableRow[]
    onClose: (saved: RunVariableRow | null, keepOpen: boolean) => void
}) {
    const [edited, setEdited] = useState<RunVariableRow>(variable);
    // The key error is only shown once the key has been typed, so a new dialog doesn't open with an error.
    const [keyTouched, setKeyTouched] = useState(variable.key !== '');

    // Checked against the row being edited, which is a new row again after saving with "keep open".
    const isNew = !rows.some(row => row._id === edited._id);
    const keyError = variableKeyError(edited, rows.filter(row => row._id !== edited._id));

    return (
        <ListItemDialog
            title="Run Variable"
            description="Applies to this run only and overrides a workspace or group variable with the same key and category."
            isNew={isNew}
            saveDisabled={!!keyError}
            onCancel={() => onClose(null, false)}
            onSave={keepOpen => {
                onClose({ ...edited, key: edited.key.trim() }, keepOpen);
                // Staying open starts a new variable in the same category.
                setEdited({ ...blankVariableRow(), category: edited.category });
                setKeyTouched(false);
            }}
        >
            <TextField
                select
                label="Category"
                size="small"
                margin="normal"
                fullWidth
                value={edited.category}
                onChange={event => setEdited({ ...edited, category: event.target.value as VariableCategory })}
            >
                <MenuItem value="terraform">Terraform</MenuItem>
                <MenuItem value="environment">Environment</MenuItem>
            </TextField>
            <TextField
                label="Key"
                size="small"
                margin="normal"
                fullWidth
                autoFocus={isNew}
                autoComplete="off"
                value={edited.key}
                error={keyTouched && !!keyError}
                helperText={keyTouched ? keyError : undefined}
                onChange={event => {
                    setKeyTouched(true);
                    setEdited({ ...edited, key: event.target.value });
                }}
            />
            <TextField
                label="Value"
                size="small"
                margin="normal"
                rows={6}
                multiline
                fullWidth
                autoComplete="off"
                value={edited.value}
                onChange={event => setEdited({ ...edited, value: event.target.value })}
            />
        </ListItemDialog>
    );
}

// RunVariableEditor lists the run variables and adds or edits them in a dialog.
function RunVariableEditor({ variables, errors, onChange }: Props) {
    const [editing, setEditing] = useState<RunVariableRow | null>(null);

    // The source column is only added when a row has been copied, so it takes no space otherwise.
    const hasCopied = variables.some(v => v.copied !== undefined);

    return (
        <Box>
            <EditableList
                ariaLabel="run variables"
                columns={[{ label: 'Key' }, { label: 'Value' }, { label: 'Category' }, ...(hasCopied ? [{ label: 'Source' }] : [])]}
                emptyMessage="Add variables that apply to this run only. Workspace and group variables still apply."
                countLabel={`${variables.length} variable${variables.length === 1 ? '' : 's'}`}
                addLabel="Add Variable"
                onAdd={() => setEditing(blankVariableRow())}
                rows={variables.map((variable, index) => {
                    const error = rowError(errors, index, 'key');
                    return {
                        id: variable._id,
                        // The category is in the name, since the same key can be used once per category.
                        name: `${variable.category} variable ${variable.key}`,
                        onEdit: () => setEditing(variable),
                        onDelete: () => onChange(variables.filter(v => v._id !== variable._id)),
                        cells: [
                            {
                                primary: true,
                                content: <Box sx={{ wordBreak: 'break-word' }}>
                                    <Box sx={{ fontWeight: 'bold', fontFamily: monoFontFamily }}>{variable.key}</Box>
                                    {error && <Typography variant="caption" color="error">{error}</Typography>}
                                </Box>
                            },
                            {
                                label: 'Value',
                                content: <Box sx={{ wordBreak: 'break-word', fontFamily: monoFontFamily, whiteSpace: 'pre-wrap' }}>{variable.value}</Box>
                            },
                            { label: 'Category', content: CATEGORY_LABELS[variable.category] },
                            ...(hasCopied ? [{ label: 'Source', content: <CopiedVariableChip variable={variable} /> }] : []),
                        ]
                    };
                })}
            />
            {/* Keyed by the row, so each variable opened gets a fresh dialog. */}
            {editing && <RunVariableDialog
                key={editing._id}
                variable={editing}
                rows={variables}
                onClose={(saved, keepOpen) => {
                    if (saved) {
                        onChange(upsertRow(variables, saved));
                    }
                    if (!saved || !keepOpen) {
                        setEditing(null);
                    }
                }}
            />}
        </Box>
    );
}

export default RunVariableEditor
