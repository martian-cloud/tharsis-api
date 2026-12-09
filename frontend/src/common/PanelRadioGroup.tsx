import { Box, CircularProgress, SvgIconProps, SxProps, Theme, Tooltip, Typography } from '@mui/material';
import { darken } from '@mui/material/styles';
import { ComponentType, KeyboardEvent, useRef } from 'react';
import PanelButton from './PanelButton';

export interface PanelRadioOption<T extends string> {
    value: T
    title: string
    description: string
    icon: ComponentType<SvgIconProps>
    // When set, the option is shown dimmed with this reason in a tooltip, and can't be picked.
    disabledReason?: string
    // 'error' marks a destructive option in red.
    tone?: 'error'
    // Shows a spinner on the card.
    loading?: boolean
}

interface Props<T extends string> {
    label: string
    value: T | ''
    options: PanelRadioOption<T>[]
    onChange: (value: T) => void
    // Rows with the same number of columns line up. Defaults to the number of options.
    columns?: number
    sx?: SxProps<Theme>
}

const ARROW_STEPS: { [key: string]: number } = { ArrowRight: 1, ArrowDown: 1, ArrowLeft: -1, ArrowUp: -1 };

// PanelRadioGroup is a row of PanelButton cards that works as a radio group. Only the selected card, or the
// first when none is, is in the tab order. The arrow keys move the focus and Enter or Space picks a card; the
// arrow keys don't pick one, because picking can reset other parts of a form.
function PanelRadioGroup<T extends string>({ label, value, options, onChange, columns = options.length, sx }: Props<T>) {
    const cards = useRef<(HTMLDivElement | null)[]>([]);
    const selectedIndex = options.findIndex(option => option.value === value);
    const tabStop = selectedIndex >= 0 ? selectedIndex : 0;

    const pick = (option: PanelRadioOption<T>) => {
        if (!option.disabledReason) {
            onChange(option.value);
        }
    };

    const onKeyDown = (event: KeyboardEvent<HTMLDivElement>, index: number, option: PanelRadioOption<T>) => {
        if (event.key === 'Enter' || event.key === ' ') {
            event.preventDefault();
            pick(option);
            return;
        }
        const step = ARROW_STEPS[event.key];
        if (step) {
            event.preventDefault();
            cards.current[(index + step + options.length) % options.length]?.focus();
        }
    };

    return (
        <Box
            role="radiogroup"
            aria-label={label}
            sx={[
                { display: 'grid', gridTemplateColumns: { xs: '1fr', sm: `repeat(${columns}, minmax(0, 240px))` }, gap: 2 },
                ...(Array.isArray(sx) ? sx : [sx]),
            ]}
        >
            {options.map((option, index) => {
                const selected = option.value === value;
                const disabled = !!option.disabledReason;
                const error = option.tone === 'error';
                const card = (
                    <PanelButton
                        key={option.value}
                        ref={(element: HTMLDivElement | null) => { cards.current[index] = element; }}
                        role="radio"
                        aria-checked={selected}
                        aria-disabled={disabled || undefined}
                        aria-busy={option.loading || undefined}
                        tabIndex={index === tabStop ? 0 : -1}
                        selected={selected}
                        disabled={disabled}
                        onClick={() => pick(option)}
                        onKeyDown={event => onKeyDown(event, index, option)}
                        sx={[
                            {
                                minWidth: 0,
                                position: 'relative',
                                px: 1.5,
                                py: 1,
                                '&:focus-visible': { outline: 2, outlineColor: 'primary.main', outlineStyle: 'solid', outlineOffset: 2 }
                            },
                            disabled && { opacity: 0.5, cursor: 'not-allowed' },
                            selected && error && {
                                borderColor: 'error.main',
                                '&, &:hover': { backgroundColor: (theme: Theme) => darken(theme.palette.error.main, 0.8) }
                            },
                        ]}
                    >
                        {option.loading && <CircularProgress size={16} sx={{ position: 'absolute', top: 10, right: 10 }} />}
                        <Box sx={{ display: 'flex', alignItems: 'center', gap: 1 }}>
                            <option.icon fontSize="small" color={error ? 'error' : (selected ? 'primary' : 'action')} />
                            <Typography variant="subtitle1" color={error ? 'error' : undefined}>{option.title}</Typography>
                        </Box>
                        <Typography variant="caption" align="center" color="textSecondary">{option.description}</Typography>
                    </PanelButton>
                );
                return disabled ? <Tooltip key={option.value} title={option.disabledReason} describeChild>{card}</Tooltip> : card;
            })}
        </Box>
    );
}

export default PanelRadioGroup
