import { Box, TextField, Typography } from '@mui/material';
import { useState } from 'react';
import { safeHref } from '../RunAnnotations';
import EditableList, { ListItemDialog, upsertRow } from './EditableList';
import { blankAnnotationRow, MAX_ANNOTATIONS, RowError, rowError, RunAnnotationRow, validateAnnotations } from './runForm';

interface Props {
    annotations: RunAnnotationRow[]
    errors: RowError<'key' | 'value'>[]
    onChange: (annotations: RunAnnotationRow[]) => void
}

// Adds or edits one annotation, checked by the same rules as the list.
function RunAnnotationDialog({ annotation, rows, onClose }: {
    annotation: RunAnnotationRow
    rows: RunAnnotationRow[]
    onClose: (saved: RunAnnotationRow | null, keepOpen: boolean) => void
}) {
    const [edited, setEdited] = useState<RunAnnotationRow>(annotation);
    const [touched, setTouched] = useState({ key: annotation.key !== '', value: annotation.value !== '' });

    const isNew = !rows.some(row => row._id === edited._id);
    const errors = validateAnnotations([edited]);
    // A new annotation that is still blank isn't reported by validateAnnotations, but can't be saved either.
    const blank = edited.key.trim() === '' && edited.value.trim() === '';
    const error = (field: 'key' | 'value') => touched[field] ? rowError(errors, 0, field) : undefined;
    const link = edited.link.trim();

    return (
        <ListItemDialog
            title="Annotation"
            description="A label saved on the run to show why it was created or where it came from, such as a ticket number with a link to it. It can't be changed after the run is created."
            isNew={isNew}
            saveDisabled={blank || errors.length > 0}
            onCancel={() => onClose(null, false)}
            onSave={keepOpen => {
                onClose({ ...edited, key: edited.key.trim(), link }, keepOpen);
                setEdited(blankAnnotationRow());
                setTouched({ key: false, value: false });
            }}
        >
            <TextField
                label="Key"
                placeholder="ticket"
                size="small"
                margin="normal"
                fullWidth
                autoFocus={isNew}
                autoComplete="off"
                value={edited.key}
                error={!!error('key')}
                helperText={error('key')}
                onChange={event => {
                    setTouched({ ...touched, key: true });
                    setEdited({ ...edited, key: event.target.value });
                }}
            />
            <TextField
                label="Value"
                placeholder="JIRA-123"
                size="small"
                margin="normal"
                fullWidth
                autoComplete="off"
                value={edited.value}
                error={!!error('value')}
                helperText={error('value')}
                onChange={event => {
                    setTouched({ ...touched, value: true });
                    setEdited({ ...edited, value: event.target.value });
                }}
            />
            <TextField
                label="Link (optional)"
                placeholder="https://…"
                size="small"
                margin="normal"
                fullWidth
                autoComplete="off"
                value={edited.link}
                // The run page only makes http(s) links clickable (safeHref in RunAnnotations), so other links are flagged.
                helperText={link && !safeHref(link) ? 'Only http and https links are clickable on the run page.' : undefined}
                onChange={event => setEdited({ ...edited, link: event.target.value })}
            />
        </ListItemDialog>
    );
}

// RunAnnotationEditor lists the annotations and adds or edits them in a dialog.
function RunAnnotationEditor({ annotations, errors, onChange }: Props) {
    const [editing, setEditing] = useState<RunAnnotationRow | null>(null);
    const full = annotations.length >= MAX_ANNOTATIONS;

    return (
        <Box>
            <EditableList
                ariaLabel="annotations"
                columns={[{ label: 'Key' }, { label: 'Value' }, { label: 'Link' }]}
                countLabel={`${annotations.length} of ${MAX_ANNOTATIONS} annotations`}
                addLabel="Add Annotation"
                addDisabled={full}
                onAdd={() => setEditing(blankAnnotationRow())}
                rows={annotations.map((annotation, index) => {
                    const rowErrors = [rowError(errors, index, 'key'), rowError(errors, index, 'value')].filter(Boolean);
                    return {
                        id: annotation._id,
                        name: `annotation ${annotation.key}`,
                        onEdit: () => setEditing(annotation),
                        onDelete: () => onChange(annotations.filter(a => a._id !== annotation._id)),
                        cells: [
                            {
                                primary: true,
                                content: <Box sx={{ wordBreak: 'break-word' }}>
                                    <Box sx={{ fontWeight: 'bold' }}>{annotation.key}</Box>
                                    {rowErrors.map(message => <Typography key={message} variant="caption" color="error" sx={{ display: 'block' }}>{message}</Typography>)}
                                </Box>
                            },
                            { label: 'Value', content: <Box sx={{ wordBreak: 'break-word' }}>{annotation.value}</Box> },
                            { label: 'Link', content: annotation.link.trim() ? <Box sx={{ wordBreak: 'break-all' }}>{annotation.link.trim()}</Box> : null },
                        ]
                    };
                })}
            />
            {editing && <RunAnnotationDialog
                key={editing._id}
                annotation={editing}
                rows={annotations}
                onClose={(saved, keepOpen) => {
                    if (saved) {
                        onChange(upsertRow(annotations, saved));
                    }
                    // Keeping it open stops at the maximum, since no more can be added.
                    if (!saved || !keepOpen || annotations.length + 1 >= MAX_ANNOTATIONS) {
                        setEditing(null);
                    }
                }}
            />}
        </Box>
    );
}

export default RunAnnotationEditor
