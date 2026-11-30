import { Box, Typography } from '@mui/material';
import graphql from 'babel-plugin-relay/macro';
import { useSnackbar } from 'notistack';
import { Fragment, useState } from 'react';
import { useMutation } from 'react-relay/hooks';
import { AuditEventActorPIIDecryptMutation } from './__generated__/AuditEventActorPIIDecryptMutation.graphql';

// ActorPII is a user actor's personal data as recorded with the event.
export interface ActorPII {
    username?: string | null
    email?: string | null
    ip?: string | null
    userAgent?: string | null
}

// ActorPIIState is the state of a Show personal data press: the decrypted data, null when the event recorded none
// or the user's data has been erased. A failed press goes back to idle, so it can be retried.
export type ActorPIIState =
    | { status: 'idle' }
    | { status: 'decrypting' }
    | { status: 'done', pii: ActorPII | null };

// Events never return their actor's personal data: reading it is an explicit action for one event, which only
// system admins in admin mode can take. The mutation changes nothing.
const decryptMutation = graphql`
    mutation AuditEventActorPIIDecryptMutation($input: DecryptAuditEventActorPIIInput!) {
        decryptAuditEventActorPii(input: $input) {
            actorPii {
                username
                email
                ip
                userAgent
            }
            problems {
                message
            }
        }
    }
`;

// useAuditEventActorPII decrypts the personal data recorded with an event's user actor on request, reporting a
// failure, or that there's nothing to show, in a snackbar.
export function useAuditEventActorPII(eventId: string): [ActorPIIState, () => void] {
    const [commitDecrypt] = useMutation<AuditEventActorPIIDecryptMutation>(decryptMutation);
    const [state, setState] = useState<ActorPIIState>({ status: 'idle' });
    const { enqueueSnackbar } = useSnackbar();

    const fail = (message: string) => {
        setState({ status: 'idle' });
        enqueueSnackbar(`Failed to show personal data: ${message}`, { variant: 'error' });
    };

    const decrypt = () => {
        setState({ status: 'decrypting' });
        commitDecrypt({
            variables: { input: { id: eventId } },
            onCompleted: response => {
                const { actorPii, problems } = response.decryptAuditEventActorPii;
                if (problems.length) {
                    fail(problems.map(problem => problem.message).join('; '));
                    return;
                }
                const pii = actorPii ?? null;
                if (!pii?.username && !pii?.email && !pii?.ip && !pii?.userAgent) {
                    enqueueSnackbar('No personal data was recorded, or it has been erased', { variant: 'info' });
                }
                setState({ status: 'done', pii });
            },
            onError: err => fail(err.message),
        });
    };

    return [state, decrypt];
}

// AuditEventActorPIIControl shows, under a user actor, the username and email recorded with the event once the
// card's menu has decrypted them. They're shown only for a deleted user: a user who still exists is already named
// by their current identity. The IP and user agent recorded with them belong to the request, so the card shows
// them there.
function AuditEventActorPIIControl({ state, userExists }: { state: ActorPIIState, userExists: boolean }) {
    if (state.status !== 'done' || userExists) {
        return null;
    }

    const rows = [['Username', state.pii?.username], ['Email', state.pii?.email]].filter((row): row is [string, string] => !!row[1]);
    if (rows.length === 0) {
        return null;
    }

    return (
        <Box component="dd" aria-label="Recorded personal data" sx={{ m: 0, mt: 0.75, ml: 3, pl: 1, borderLeft: 2, borderColor: 'divider', display: 'grid', gridTemplateColumns: 'auto minmax(0, 1fr)', gap: '2px 10px' }}>
            {rows.map(([label, value]) => <Fragment key={label}>
                <Typography variant="caption" color="textSecondary">{label}</Typography>
                <Typography variant="caption" sx={{ overflowWrap: 'anywhere' }}>{value}</Typography>
            </Fragment>)}
        </Box>
    );
}

export default AuditEventActorPIIControl;
