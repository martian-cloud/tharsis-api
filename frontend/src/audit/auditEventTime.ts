import moment from 'moment-timezone';
import { createContext, useContext, useMemo } from 'react';

// AuditEventUTCContext is whether the audit event views show times in UTC rather than the viewer's time zone. The
// event table's time format sets it, so an event's card follows the table.
export const AuditEventUTCContext = createContext(false);

// AuditEventTime reads times in the zone the event table shows: at converts a time to it, and clock is the time of
// day's format there, 24-hour in UTC as the table shows it.
export interface AuditEventTime {
    utc: boolean
    at: (time: moment.MomentInput) => moment.Moment
    clock: (seconds?: boolean) => string
}

export function useAuditEventTime(): AuditEventTime {
    const utc = useContext(AuditEventUTCContext);
    return useMemo(() => {
        const zone = utc ? 'UTC' : moment.tz.guess();
        return {
            utc,
            at: time => moment.tz(time, zone),
            clock: seconds => utc ? (seconds ? 'HH:mm:ss' : 'HH:mm') : (seconds ? 'h:mm:ss A' : 'h:mm A'),
        };
    }, [utc]);
}
