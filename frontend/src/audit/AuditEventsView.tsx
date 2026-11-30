import { Alert, Box, Button, CircularProgress, Typography } from '@mui/material';
import { ReactNode, Suspense, useMemo } from 'react';
import { AuditEventFilterState, AuditEventViewContext, hasFilters, timeRangePhrase, useAuditEventView } from './search/AuditEventFilters';
import AuditEventToolbar from './search/AuditEventToolbar';

interface Props {
    breadcrumbs: ReactNode
    description: string
    filters: AuditEventFilterState
    onFiltersChange: (filters: AuditEventFilterState) => void
    // namespacePath is the namespace the view reads, or null for every log.
    namespacePath: string | null
    // maxDays is the longest time range the view can search.
    maxDays: number
    // namespacePicker is a control for choosing the namespace, for views that can narrow by namespace.
    namespacePicker?: ReactNode
    // descendantsLabel, when set, offers to leave out the namespace's descendants, labelled with it.
    descendantsLabel?: string
    // actorGroupPath is the group whose service accounts the actor filter can find; null finds users only.
    actorGroupPath: string | null
    // children is the timeline. Its first query, like the toolbar's action catalog, suspends to the view's
    // boundary under the heading.
    children: ReactNode
}

// AuditEventsView lays out an audit event page: its heading, the toolbar, whose search bar sets every filter, and
// the timeline. Both the namespace tab and the admin feed use it.
function AuditEventsView({ breadcrumbs, description, filters, onFiltersChange, namespacePath, maxDays, namespacePicker, descendantsLabel, actorGroupPath, children }: Props) {
    const view = useMemo(
        () => ({ filters, setFilters: onFiltersChange, namespacePath, maxDays }),
        [filters, onFiltersChange, namespacePath, maxDays]
    );

    return (
        <AuditEventViewContext.Provider value={view}>
            <Box sx={{ display: "flex", flexDirection: "column", gap: 2 }}>
                {breadcrumbs}
                <Box sx={{ maxWidth: 760 }}>
                    <Typography variant="h5" gutterBottom>Audit Events</Typography>
                    <Typography variant="body2" color="textSecondary">{description}</Typography>
                </Box>
                {/* The page's own boundary shows its spinner as soon as it's navigated to. Navigations are
                    transitions, so suspending to the details page's boundary would keep the previous page up. */}
                <Suspense fallback={<Box sx={{ display: 'flex', justifyContent: 'center', py: 6 }}><CircularProgress /></Box>}>
                    <AuditEventToolbar
                        value={filters}
                        onChange={onFiltersChange}
                        maxDays={maxDays}
                        actorGroupPath={actorGroupPath}
                        descendantsLabel={descendantsLabel}
                        namespacePicker={namespacePicker}
                    />
                    {children}
                </Suspense>
            </Box>
        </AuditEventViewContext.Provider>
    );
}

interface AuditEventResultsProps {
    isRefreshing: boolean
    error: string | null
    // empty is set when the shown results have no events.
    empty: boolean
    onClearFilters: () => void
    // children is the list of events, shown unless the results are empty.
    children: ReactNode
}

// AuditEventResults shows a page's results while useAuditEventsRefetch keeps them in step with the filters: dimmed
// while newer ones load, under the error when the API rejected the newer ones. Empty results that are being
// replaced show a spinner, since the empty message describes the new filters, not the ones the results are for.
export function AuditEventResults({ isRefreshing, error, empty, onClearFilters, children }: AuditEventResultsProps) {
    return (
        <Box sx={{ display: "flex", flexDirection: "column", gap: 2 }}>
            {error && <Alert severity="error">{error}</Alert>}
            {empty
                ? isRefreshing
                    ? <Box sx={{ display: 'flex', justifyContent: 'center', py: 6 }}><CircularProgress /></Box>
                    : <AuditEventsEmpty onClearFilters={onClearFilters} />
                : <Box sx={isRefreshing ? { opacity: 0.5 } : undefined}>{children}</Box>}
        </Box>
    );
}

// AuditEventsEmpty is shown when the search finds no events. Without filters there is nothing to clear, so it
// says the time range had no events and points further back.
function AuditEventsEmpty({ onClearFilters }: { onClearFilters: () => void }) {
    const view = useAuditEventView();
    const filtered = !!view && hasFilters(view.filters);
    const range = view ? timeRangePhrase(view.filters) : '';

    return (
        <Box sx={{ border: 1, borderStyle: 'dashed', borderColor: 'divider', borderRadius: 1.5, p: 4, textAlign: 'center' }}>
            <Typography gutterBottom>
                {filtered ? 'No events match these filters' : 'No audit events'}{range && ` ${range}`}
            </Typography>
            <Typography variant="body2" color="textSecondary" sx={{ mb: filtered ? 1.75 : 0 }}>
                {filtered
                    ? 'Older events may still match. Choose a longer time range or clear a filter.'
                    : 'Events appear once they are sequenced, usually within seconds of the action. Choose a longer time range to look further back.'}
            </Typography>
            {filtered && <Button size="small" variant="outlined" color="inherit" onClick={onClearFilters}>Clear filters</Button>}
        </Box>
    );
}

export default AuditEventsView;
