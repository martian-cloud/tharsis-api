import MiddleDot from '@/common/MiddleDot';
import {
    Box, alpha, Chip, Link,
    ListItem,
    ListItemText,
    Stack,
    Tooltip, useTheme
} from '@mui/material';
import graphql from 'babel-plugin-relay/macro';
import { useMemo } from 'react';
import { useFragment } from 'react-relay/hooks';
import { Link as LinkRouter } from 'react-router-dom';
import ActorDisplay from '../common/ActorDisplay';
import Timestamp from '../common/Timestamp';
import RunAnnotations from '../workspace/runs/RunAnnotations';
import RunStageIcons from '../workspace/runs/RunStageIcons';
import { HomeRunListItemFragment_run$key } from './__generated__/HomeRunListItemFragment_run.graphql';

interface Props {
    fragmentRef: HomeRunListItemFragment_run$key;
    last?: boolean;
}

function HomeRunListItem({ fragmentRef, last }: Props) {
    const theme = useTheme();

    const data = useFragment(graphql`
        fragment HomeRunListItemFragment_run on Run {
            id
            createdByActor {
                ...ActorDisplayFragment_actor
            }
            isDestroy
            metadata {
                createdAt
            }
            workspace {
                fullPath
            }
            ...RunStageIconsFragment_run
            ...RunAnnotationsFragment_run
        }
    `, fragmentRef);

    const workspacePath = `/groups/${data.workspace.fullPath}`;
    const runPath = `${workspacePath}/-/runs/${data.id}`;

    const formattedWorkspacePath = useMemo(() => {
        const path = data.workspace.fullPath;
        const pathParts = path.split('/');

        return pathParts.length > 3 ? `${pathParts[0]} / ... / ${pathParts[pathParts.length - 1]}` : path;

    }, [data.workspace.fullPath]);

    return (
        // The avatar goes in secondaryAction, which reserves its space, so a long path wraps before it.
        <ListItem
            divider={!last}
            secondaryAction={<ActorDisplay fragmentRef={data.createdByActor} variant="avatar" size={20} />}
        >
            <ListItemText
                primary={
                    <Stack>
                        <Box
                            sx={{
                                display: "flex",
                                alignItems: "center"
                            }}>
                            <Link
                                to={runPath}
                                component={LinkRouter}
                                underline="hover"
                                variant="body2"
                                color="textPrimary"
                                sx={{
                                    fontWeight: 500
                                }}
                            >
                                {`${data.id.substring(0, 8)}`}
                            </Link>
                            <MiddleDot />
                            <Timestamp variant="body2" sx={{ color: alpha(theme.palette.text.primary, 0.5) }} timestamp={data.metadata.createdAt} />
                        </Box>
                        {/* Only collapsed paths hide anything, so only they need the full path on hover */}
                        <Tooltip placement="top" title={formattedWorkspacePath !== data.workspace.fullPath ? data.workspace.fullPath : ''}>
                            <Link
                                sx={{ mb: 0.5, wordWrap: 'break-word' }}
                                to={workspacePath}
                                component={LinkRouter}
                                underline="hover"
                                variant="body2"
                                color="textSecondary">
                                {formattedWorkspacePath}
                            </Link>
                        </Tooltip>
                        <Box sx={{
                            mt: 0.5
                        }}>
                            <RunStageIcons fragmentRef={data} />
                        </Box>
                        <Box sx={{
                            mt: 0.5
                        }}>
                            {/* Cap at 3 visible annotations, consistent with the other run views. */}
                            <RunAnnotations fragmentRef={data} maxVisible={3} />
                        </Box>
                    </Stack>}
            />
            {data.isDestroy && (
                <Chip size="small" label="Destroy" sx={{ position: 'absolute', top: 12, right: 16, color: 'runStatus.destroy' }} />
            )}
        </ListItem>
    );
}

export default HomeRunListItem;
