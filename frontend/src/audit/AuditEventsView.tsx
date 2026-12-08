import { Alert, Box, Button, CircularProgress, Typography } from '@mui/material';
import { ReactNode, Suspense, useMemo } from 'react';
import { AuditEventViewContext, hasFilters, timeRangePhrase, useAuditEventView } from './search/AuditEventFilters';
import { AuditEventsPathContext } from './auditEventLinks';
import AuditEventToolbar from './search/AuditEventToolbar';
import { AuditEventSearch } from './search/useAuditEventSearch';

interface Props {
    breadcrumbs: ReactNode
    description: string
    // search is the page's filters, from useAuditEventSearch.
    search: AuditEventSearch
    // children is the timeline. Its first query suspends to the view's boundary under the heading.
    children: ReactNode
}

// AuditEventsView lays out an audit event page: its heading, the toolbar, whose search bar sets every filter, and
// the timeline. Both the namespace tab and the admin feed use it.
function AuditEventsView({ breadcrumbs, description, search, children }: Props) {
    const { filters, setFilters, view: { namespacePath, maxDays, eventsPath } } = search;
    const view = useMemo(
        () => ({ filters, setFilters, namespacePath, maxDays }),
        [filters, setFilters, namespacePath, maxDays]
    );

    return (
        <AuditEventViewContext.Provider value={view}>
            <AuditEventsPathContext.Provider value={eventsPath}>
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
                            onChange={setFilters}
                            maxDays={maxDays}
                            actorGroupPath={search.view.actorGroupPath}
                            context={search.context}
                            linkErrors={search.errors}
                        />
                        {children}
                    </Suspense>
                </Box>
            </AuditEventsPathContext.Provider>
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
