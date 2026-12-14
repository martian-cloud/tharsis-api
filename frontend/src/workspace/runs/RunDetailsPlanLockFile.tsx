import { Box, Typography } from '@mui/material';
import graphql from 'babel-plugin-relay/macro';
import { useLazyLoadQuery } from 'react-relay/hooks';
import { Prism as SyntaxHighlighter } from 'react-syntax-highlighter';
import { atomDark as prismTheme } from 'react-syntax-highlighter/dist/esm/styles/prism';
import RunDetailsStageTabEmptyState from './RunDetailsStageTabEmptyState';
import { RunDetailsPlanLockFileQuery } from './__generated__/RunDetailsPlanLockFileQuery.graphql';

interface Props {
    runId: string
    stage: 'plan' | 'apply'
}

// The same for both stages, since the apply uses the plan's file.
const DESCRIPTION = 'A lock file records the exact Terraform provider versions this run uses, so later runs install the same versions.';

// Plan isn't a Node, so the lock file is loaded through its run.
function RunDetailsPlanLockFile({ runId, stage }: Props) {
    const data = useLazyLoadQuery<RunDetailsPlanLockFileQuery>(graphql`
        query RunDetailsPlanLockFileQuery($id: String!) {
            node(id: $id) {
                ... on Run {
                    plan {
                        dependencyLockFile
                    }
                }
            }
        }
    `, { id: runId }, { fetchPolicy: 'store-and-network' });

    const lockFile = data.node?.plan?.dependencyLockFile;
    if (!lockFile) {
        return <RunDetailsStageTabEmptyState message={stage === 'plan' ? 'This plan has no dependency lock file' : 'The plan had no dependency lock file, so the apply ran without one'} />;
    }
    // init leaves only its header comments once the configuration drops its last provider.
    if (!/^provider\s/m.test(lockFile)) {
        return <RunDetailsStageTabEmptyState message="The lock file lists no providers. If the run is applied, the workspace's lock file is removed." />;
    }

    return (
        <Box>
            <Typography variant="body2" color="textSecondary" sx={{ mb: 1 }}>
                {DESCRIPTION}
            </Typography>
            <Box sx={{ fontSize: 14, overflowX: 'auto' }}>
                <SyntaxHighlighter language="hcl" style={prismTheme} customStyle={{ marginTop: 0 }}>
                    {lockFile}
                </SyntaxHighlighter>
            </Box>
        </Box>
    );
}

export default RunDetailsPlanLockFile;
