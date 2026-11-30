import ExpandMoreIcon from '@mui/icons-material/ExpandMore';
import FailedIcon from '@mui/icons-material/GppBadOutlined';
import VerifiedIcon from '@mui/icons-material/GppGoodOutlined';
import PendingIcon from '@mui/icons-material/ScheduleOutlined';
import CheckpointedIcon from '@mui/icons-material/VerifiedUserOutlined';
import { Box, Button, ButtonBase, Typography } from '@mui/material';
import graphql from 'babel-plugin-relay/macro';
import { useState } from 'react';
import { useMutation } from 'react-relay/hooks';
import CopyButton from '../common/CopyButton';
import { Mono } from './AuditEventField';
import AuditLogLabel from './AuditLogLabel';
import { useAuditEventTime } from './auditEventTime';
import { AuditEventListItemFragment_event$data } from './__generated__/AuditEventListItemFragment_event.graphql';
import { AuditEventProofVerifyMutation } from './__generated__/AuditEventProofVerifyMutation.graphql';

// CheckpointStatus is whether an event is in its log's latest signed checkpoint, so its inclusion can be proven,
// or waits for the next one. It is unknown when the caller can't view the event's log.
type CheckpointStatus = 'checkpointed' | 'pending' | 'unknown';

const CHECKPOINT_LABELS: Record<CheckpointStatus, string> = {
    checkpointed: 'In a signed checkpoint',
    pending: 'Awaiting checkpoint',
    unknown: 'Checkpoint status unavailable',
};

// checkpointStatus reads an event's checkpoint status from its log: a checkpoint covers every position below its
// size.
function checkpointStatus(data: AuditEventListItemFragment_event$data): CheckpointStatus {
    if (!data.auditLog) {
        return 'unknown';
    }
    return data.logIndex < data.auditLog.publishedSize ? 'checkpointed' : 'pending';
}

// VerificationResult is the server's check of the event against its log's latest signed checkpoint.
interface VerificationResult {
    verified: boolean
    // failure says why the event doesn't verify.
    failure?: string | null
    treeSize: number
    signedAt?: string | null
}

// Verification is the result of the last Verify proof press: the server's result, or why there is none, as when the
// caller can't read the log.
type Verification =
    | { status: 'idle' }
    | { status: 'done', result: VerificationResult }
    | { status: 'unavailable', message: string };

// The mutation changes nothing; each call checks the event afresh.
const verifyMutation = graphql`
    mutation AuditEventProofVerifyMutation($input: VerifyAuditEventInput!) {
        verifyAuditEvent(input: $input) {
            verification {
                verified
                failure
                treeSize
                signedAt
            }
            problems {
                message
            }
        }
    }
`;

