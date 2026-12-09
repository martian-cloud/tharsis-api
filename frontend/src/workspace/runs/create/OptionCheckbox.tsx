import HelpOutlineIcon from '@mui/icons-material/HelpOutlined';
import { Box, Checkbox, FormControlLabel, Tooltip } from '@mui/material';
import { useId } from 'react';

// Hides content on screen but keeps it for screen readers. The sizes are strings, because 1 in sx means 100%.
const VISUALLY_HIDDEN_SX = {
    position: 'absolute',
    width: '1px',
    height: '1px',
    overflow: 'hidden',
    clip: 'rect(0 0 0 0)',
    whiteSpace: 'nowrap'
} as const;

interface Props {
    label: string
    description: string
    checked: boolean
    disabled?: boolean
    // Shown in a tooltip while the option is disabled.
    disabledReason?: string
    onChange: (checked: boolean) => void
}

// A checkbox with its explanation in a tooltip on a help icon, so several fit on one row.
function OptionCheckbox({ label, description, checked, disabled, disabledReason, onChange }: Props) {
    const descriptionId = useId();
    const reason = disabled ? disabledReason : undefined;
    const explanation = reason ? `${description} ${reason}` : description;

    // A disabled checkbox gets no mouse events, so the tooltip is on a wrapper around it.
    const control = (
        <Box component="span" sx={{ mr: 0.5, ...(reason && { cursor: 'not-allowed' }) }}>
            <FormControlLabel
                sx={{ mr: 0 }}
                control={<Checkbox
                    checked={checked}
                    disabled={disabled}
                    slotProps={{ input: { 'aria-describedby': descriptionId } }}
                    onChange={e => onChange(e.target.checked)} />}
                label={label}
            />
        </Box>
    );

    return (
        <Box sx={{ display: 'flex', alignItems: 'center', minWidth: 0 }}>
            {reason ? <Tooltip title={reason} describeChild>{control}</Tooltip> : control}
            {/* The tooltip's text only exists while it is open, so screen readers get this copy. */}
            <Box component="span" id={descriptionId} sx={VISUALLY_HIDDEN_SX}>{explanation}</Box>
            <Tooltip title={explanation}>
                <HelpOutlineIcon
                    tabIndex={0}
                    aria-label={`About ${label}`}
                    sx={{
                        width: 16,
                        height: 16,
                        opacity: '40%',
                        transition: 'ease',
                        transitionDuration: '300ms',
                        ':hover, :focus-visible': { opacity: '100%' }
                    }} />
            </Tooltip>
        </Box>
    );
}

export default OptionCheckbox
