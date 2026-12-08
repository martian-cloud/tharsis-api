import { RobotOutline as RobotIcon } from 'mdi-material-ui';
import { Avatar, Box, Tooltip } from '@mui/material';
import graphql from 'babel-plugin-relay/macro';
import { useFragment } from 'react-relay/hooks';
import { ActorAvatar, ActorDescription, describeActor, trnPath } from '../common/ActorDisplay';
import { SettingsIcon as SystemIcon } from '../common/Icons';
import Link from '../routes/Link';
import { shortID } from './AuditEventField';
import { AuditEventActorFragment_actor$key } from './__generated__/AuditEventActorFragment_actor.graphql';

interface Props {
    fragmentRef: AuditEventActorFragment_actor$key
    size?: number
    // avatar shows only the avatar with the actor in a tooltip, text only the actor, name only the actor without a
    // link, for use inside another control, and row the actor without a link, as the event table's row shows it: a
    // path-named actor by its full path, wrapped where it is too long.
    variant: 'avatar' | 'text' | 'name' | 'row'
    // recordedEmail is a user actor's email as recorded with the event, once a system admin in admin mode has
    // decrypted it. It names a user who no longer exists.
    recordedEmail?: string | null
    // eventNamespacePaths are the event's namespace paths, as recorded and as it is now, which are shown beside the
    // actor. A job in that workspace is then named by its ID alone.
    eventNamespacePaths?: readonly (string | null | undefined)[]
}

export interface AuditEventActorDescription {
    description: ActorDescription
    // resolved is whether the actor was found, rather than described by what the event recorded.
    resolved: boolean
    type: string
}

// useAuditEventActorDescription describes an audit event's actor. Every principal is resolved through the API's
// batched loaders and described by its current identity. A service account, VCS provider or job that no longer
// exists or can't be viewed is described by the TRN recorded with the event, without a link; events written
// before TRNs were recorded, and other actors, are described by their type and global ID.
export function useAuditEventActorDescription(
    fragmentRef: AuditEventActorFragment_actor$key,
    recordedEmail?: string | null,
    eventNamespacePaths?: readonly (string | null | undefined)[],
): AuditEventActorDescription {
    const data = useFragment<AuditEventActorFragment_actor$key>(graphql`
        fragment AuditEventActorFragment_actor on Actor {
            type
            principalId
            ... on UserActor {
                user {
                    email
                }
            }
            ... on ServiceAccountActor {
                trnSnapshot
                serviceAccount {
                    metadata {
                        trn
                    }
                }
            }
            ... on VCSProviderActor {
                trnSnapshot
                vcsProvider {
                    metadata {
                        trn
                    }
                }
            }
            ... on JobActor {
                trnSnapshot
                job {
                    metadata {
                        trn
                    }
                }
            }
        }
    `, fragmentRef);

    const trn = data.serviceAccount?.metadata.trn ?? data.vcsProvider?.metadata.trn ?? data.job?.metadata.trn;
    // Actor types with no backing record never need a lookup.
    const resolved = data.user != null || trn != null || ['SYSTEM', 'SCIM', 'FEDERATED_REGISTRY'].includes(data.type);

    // A deleted user is named by the email recorded with the event, when the caller can read it, and any other
    // principal by its recorded TRN. Neither links anywhere, since the principal can't be shown.
    let recorded: ActorDescription | null = null;
    if (!resolved && data.type === 'USER') {
        recorded = { text: recordedEmail ? `${recordedEmail} (deleted)` : 'Deleted user', avatar: 'deletedUser' };
    } else if (!resolved && data.trnSnapshot) {
        recorded = describeActor({ type: data.type, trn: data.trnSnapshot });
    }

    let description: ActorDescription = (resolved
        ? describeActor({ type: data.type, id: data.principalId, trn, userEmail: data.user?.email })
        : recorded) ?? { text: `${data.type.toLowerCase().replace(/_/g, ' ')}${data.principalId ? ` ${data.principalId}` : ''}`, avatar: 'unknown' };

    // A job's TRN path is its workspace path followed by its ID.
    const jobTRN = data.type === 'JOB' ? (resolved ? trn : data.trnSnapshot) : null;
    if (jobTRN && eventNamespacePaths) {
        const segments = trnPath(jobTRN).split('/');
        if (eventNamespacePaths.includes(segments.slice(0, -1).join('/'))) {
            description = { ...description, text: `Job ${shortID(segments[segments.length - 1])}` };
        }
    }

    return { description, resolved, type: data.type };
}

// AuditEventActor renders an audit event's actor, as useAuditEventActorDescription describes it.
function AuditEventActor({ fragmentRef, size = 18, variant, recordedEmail, eventNamespacePaths }: Props) {
    const { description, resolved, type } = useAuditEventActorDescription(fragmentRef, recordedEmail, eventNamespacePaths);

    // Every machine actor, from a service account to a job, has the same robot avatar, so people stand out in the
    // audit trail; the name says which kind of actor it is. The system, which acts on its own, has a gear. Neither
    // has a background, so a person's avatar is drawn smaller to match, and all take the same space so names line up.
    const avatarSize = Math.round(size * 0.8);
    const MachineIcon = type === 'SYSTEM' ? SystemIcon : RobotIcon;
    const avatar = type === 'USER'
        ? <ActorAvatar description={description} size={avatarSize} />
        : <Avatar variant="rounded" sx={{ width: avatarSize, height: avatarSize, bgcolor: 'transparent', color: 'text.secondary' }}>
            <MachineIcon sx={{ fontSize: avatarSize }} />
        </Avatar>;

    if (variant === 'avatar') {
        return <Tooltip title={description.text}><Box component="span" sx={{ display: 'inline-flex' }}>{avatar}</Box></Tooltip>;
    }

    if (variant === 'name') {
        return <>{description.text}</>;
    }

    if (variant === 'row') {
        return (
            <Box component="span" sx={{ minWidth: 0, wordBreak: 'break-word', color: resolved ? 'inherit' : 'text.secondary' }}>
                {description.text}
            </Box>
        );
    }

    return description.link
        ? <Link color="inherit" to={description.link} onClick={e => e.stopPropagation()} sx={{ wordBreak: 'break-word' }}>{description.text}</Link>
        : <Box component="span" sx={{ wordBreak: 'break-word', color: resolved ? 'inherit' : 'text.secondary' }}>{description.text}</Box>;
}

export default AuditEventActor;
