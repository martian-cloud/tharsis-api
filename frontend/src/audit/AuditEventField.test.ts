import { describe, expect, it } from 'vitest';
import { ipRangeError } from './AuditEventField';

describe('ipRangeError', () => {
    it('accepts IPv4 and IPv6 addresses and CIDR ranges', () => {
        for (const value of ['203.0.113.7', '0.0.0.0/0', '10.0.0.0/8', '2001:db8::1', '2001:db8::/32', '::ffff:192.0.2.1', '::/128']) {
            expect(ipRangeError(value), value).toBeUndefined();
        }
    });

    it('rejects anything else', () => {
        for (const value of ['not-an-ip', '256.1.1.1', '01.2.3.4', '1.2.3', '10.0.0.0/33', '10.0.0.0/08', '2001:db8::/129', '1.2.3.4/', '1.2.3.4/8/8', '2001:db8:::1', '']) {
            expect(ipRangeError(value), value).toBe(`"${value}" isn't an IP address or CIDR range`);
        }
    });
});
