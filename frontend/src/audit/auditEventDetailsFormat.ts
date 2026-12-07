import { shortID } from './AuditEventField';
import { words } from './auditEventSummary';

// The details' shape as the API returns it: every recorded field by its catalog name with a typed value. A value
// is one of the AuditEventDetailValue types, told apart by __typename.
export interface DetailValue {
    readonly __typename: string
    readonly string?: string
    readonly boolean?: boolean
    readonly integer?: number
    readonly time?: string
    readonly enum?: string
    readonly resourceType?: string
    readonly resourceId?: string
    readonly resource?: { readonly __typename: string, readonly [name: string]: unknown } | null
    readonly items?: readonly DetailValue[]
    readonly fields?: readonly DetailField[]
}

export interface DetailField {
    readonly name: string
    readonly value?: DetailValue | null
}

export interface DetailChange {
    readonly name: string
    readonly previous?: DetailValue | null
    readonly current?: DetailValue | null
    readonly summary: boolean
}

export interface Details {
    readonly fields: readonly DetailField[]
    readonly changes: readonly DetailChange[]
    readonly changedFields: readonly string[]
}

// AuditEventChange is one row of an event's before and after table. inRow also shows it in the event's row, for
// a field the catalog marks as summarizing the event.
export interface AuditEventChange {
    field: string
    from: string
    fromId?: string | null
    to: string
    toId?: string | null
    inRow?: boolean
}

// AuditEventDetailRow is one recorded value: kind says what sort of resource it names, resourceId is a
// reference's global ID, mono values are identifiers, and copy is the full value when the one shown is shortened.
// eventId links a reference to an audit event to that event's page.
export interface AuditEventDetailRow {
    label: string
    value: string
    kind?: string
    resourceId?: string | null
    mono?: boolean
    copy?: string
    eventId?: string | null
}

// AuditEventDetailList is a recorded list or object, shown as chips.
export interface AuditEventDetailList {
    label: string
    items: { value: string, resourceId?: string | null, mono?: boolean }[]
}

// AuditEventDetailsView is an event's details as the UI shows them, read from the recorded fields alone.
export interface AuditEventDetailsView {
    changes: AuditEventChange[]
    // changedFields names the fields an update changed. Their values aren't recorded.
    changedFields: string[]
    rows: AuditEventDetailRow[]
    lists: AuditEventDetailList[]
}

// formatBytes shows a size in the largest unit that keeps it at least 1, such as 2.4 MB.
export function formatBytes(bytes: number): string {
    const units = ['bytes', 'KB', 'MB', 'GB', 'TB'];
    let value = bytes;
    let unit = 0;
    while (value >= 1024 && unit < units.length - 1) {
        value /= 1024;
        unit++;
    }
    return unit === 0 ? `${value} ${value === 1 ? 'byte' : 'bytes'}` : `${value.toFixed(1)} ${units[unit]}`;
}

// The fields named for identifiers, which are shown in a monospace font.
const IDENTIFIER = /(_id|sha256|digest|fingerprint)$/;

// resourceName is the name a referenced resource is known by, for the types audit events reference that have one.
export function resourceName(resource: DetailValue['resource']): string | undefined {
    const name = resource?.username ?? resource?.resourcePath ?? resource?.fullPath ?? resource?.hostname ?? resource?.name;
    return typeof name === 'string' ? name : undefined;
}

// fieldLabel names a field by its catalog name, without the _id of a reference.
const fieldLabel = (name: string) => words(name.replace(/_ids?$/, ''));

// formatValue renders a value on one line. Nested objects keep their recorded names, which are often keys, such
// as a label's.
export function formatValue(name: string, value: DetailValue | null | undefined, formatTime: (time: string) => string): string {
    switch (value?.__typename) {
        case undefined:
            return 'None';
        case 'AuditEventStringValue':
            return value.string ?? '';
        case 'AuditEventBooleanValue':
            return value.boolean ? 'Yes' : 'No';
        case 'AuditEventIntegerValue':
            return name.endsWith('_bytes') ? formatBytes(value.integer ?? 0) : (value.integer ?? 0).toLocaleString();
        case 'AuditEventTimeValue':
            return value.time ? formatTime(value.time) : '';
        case 'AuditEventEnumValue':
            return words(value.enum ?? '');
        case 'AuditEventReferenceValue':
            return resourceName(value.resource) ?? shortID(value.resourceId ?? '');
        case 'AuditEventListValue':
            return (value.items ?? []).map(item => formatValue(name, item, formatTime)).join(', ');
        case 'AuditEventObjectValue':
            return (value.fields ?? []).map(field => `${field.name}=${formatValue(field.name, field.value, formatTime)}`).join(', ');
        default:
            return '';
    }
}

function referenceRow(label: string, value: DetailValue): AuditEventDetailRow {
    const name = resourceName(value.resource);
    const kind = words(value.resourceType ?? 'resource').toLowerCase();
    if (value.resourceType === 'audit_event') {
        return { label, value: shortID(value.resourceId ?? ''), kind: 'audit event', resourceId: value.resourceId, mono: true, eventId: value.resourceId };
    }
    return {
        label,
        value: name ?? shortID(value.resourceId ?? ''),
        kind: value.resource ? kind : `${kind} · not available`,
        resourceId: value.resourceId,
        mono: !name,
    };
}

// detailsView reads the recorded fields into the sections the UI shows: before and after changes, the names of
// changed fields, a row for each scalar, and chips for each list or object.
export function detailsView(details: Details, formatTime: (time: string) => string): AuditEventDetailsView {
    const view: AuditEventDetailsView = {
        changes: details.changes.map(change => ({
            field: fieldLabel(change.name),
            from: formatValue(change.name, change.previous, formatTime),
            fromId: change.previous?.__typename === 'AuditEventReferenceValue' ? change.previous.resourceId : null,
            to: formatValue(change.name, change.current, formatTime),
            toId: change.current?.__typename === 'AuditEventReferenceValue' ? change.current.resourceId : null,
            inRow: change.summary,
        })),
        changedFields: details.changedFields.map(words),
        rows: [],
        lists: [],
    };

    for (const { name, value } of details.fields) {
        const label = fieldLabel(name);
        switch (value?.__typename) {
            case 'AuditEventReferenceValue':
                view.rows.push(referenceRow(label, value));
                break;
            case 'AuditEventListValue':
                view.lists.push({
                    label,
                    items: (value.items ?? []).map(item => item.__typename === 'AuditEventReferenceValue'
                        ? { value: formatValue(name, item, formatTime), resourceId: item.resourceId, mono: !resourceName(item.resource) }
                        : { value: formatValue(name, item, formatTime), mono: IDENTIFIER.test(name) }),
                });
                break;
            case 'AuditEventObjectValue':
                view.lists.push({
                    label,
                    items: (value.fields ?? []).map(field => ({ value: `${field.name}: ${formatValue(field.name, field.value, formatTime)}` })),
                });
                break;
            case undefined:
                // A null, such as a setting inherited from a parent group, has no value to show.
                break;
            default: {
                const text = formatValue(name, value, formatTime);
                const mono = IDENTIFIER.test(name);
                // A long identifier, such as a digest, is shortened, with the full value behind the copy button.
                view.rows.push(mono && text.length > 16
                    ? { label, value: shortID(text), mono, copy: text }
                    : { label, value: text, mono });
            }
        }
    }
    return view;
}
