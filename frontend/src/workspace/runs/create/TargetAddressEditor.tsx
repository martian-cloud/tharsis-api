import { Alert, Box, TextField, Typography } from '@mui/material';
import { useState } from 'react';
import { monoFontFamily } from '../../../common/DataTableCell';
import EditableList, { ListItemDialog } from './EditableList';
import { RowError, rowError, sanitizeTargetAddresses, splitTargetAddresses, TargetAddressRow, targetAddressesError, targetAddressRow } from './runForm';

interface Props {
    targets: TargetAddressRow[]
    errors: RowError<'address'>[]
    onChange: (targets: TargetAddressRow[]) => void
}

// Adds one or more target addresses, one per line, or edits one. Several addresses can be pasted at once.
function TargetAddressDialog({ target, others, onClose }: {
    // The row being edited, or null to add new ones.
    target: TargetAddressRow | null
    // Every other address in the list, used to reject a duplicate.
    others: TargetAddressRow[]
    onClose: (addresses: string[] | null, keepOpen: boolean) => void
}) {
    const [text, setText] = useState(target?.address ?? '');
    const [touched, setTouched] = useState(false);

    const addresses = target ? [text.trim()].filter(address => address !== '') : splitTargetAddresses(text);
    const error = targetAddressesError(addresses, others);

    return (
        <ListItemDialog
            title={target ? 'Target Address' : 'Target Addresses'}
            description="Enter the address of each resource or module to plan, for example module.network or aws_instance.web. Their dependencies are planned too."
            isNew={!target}
            saveDisabled={!!error}
            onCancel={() => onClose(null, false)}
            onSave={keepOpen => {
                onClose(addresses, keepOpen);
                setText('');
                setTouched(false);
            }}
        >
            <TextField
                label={target ? 'Address' : 'Addresses'}
                placeholder="module.example.aws_instance.web"
                size="small"
                margin="normal"
                fullWidth
                autoFocus
                autoComplete="off"
                multiline={!target}
                rows={target ? undefined : 6}
                value={text}
                error={touched && !!error}
                helperText={touched && error ? error : (target ? undefined : 'One address per line. Paste several to add them all at once.')}
                onChange={event => {
                    setTouched(true);
                    setText(event.target.value);
                }}
            />
        </ListItemDialog>
    );
}

// TargetAddressEditor lists the target addresses and adds or edits them in a dialog.
function TargetAddressEditor({ targets, errors, onChange }: Props) {
    // undefined when the dialog is closed, null to add, or the row being edited.
    const [editing, setEditing] = useState<TargetAddressRow | null | undefined>(undefined);
    const count = targets.length;

    return (
        <Box>
            <EditableList
                ariaLabel="target addresses"
                columns={[{ label: 'Address' }]}
                countLabel={`${count} target address${count === 1 ? '' : 'es'}`}
                addLabel="Add Target Address"
                onAdd={() => setEditing(null)}
                rows={targets.map((target, index) => {
                    const error = rowError(errors, index, 'address');
                    return {
                        id: target._id,
                        name: `target address ${target.address}`,
                        onEdit: () => setEditing(target),
                        onDelete: () => onChange(targets.filter(t => t._id !== target._id)),
                        cells: [{
                            primary: true,
                            content: <Box sx={{ wordBreak: 'break-word' }}>
                                <Box sx={{ fontFamily: monoFontFamily }}>{target.address}</Box>
                                {error && <Typography variant="caption" color="error">{error}</Typography>}
                            </Box>
                        }]
                    };
                })}
            />
            {/* Shown only once a target is set, so the risk is in view while it applies. */}
            {sanitizeTargetAddresses(targets).length > 0 && <Alert severity="warning" sx={{ mt: 1.5 }}>
                Targeted plans can miss related changes outside these resources.
            </Alert>}
            {editing !== undefined && <TargetAddressDialog
                key={editing?._id ?? 'new'}
                target={editing}
                others={targets.filter(t => t._id !== editing?._id)}
                onClose={(addresses, keepOpen) => {
                    if (addresses) {
                        onChange(editing
                            ? targets.map(t => t._id === editing._id ? { ...t, address: addresses[0] } : t)
                            : [...targets, ...addresses.map(address => targetAddressRow(address))]);
                    }
                    if (!addresses || !keepOpen) {
                        setEditing(undefined);
                    }
                }}
            />}
        </Box>
    );
}

export default TargetAddressEditor
