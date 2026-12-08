import { Box, ToggleButton, ToggleButtonGroup, Typography, alpha } from '@mui/material';
import graphql from 'babel-plugin-relay/macro';
import moment from 'moment';
import { useMemo, useState } from 'react';
import InfiniteScroll from 'react-infinite-scroll-component';
import { LoadMoreFn, useFragment } from 'react-relay/hooks';
import ListSkeleton from '../skeletons/ListSkeleton';
import { AuditEventUTCContext } from './auditEventTime';
import AuditEventListItem, { AuditEventTimeFormat, auditEventColumns } from './AuditEventListItem';
import { AuditEventListFragment_connection$data, AuditEventListFragment_connection$key } from './__generated__/AuditEventListFragment_connection.graphql';

export const AUDIT_EVENTS_PAGE_SIZE = 50;

interface Props {
    fragmentRef: AuditEventListFragment_connection$key
    loadNext: LoadMoreFn<any>
    hasNext: boolean
}

type EventNode = NonNullable<NonNullable<NonNullable<AuditEventListFragment_connection$data['edges']>[number]>['node']>;

interface Day {
    key: string
    label: string
    date: string
    events: EventNode[]
}

// dayLabel names a day relative to today: Today, Yesterday, a weekday within the last week, then its date. A
// UTC day is named by its date alone, since today depends on the viewer's time zone.
function dayLabel(day: moment.Moment, utc: boolean): { label: string, date: string } {
    if (utc) {
        return { label: day.format('MMM D, YYYY'), date: `${day.format('dddd')} UTC` };
    }

    const today = moment().startOf('day');
    const sameYear = day.isSame(today, 'year');
    const date = day.format(sameYear ? 'ddd, MMM D' : 'ddd, MMM D, YYYY');

    if (day.isSame(today, 'day')) {
        return { label: 'Today', date };
    }
    if (day.isSame(today.clone().subtract(1, 'day'), 'day')) {
        return { label: 'Yesterday', date };
    }
    if (day.isAfter(today.clone().subtract(7, 'days'))) {
        return { label: day.format('dddd'), date: day.format('MMM D') };
    }
    return { label: day.format(sameYear ? 'MMMM D' : 'MMMM D, YYYY'), date: day.format('dddd') };
}

// groupByDay groups consecutive events by the local or UTC day they occurred on. Events are listed in log order,
// which can differ slightly from occurred_at, so a day can rarely appear twice; each run of events is its own group.
function groupByDay(events: EventNode[], utc: boolean): Day[] {
    const days: Day[] = [];
    for (const event of events) {
        const day = (utc ? moment.utc(event.occurredAt) : moment(event.occurredAt)).startOf('day');
        const last = days[days.length - 1];
        if (last && last.key.startsWith(day.format('YYYY-MM-DD'))) {
            last.events.push(event);
            continue;
        }
        days.push({ key: `${day.format('YYYY-MM-DD')}:${days.length}`, ...dayLabel(day, utc), events: [event] });
    }
    return days;
}

const HEADING_SX = { fontWeight: 600, letterSpacing: '0.07em', textTransform: 'uppercase' } as const;

