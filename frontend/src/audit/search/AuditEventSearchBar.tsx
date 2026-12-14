import { SxProps, Theme } from '@mui/material';
import { useMemo } from 'react';
import { useRelayEnvironment } from 'react-relay/hooks';
import FilterableSearchBar from '../../common/search/FilterableSearchBar';
import { AuditEventFilterState } from './AuditEventFilters';
import { AUDIT_EVENT_SEARCH } from './auditEventQuery';
import { SearchContext } from './auditEventSearchFields';

interface Props {
    value: AuditEventFilterState
    onChange: (value: AuditEventFilterState) => void
    // actorGroupPath is the group whose service accounts the actor search finds; null searches users only.
    actorGroupPath: string | null
    // context is what the bar offers: the fields, and the values of its list fields.
    context: SearchContext
    // linkErrors say why filters in the URL weren't used. They show unless typed text has errors of its own.
    linkErrors: string[]
    sx?: SxProps<Theme>
}

// AuditEventSearchBar is the audit events view's only filter control besides the time range.
function AuditEventSearchBar({ value, onChange, actorGroupPath, context, linkErrors, sx }: Props) {
    const environment = useRelayEnvironment();
    const searchContext = useMemo(() => ({ ...context, actorGroupPath, environment }), [context, actorGroupPath, environment]);
    return <FilterableSearchBar
        config={AUDIT_EVENT_SEARCH}
        value={value}
        onChange={onChange}
        context={searchContext}
        placeholder="Search or filter events…"
        aria-label="Search or filter events"
        hintText="Or type key:value terms such as result:denied, or -type:job to exclude, and press Enter."
        errors={linkErrors}
        sx={sx}
    />;
}

export default AuditEventSearchBar;
