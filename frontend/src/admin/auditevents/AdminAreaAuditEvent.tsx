import { useParams } from 'react-router-dom';
import { shortID } from '../../audit/AuditEventField';
import AuditEventPage from '../../audit/AuditEventPage';
import { ALL_LOGS_MAX_DAYS } from '../../audit/search/AuditEventFilters';
import AdminAreaBreadcrumbs from '../AdminAreaBreadcrumbs';
import { ADMIN_AUDIT_EVENTS_PATH } from './AdminAreaAuditEvents';

// AdminAreaAuditEvent is one event's own page in the admin area, linked from the feed of every audit log.
function AdminAreaAuditEvent() {
    const eventId = useParams().eventId as string;
    return (
        <AuditEventPage
            eventId={eventId}
            breadcrumbs={<AdminAreaBreadcrumbs childRoutes={[
                { title: 'audit events', path: 'audit_events' },
                { title: shortID(eventId), path: encodeURIComponent(eventId) },
            ]} />}
            eventsPath={ADMIN_AUDIT_EVENTS_PATH}
            namespacePath={null}
            maxDays={ALL_LOGS_MAX_DAYS}
        />
    );
}

export default AdminAreaAuditEvent;
