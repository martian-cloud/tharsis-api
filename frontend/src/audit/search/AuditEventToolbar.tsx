import { Box, Button, MenuItem, TextField, Typography } from '@mui/material';
import { AdapterMoment } from '@mui/x-date-pickers/AdapterMoment';
import { DateTimePicker } from '@mui/x-date-pickers/DateTimePicker';
import { LocalizationProvider } from '@mui/x-date-pickers/LocalizationProvider';
import moment, { Moment } from 'moment';
import { ReactNode, useEffect, useState } from 'react';
import { AuditEventFilterState, TIME_WINDOWS, TimeWindow } from './AuditEventFilters';
import AuditEventSearchBar from './AuditEventSearchBar';

interface Props {
    value: AuditEventFilterState
    onChange: (value: AuditEventFilterState) => void
    // maxDays is the longest time range the view can search.
    maxDays: number
}

interface ToolbarProps extends Props {
    // actorGroupPath is the group whose service accounts the search bar's actor filter finds.
    actorGroupPath: string | null
    // descendantsLabel, when set, offers to leave out the namespace's descendants.
    descendantsLabel?: string
    // namespacePicker is a control for choosing the namespace, for views that can narrow by namespace.
    namespacePicker?: ReactNode
}

function CustomRange({ value, onChange, maxDays }: Props) {
    const rangeStart = value.customRange?.start;
    const rangeEnd = value.customRange?.end;
    const [start, setStart] = useState<Moment | null>(rangeStart ? moment(rangeStart) : null);
    const [end, setEnd] = useState<Moment | null>(rangeEnd ? moment(rangeEnd) : null);

    // A filter that sets the range itself, such as a request's, updates the pickers.
    useEffect(() => {
        setStart(rangeStart ? moment(rangeStart) : null);
        setEnd(rangeEnd ? moment(rangeEnd) : null);
    }, [rangeStart, rangeEnd]);

    const error = !start?.isValid() || !end?.isValid()
        ? 'Choose a start and an end'
        : !start.isBefore(end)
            ? 'The start must be before the end'
            : end.diff(start, 'days', true) > maxDays
                ? `The range can be at most ${maxDays} days`
                : null;

    // The range is searched only when it's applied, so picking a start and then an end doesn't search the range in
    // between.
    const applied = !!rangeStart && !!rangeEnd && !!start?.isSame(rangeStart) && !!end?.isSame(rangeEnd);
    const apply = () => {
        if (!error && start && end) {
            onChange({ ...value, timeWindow: 'custom', customRange: { start: start.toISOString(), end: end.toISOString() } });
        }
    };

    const pickerProps = { textField: { size: 'small' as const, sx: { width: 250 } } };

    return (
        <LocalizationProvider dateAdapter={AdapterMoment}>
            <Box sx={{ display: "flex", gap: 1, alignItems: "flex-start", flexWrap: "wrap", mt: 1 }}>
                <DateTimePicker label="From" value={start} onChange={setStart} slotProps={pickerProps} />
                <DateTimePicker label="To" value={end} onChange={setEnd} slotProps={pickerProps} />
                <Button variant="outlined" color="primary" onClick={apply} disabled={!!error || applied} sx={{ height: 40 }}>
                    Apply time range
                </Button>
                {error && <Typography variant="caption" color="error" sx={{ alignSelf: 'center' }}>{error}</Typography>}
            </Box>
        </LocalizationProvider>
    );
}

// AuditEventToolbar is the row above the timeline: the search bar, which sets every filter, the namespace for
// views that can choose one, and the time range.
function AuditEventToolbar({ value, onChange, maxDays, actorGroupPath, descendantsLabel, namespacePicker }: ToolbarProps) {
    const windows = TIME_WINDOWS.filter(w => w.days <= maxDays);

    return (
        <Box sx={{ display: "flex", flexDirection: "column", gap: 1 }}>
            <Box sx={{ display: "flex", flexWrap: "wrap", gap: 1.25, alignItems: "flex-start" }}>
                <AuditEventSearchBar value={value} onChange={onChange} actorGroupPath={actorGroupPath} descendantsLabel={descendantsLabel} />
                {namespacePicker && <Box sx={{ width: 240 }}>{namespacePicker}</Box>}
                <TextField
                    select
                    size="small"
                    label="Time"
                    value={value.timeWindow}
                    onChange={event => {
                        const timeWindow = event.target.value as TimeWindow;
                        // A custom range starts as the last 24 hours, so the view always has a range to search.
                        const customRange = timeWindow !== 'custom' ? null : value.customRange ??
                            { start: moment().subtract(1, 'day').toISOString(), end: moment().toISOString() };
                        onChange({ ...value, timeWindow, customRange });
                    }}
                    sx={{ minWidth: 170 }}
                >
                    {windows.map(w => <MenuItem key={w.value} value={w.value}>{w.label}</MenuItem>)}
                    <MenuItem value="custom">Custom range…</MenuItem>
                </TextField>
            </Box>
            {value.timeWindow === 'custom' && <CustomRange
                value={value}
                onChange={onChange}
                maxDays={maxDays}
            />}
        </Box>
    );
}

export default AuditEventToolbar;
