import { Box, Typography } from '@mui/material';
import { ReactNode } from 'react';

export function Mono({ children }: { children: ReactNode }) {
    return <Typography component="span" variant="inherit" sx={{ fontFamily: 'monospace' }}>{children}</Typography>;
}

// SectionLabel is the small uppercase heading over a section of an expanded audit event.
export function SectionLabel({ children, action }: { children: ReactNode, action?: ReactNode }) {
    return (
        <Box sx={{ display: "flex", justifyContent: "space-between", alignItems: "baseline", gap: 1, mb: 0.75 }}>
            <Typography variant="overline" color="textSecondary" sx={{ lineHeight: 1.5, letterSpacing: 1.1 }}>{children}</Typography>
            {action}
        </Box>
    );
}

// catalogValue shows an enum value as the event catalog writes it, which is how it appears in the event JSON.
export const catalogValue = (value: string) => value.toLowerCase();

// humanize turns a catalog name such as namespace_membership or previous_role_id into words.
export const humanize = (value: string) => {
    const words = value.replace(/[_.]/g, ' ').trim();
    return words.charAt(0).toUpperCase() + words.slice(1);
};

const UUID_PATTERN = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i;

export const isUUID = (value: string) => UUID_PATTERN.test(value);

// isGlobalID reports whether a value is a global ID: the URL-safe base64 of a model type code, an underscore and
// the record's ID.
function isGlobalID(value: string): boolean {
    if (!/^[A-Za-z0-9_-]+$/.test(value) || isUUID(value)) {
        return false;
    }
    try {
        const base64 = value.replace(/-/g, '+').replace(/_/g, '/');
        return /^[A-Z]{1,5}_./.test(atob(base64 + '='.repeat((4 - base64.length % 4) % 4)));
    } catch {
        return false;
    }
}

const isTRN = (value: string) => value.startsWith('trn:');

// filterIDError says why a value can't be an actor or target filter, which takes a global ID or a TRN, never a
// record's bare UUID. It is undefined for a value that can.
export function filterIDError(title: string, value: string): string | undefined {
    if (isTRN(value) || isGlobalID(value)) {
        return undefined;
    }
    return `${title} takes a global ID or TRN${isUUID(value) ? ', not a UUID' : ''}`;
}

// The longest request ID the API accepts.
const MAX_REQUEST_ID_LENGTH = 128;

// requestIDError says why a value can't be a request filter, or is undefined when it can.
export function requestIDError(value: string): string | undefined {
    return value.length > MAX_REQUEST_ID_LENGTH ? `A request ID is at most ${MAX_REQUEST_ID_LENGTH} characters` : undefined;
}

const IPV4_PATTERN = /^(25[0-5]|2[0-4]\d|1\d\d|[1-9]?\d)(\.(25[0-5]|2[0-4]\d|1\d\d|[1-9]?\d)){3}$/;

// isIPv6 reports whether a value is an IPv6 address, by whether the URL parser takes it as a host.
function isIPv6(value: string): boolean {
    if (!value.includes(':') || !/^[0-9a-fA-F:.]+$/.test(value)) {
        return false;
    }
    try {
        new URL(`http://[${value}]/`);
        return true;
    } catch {
        return false;
    }
}

// ipRangeError says why a value can't be an IP address filter, which takes an IPv4 or IPv6 address or a CIDR range,
// such as 203.0.113.7 or 2001:db8::/32. It is undefined for a value that can.
export function ipRangeError(value: string): string | undefined {
    const [address, prefix, extra] = value.split('/');
    const bits = IPV4_PATTERN.test(address) ? 32 : isIPv6(address) ? 128 : null;
    const validPrefix = prefix === undefined || (/^(0|[1-9]\d{0,2})$/.test(prefix) && Number(prefix) <= (bits ?? 0));
    return bits !== null && validPrefix && extra === undefined ? undefined : `"${value}" isn't an IP address or CIDR range`;
}

// targetLabel names an event's target as the event recorded it: a resource in a group by its full path, such as
// prod/payments/deployer, and any other resource by its name. It is null for a target recorded without a name.
export const targetLabel = (target: { name?: string | null, groupPath?: string | null }): string | null => {
    if (!target.name) {
        return null;
    }
    return target.groupPath ? `${target.groupPath}/${target.name}` : target.name;
};

// ParsedEvent is an event's canonical JSON, the source of the fields the API doesn't resolve separately.
export interface ParsedEvent {
    details?: Record<string, unknown>
}

// parseCanonicalJson parses an event's canonical JSON, or returns undefined when it isn't valid JSON.
export function parseCanonicalJson(canonicalJson: string): ParsedEvent | undefined {
    try {
        return JSON.parse(canonicalJson) as ParsedEvent;
    } catch {
        return undefined;
    }
}

// shortID shortens a long ID to its first and last characters, for display next to a copy button.
export const shortID = (value: string) => value.length > 16 ? `${value.slice(0, 8)}…${value.slice(-4)}` : value;
