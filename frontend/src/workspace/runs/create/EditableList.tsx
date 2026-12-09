import DeleteIcon from '@mui/icons-material/CloseOutlined';
import EditIcon from '@mui/icons-material/EditOutlined';
import { Box, Button, Checkbox, Dialog, DialogActions, DialogContent, DialogTitle, FormControlLabel, Stack, Typography, useMediaQuery, useTheme } from '@mui/material';
import { ReactNode, useState } from 'react';
import { ResponsiveCell, ResponsiveColumn, ResponsiveRow, ResponsiveTable } from '../../../common/ResponsiveTable';

// The list and dialog shared by the run variables, target addresses and annotations.

const ACTION_BUTTON_SX = { minWidth: 40, padding: '2px' };

export interface EditableListRow {
    id: string
    cells: ResponsiveCell[]
    // Names the item in the edit and delete buttons for screen readers, for example "variable region".
    name: string
    onEdit: () => void
    onDelete: () => void
}

interface Props {
    ariaLabel: string
    columns: ResponsiveColumn[]
    rows: EditableListRow[]
    // Shown above the add button while the list is empty, when the section description isn't enough.
    emptyMessage?: string
    countLabel: string
    addLabel: string
    addDisabled?: boolean
    onAdd: () => void
}

// Outline only, with no background, so the list doesn't stand out from the page.
const OUTLINED_SX = { border: 1, borderColor: 'divider', borderRadius: 1 };

function EditableList({ ariaLabel, columns, rows, emptyMessage, countLabel, addLabel, addDisabled, onAdd }: Props) {
    if (rows.length === 0) {
        return (
            <Box sx={{ ...OUTLINED_SX, p: emptyMessage ? 4 : 2, display: 'flex', flexDirection: 'column', alignItems: 'center' }}>
                {emptyMessage && <Typography color="textSecondary" align="center" sx={{ mb: 2 }}>{emptyMessage}</Typography>}
                <Button variant="outlined" color="primary" disabled={addDisabled} onClick={onAdd}>{addLabel}</Button>
            </Box>
        );
    }

    return (
        <Box>
            <Box sx={{ ...OUTLINED_SX, p: 2, display: 'flex', alignItems: 'center', justifyContent: 'space-between' }}>
                <Typography variant="subtitle1">{countLabel}</Typography>
                <Button size="small" variant="outlined" color="secondary" disabled={addDisabled} onClick={onAdd}>{addLabel}</Button>
            </Box>
            <ResponsiveTable ariaLabel={ariaLabel} columns={[...columns, { label: '' }]}>
                {rows.map(row => <ResponsiveRow key={row.id} cells={[
                    ...row.cells,
                    {
                        align: 'right',
                        content: <Stack direction="row" spacing={1} sx={{ justifyContent: 'flex-end' }}>
                            <Button aria-label={`Edit ${row.name}`} sx={ACTION_BUTTON_SX} size="small" color="info" variant="outlined" onClick={row.onEdit}>
                                <EditIcon />
                            </Button>
                            <Button aria-label={`Delete ${row.name}`} sx={ACTION_BUTTON_SX} size="small" color="info" variant="outlined" onClick={row.onDelete}>
                                <DeleteIcon />
                            </Button>
                        </Stack>
                    }
                ]} />)}
            </ResponsiveTable>
        </Box>
    );
}

// ListItemDialog adds or edits one item of an EditableList. With "Keep open to add another", onSave is called
// and the dialog stays open for the caller to reset.
export function ListItemDialog({ title, description, isNew, saveDisabled, onCancel, onSave, children }: {
    title: string
    description?: string
    isNew: boolean
    saveDisabled: boolean
    onCancel: () => void
    onSave: (keepOpen: boolean) => void
    children: ReactNode
}) {
    const theme = useTheme();
    const fullScreen = useMediaQuery(theme.breakpoints.down('md'));
    const [keepOpen, setKeepOpen] = useState(false);

    return (
        <Dialog fullWidth maxWidth="md" fullScreen={fullScreen} open>
            <DialogTitle sx={{ pb: description ? 0 : undefined }}>{isNew ? 'Add' : 'Edit'} {title}</DialogTitle>
            {description && <Typography variant="body2" color="textSecondary" sx={{ px: 3 }}>{description}</Typography>}
            <DialogContent>{children}</DialogContent>
            <DialogActions sx={{ px: 3, justifyContent: isNew ? 'space-between' : 'flex-end' }}>
                {isNew && <FormControlLabel
                    control={<Checkbox color="secondary" checked={keepOpen} onChange={event => setKeepOpen(event.target.checked)} />}
                    label="Keep open to add another"
                />}
                <Stack direction="row" spacing={2}>
                    <Button color="inherit" onClick={onCancel}>Cancel</Button>
                    <Button variant="contained" disabled={saveDisabled} onClick={() => onSave(isNew && keepOpen)}>Save</Button>
                </Stack>
            </DialogActions>
        </Dialog>
    );
}

// Adds or replaces a saved item in a list of rows, by its _id.
export function upsertRow<T extends { _id: string }>(rows: T[], saved: T): T[] {
    return rows.some(row => row._id === saved._id) ? rows.map(row => row._id === saved._id ? saved : row) : [...rows, saved];
}

export default EditableList