// AuditEventList is the audit event table: events newest first, grouped by the day they occurred on. Any number of
// events' cards can be open at once, so events can be compared side by side. Older events load as the page
// scrolls to the end of the table. Times are in the viewer's time zone, or in UTC, with or without the date, at the
// viewer's choice, and the cards of open events follow the table. Below its minimum width the table scrolls sideways.
function AuditEventList({ fragmentRef, loadNext, hasNext }: Props) {
    const [openIds, setOpenIds] = useState<ReadonlySet<string>>(new Set());
    const [timeFormat, setTimeFormat] = useState<AuditEventTimeFormat>('local');
    const utc = timeFormat !== 'local';

    const toggle = (id: string) => setOpenIds(current => {
        const next = new Set(current);
        if (!next.delete(id)) {
            next.add(id);
        }
        return next;
    });

    const data = useFragment<AuditEventListFragment_connection$key>(graphql`
        fragment AuditEventListFragment_connection on AuditEventConnection {
            edges {
                node {
                    id
                    occurredAt
                    ...AuditEventListItemFragment_event
                }
            }
        }
    `, fragmentRef);

    const days = useMemo(
        () => groupByDay((data.edges ?? []).flatMap(edge => edge?.node ? [edge.node] : []), utc),
        [data.edges, utc]
    );

    return (
        <Box component="section" aria-label="Audit events" sx={{ border: 1, borderColor: 'divider', borderRadius: 2, overflow: 'hidden' }}>
            <Box sx={{ overflowX: 'auto' }}>
                <Box sx={{ minWidth: timeFormat === 'utcFull' ? 980 : 900 }}>
                    <Box sx={{ display: 'grid', gridTemplateColumns: auditEventColumns(timeFormat), columnGap: 2, alignItems: 'center', px: 2, py: 0.75, minHeight: 44, borderBottom: 1, borderColor: 'divider' }}>
                        {[utc ? 'Time (UTC)' : 'Time', 'Actor', 'Event'].map(heading => (
                            <Typography key={heading} variant="caption" color="textSecondary" aria-hidden="true" sx={HEADING_SX}>{heading}</Typography>
                        ))}
                        {/* The namespace heading shares its cell, and the arrow column's, with the time zone toggle. */}
                        <Box sx={{ gridColumn: '4 / -1', display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 1 }}>
                            <Typography variant="caption" color="textSecondary" aria-hidden="true" sx={HEADING_SX}>Namespace</Typography>
                            <ToggleButtonGroup
                                size="small"
                                exclusive
                                value={timeFormat}
                                onChange={(_, value: AuditEventTimeFormat | null) => value && setTimeFormat(value)}
                                aria-label="Time zone"
                            >
                                {[['local', 'Local'], ['utc', 'UTC'], ['utcFull', 'Full UTC']].map(([value, label]) => (
                                    <ToggleButton key={value} value={value} sx={{ py: 0.25, px: 1, fontSize: 11, lineHeight: 1.5, textTransform: 'none' }}>{label}</ToggleButton>
                                ))}
                            </ToggleButtonGroup>
                        </Box>
                    </Box>
                    <AuditEventUTCContext.Provider value={utc}>
                        <InfiniteScroll
                            dataLength={data.edges?.length ?? 0}
                            next={() => loadNext(AUDIT_EVENTS_PAGE_SIZE)}
                            hasMore={hasNext}
                            loader={<Box sx={{ px: 2 }}><ListSkeleton rowCount={3} /></Box>}
                            style={{ overflow: 'visible' }}
                        >
                            {days.map((day, index) => {
                                const count = day.events.length;
                                // The oldest day may have more events on the next page.
                                const partial = hasNext && index === days.length - 1;
                                return (
                                    // The table's border closes the last day unless more are loading below it.
                                    <Box component="section" key={day.key} sx={hasNext ? undefined : { '&:last-of-type > ul': { borderBottom: 0 } }}>
                                        <Box sx={{ display: 'flex', alignItems: 'baseline', gap: 1.25, px: 2, py: 1.5, bgcolor: theme => alpha(theme.palette.common.black, 0.3), borderBottom: 1, borderColor: 'divider' }}>
                                            <Typography component="h2" variant="body2" sx={{ fontWeight: 600 }}>{day.label}</Typography>
                                            <Typography variant="body2" color="textSecondary">
                                                {day.date} · {count}{partial ? '+' : ''} {count === 1 && !partial ? 'event' : 'events'}
                                            </Typography>
                                        </Box>
                                        <Box component="ul" sx={{ m: 0, p: 0, borderBottom: 1, borderColor: 'divider' }}>
                                            {day.events.map(event => (
                                                <AuditEventListItem
                                                    key={event.id}
                                                    fragmentRef={event}
                                                    expanded={openIds.has(event.id)}
                                                    timeFormat={timeFormat}
                                                    onToggle={() => toggle(event.id)}
                                                />
                                            ))}
                                        </Box>
                                    </Box>
                                );
                            })}
                        </InfiniteScroll>
                    </AuditEventUTCContext.Provider>
                </Box>
            </Box>
        </Box>
    );
}

export default AuditEventList;