// AuditEventProof is the event's place in its verifiable log, folded under its checkpoint status. Verify proof has
// the server check the event against the log's latest signed checkpoint, which catches an event row, tile or
// checkpoint changed after it was published. Independent proof, which doesn't rest on the server's word, is
// verified with the gRPC AuditLogs proofs.
function AuditEventProof({ data }: { data: AuditEventListItemFragment_event$data }) {
    const [commitVerify, verifying] = useMutation<AuditEventProofVerifyMutation>(verifyMutation);
    const [open, setOpen] = useState(false);
    const [verification, setVerification] = useState<Verification>({ status: 'idle' });
    const checkpoint = checkpointStatus(data);
    const { at, clock } = useAuditEventTime();

    const verify = () => {
        commitVerify({
            variables: { input: { id: data.id } },
            onCompleted: response => {
                const { verification, problems } = response.verifyAuditEvent;
                if (problems.length) {
                    setVerification({ status: 'unavailable', message: `The event couldn't be verified: ${problems.map(problem => problem.message).join('; ')}` });
                } else if (!verification) {
                    setVerification({ status: 'unavailable', message: 'No signed checkpoint covers this event yet.' });
                } else {
                    setVerification({ status: 'done', result: verification });
                }
            },
            onError: err => setVerification({ status: 'unavailable', message: `The event couldn't be verified: ${err.message}` }),
        });
    };

    return (
        <Box sx={{ mt: 2, pt: 1.5, borderTop: 1, borderColor: 'divider' }}>
            <ButtonBase
                aria-expanded={open}
                onClick={() => setOpen(open => !open)}
                sx={{ width: '100%', display: 'flex', justifyContent: 'space-between', gap: 1, textAlign: 'left', borderRadius: 0.5 }}
            >
                <Box component="span" sx={{ display: 'flex', alignItems: 'center', gap: 0.75 }}>
                    {checkpoint === 'checkpointed'
                        ? <CheckpointedIcon sx={{ fontSize: 15, color: 'success.main' }} />
                        : <PendingIcon sx={{ fontSize: 15, color: 'text.secondary' }} />}
                    <Typography variant="body2" component="span" color={checkpoint === 'checkpointed' ? 'textPrimary' : 'textSecondary'}>
                        {CHECKPOINT_LABELS[checkpoint]}
                    </Typography>
                </Box>
                <Typography variant="caption" component="span" color="textSecondary" sx={{ display: 'flex', alignItems: 'center', flexShrink: 0 }}>
                    {open ? 'Hide' : 'Proof'}
                    <ExpandMoreIcon sx={{ fontSize: 16, transform: open ? 'rotate(180deg)' : 'none' }} />
                </Typography>
            </ButtonBase>
            {open && <>
                <Box sx={{ mt: 1.25, display: 'grid', gridTemplateColumns: '34px minmax(0, 1fr)', gap: '6px 8px', alignItems: 'center' }}>
                    <Typography variant="caption" color="textSecondary">Hash</Typography>
                    <Box sx={{ display: 'flex', alignItems: 'center', minWidth: 0 }}>
                        <Typography variant="caption" color="textSecondary" noWrap sx={{ minWidth: 0 }}><Mono>{data.eventHash}</Mono></Typography>
                        <CopyButton data={data.eventHash} toolTip="Copy event hash" size="small" />
                    </Box>
                    <Typography variant="caption" color="textSecondary">Log</Typography>
                    <Box sx={{ display: 'flex', alignItems: 'center', gap: 0.75, minWidth: 0 }}>
                        <AuditLogLabel
                            systemLog={data.auditLog?.systemLog ?? false}
                            groupName={data.auditLog?.rootGroup?.name ?? null}
                            recordedRoot={data.namespacePathSnapshot?.split('/')[0]}
                        />
                        <Typography variant="caption" color="textSecondary" sx={{ fontVariantNumeric: 'tabular-nums' }}>
                            #{data.logIndex.toLocaleString()}
                        </Typography>
                        {data.auditLog && <CopyButton data={data.auditLog.id} toolTip="Copy log ID" size="small" />}
                    </Box>
                    {checkpoint === 'checkpointed' && data.auditLog && <>
                        <Typography variant="caption" color="textSecondary">Tree</Typography>
                        <Typography variant="caption" color="textSecondary" sx={{ fontVariantNumeric: 'tabular-nums' }}>
                            size {data.auditLog.publishedSize.toLocaleString()}
                            {data.auditLog.publishedAt && ` · signed ${at(data.auditLog.publishedAt).format(`MMM D, ${clock(true)}`)}`}
                        </Typography>
                    </>}
                </Box>
                {checkpoint === 'pending' && <Typography variant="caption" color="textSecondary" component="div" sx={{ mt: 1 }}>
                    Verifiable once the next signed checkpoint is published.
                </Typography>}
                {checkpoint === 'checkpointed' && <Box sx={{ mt: 1.25 }}>
                    <Button
                        size="small"
                        variant="outlined"
                        color="inherit"
                        loading={verifying}
                        onClick={verify}
                    >
                        {verification.status === 'idle' ? 'Verify proof' : 'Verify again'}
                    </Button>
                    <Box role="status" aria-live="polite" sx={{ mt: 1 }}>
                        <VerificationOutcome verification={verification} />
                    </Box>
                </Box>}
            </>}
        </Box>
    );
}

function VerificationOutcome({ verification }: { verification: Verification }) {
    const { at, clock } = useAuditEventTime();
    if (verification.status === 'unavailable') {
        return <Typography variant="caption" color="textSecondary" component="div">{verification.message}</Typography>;
    }
    if (verification.status !== 'done') {
        return null;
    }

    const { result } = verification;
    if (result.verified) {
        return (
            <Box sx={{ display: 'flex', gap: 0.75 }}>
                <VerifiedIcon sx={{ fontSize: 16, mt: 0.125, color: 'success.main' }} />
                <Box sx={{ minWidth: 0 }}>
                    <Typography variant="body2" sx={{ color: 'success.main', fontWeight: 500 }}>Verified by the server</Typography>
                    <Typography variant="caption" color="textSecondary" component="div">
                        The event's stored bytes are in the log's checkpoint of size {result.treeSize.toLocaleString()}
                        {result.signedAt && `, signed ${at(result.signedAt).format(`MMM D, ${clock(true)}`)}`}.
                    </Typography>
                </Box>
            </Box>
        );
    }

    const failure = result.failure ?? 'the event is not in the checkpoint';
    return (
        <Box sx={{ display: 'flex', gap: 0.75 }}>
            <FailedIcon sx={{ fontSize: 16, mt: 0.125, color: 'error.main' }} />
            <Box sx={{ minWidth: 0 }}>
                <Typography variant="body2" sx={{ color: 'error.main', fontWeight: 500 }}>Verification failed</Typography>
                <Typography variant="caption" color="textSecondary" component="div">
                    {failure.charAt(0).toUpperCase() + failure.slice(1)}. The log may have been tampered with; report this
                    to a system administrator.
                </Typography>
            </Box>
        </Box>
    );
}

export default AuditEventProof;
