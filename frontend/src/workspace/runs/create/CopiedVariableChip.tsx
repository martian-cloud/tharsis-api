import { Chip, Tooltip } from '@mui/material';
import { isUnchangedCopy } from './existingConfig';
import { RunVariableRow } from './runForm';

interface Props {
    variable: RunVariableRow
}

// CopiedVariableChip shows whether a variable copied from the last applied run still has the copied key,
// value and category. Rows the user added themselves get an empty cell, so the column stays aligned.
function CopiedVariableChip({ variable }: Props) {
    if (variable.copied === undefined) {
        return <span />;
    }
    const edited = !isUnchangedCopy(variable);
    return (
        <Tooltip title={edited ? 'Copied from the last applied run, then changed' : 'Copied from the last applied run'}>
            <Chip
                size="small"
                variant="outlined"
                color={edited ? 'warning' : 'default'}
                label={edited ? 'Edited' : 'From last run'}
                sx={{ mt: 0.75, justifySelf: 'start' }}
            />
        </Tooltip>
    );
}

export default CopiedVariableChip
