import { describe, expect, it } from 'vitest';
import { targetPath } from './auditEventLinks';

describe('targetPath', () => {
    it('links a workspace resource by the event\'s workspace, which it doesn\'t name', () => {
        expect(targetPath({ __typename: 'Run', id: 'R_1' }, 'acme/api', false)).toBe('/groups/acme/api/-/runs/R_1');
        expect(targetPath({ __typename: 'Run', id: 'R_1' }, null, false)).toBeNull();
    });

    it('links a shared runner to the admin area only for an admin', () => {
        const runner = { __typename: 'Runner', id: 'RNR_1', type: 'shared' };
        expect(targetPath(runner, null, true)).toBe('/admin/runners/RNR_1');
        expect(targetPath(runner, null, false)).toBeNull();
        expect(targetPath({ ...runner, type: 'group', groupPath: 'acme' }, null, false)).toBe('/groups/acme/-/runners/RNR_1');
    });
});
