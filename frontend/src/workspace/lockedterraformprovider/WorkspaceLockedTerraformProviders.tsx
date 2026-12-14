import NoResults from '@/common/NoResults';
import ArrowDropDownIcon from '@mui/icons-material/ArrowDropDown';
import { Alert, Box, Button, ButtonGroup, CircularProgress, Dialog, DialogActions, DialogContent, DialogTitle, Menu, MenuItem, Paper, Typography } from '@mui/material';
import graphql from 'babel-plugin-relay/macro';
import { Suspense, useState } from 'react';
import { ErrorBoundary } from 'react-error-boundary';
import InfiniteScroll from 'react-infinite-scroll-component';
import { ConnectionHandler, useFragment, useLazyLoadQuery, useMutation, usePaginationFragment } from 'react-relay/hooks';
import { Prism as SyntaxHighlighter } from 'react-syntax-highlighter';
import { atomDark as prismTheme } from 'react-syntax-highlighter/dist/esm/styles/prism';
import ConfirmationDialog from '../../common/ConfirmationDialog';
import CopyButton from '../../common/CopyButton';
import { monoFontFamily } from '../../common/DataTableCell';
import { LockedTerraformProviderSource, LockedTerraformProviderTableFrame, LockedTerraformProviderVersion } from '../../namespace/lockedterraformprovider/LockedTerraformProviderTableParts';
import { ResponsiveRow, ResponsiveTable } from '../../common/ResponsiveTable';
import Timestamp from '../../common/Timestamp';
import { MutationError } from '../../common/error';
import ListSkeleton from '../../skeletons/ListSkeleton';
import LockedTerraformProviderHashesDialog from '../../namespace/lockedterraformprovider/LockedTerraformProviderHashesDialog';
import { WorkspaceLockedTerraformProvidersDeleteMutation } from './__generated__/WorkspaceLockedTerraformProvidersDeleteMutation.graphql';
import { WorkspaceLockedTerraformProvidersLockFileQuery } from './__generated__/WorkspaceLockedTerraformProvidersLockFileQuery.graphql';
import { WorkspaceLockedTerraformProvidersQuery } from './__generated__/WorkspaceLockedTerraformProvidersQuery.graphql';
import { WorkspaceLockedTerraformProvidersTableFragment_workspace$data, WorkspaceLockedTerraformProvidersTableFragment_workspace$key } from './__generated__/WorkspaceLockedTerraformProvidersTableFragment_workspace.graphql';
import { WorkspaceLockedTerraformProvidersTablePaginationQuery } from './__generated__/WorkspaceLockedTerraformProvidersTablePaginationQuery.graphql';

const INITIAL_ITEM_COUNT = 50;
const CONNECTION_KEY = 'WorkspaceLockedTerraformProvidersTable_lockedTerraformProviders';
const CONNECTION_FILTERS = { sort: 'PROVIDER_TYPE_ASC' };

interface Props {
    workspaceId: string
}

const loading = (
    <Box sx={{ minHeight: 120, display: 'flex', alignItems: 'center', justifyContent: 'center' }}>
        <CircularProgress />
    </Box>
);

const emptyState = (
    <NoResults sx={{ mt: 1 }}>
        This workspace is not using any Terraform providers
    </NoResults>
);

const tableFragment = graphql`
    fragment WorkspaceLockedTerraformProvidersTableFragment_workspace on Workspace
    @refetchable(queryName: "WorkspaceLockedTerraformProvidersTablePaginationQuery") {
        hasDependencyLockFile
        lockedTerraformProviders(first: $first, after: $after, sort: PROVIDER_TYPE_ASC)
        @connection(key: "WorkspaceLockedTerraformProvidersTable_lockedTerraformProviders") {
            totalCount
            edges {
                node {
                    id
                    source
                    hostname
                    namespace
                    type
                    version
                    constraints
                    metadata {
                        createdAt
                    }
                }
            }
        }
    }
`;

// useLockedTerraformProviders shares one cached query between the table, the title and the delete button.
function useLockedTerraformProviders(workspaceId: string) {
    const queryData = useLazyLoadQuery<WorkspaceLockedTerraformProvidersQuery>(graphql`
        query WorkspaceLockedTerraformProvidersQuery($id: String!, $first: Int, $after: String) {
            node(id: $id) {
                ... on Workspace @alias(as: "workspace") {
                    ...WorkspaceLockedTerraformProvidersTableFragment_workspace
                }
            }
        }
    `, { id: workspaceId, first: INITIAL_ITEM_COUNT }, { fetchPolicy: 'store-and-network' });

    return queryData.node?.workspace ?? null;
}

function useLockedTerraformProvidersData(workspaceId: string) {
    return useFragment<WorkspaceLockedTerraformProvidersTableFragment_workspace$key>(tableFragment, useLockedTerraformProviders(workspaceId));
}

function LockedTerraformProvidersTable({ workspaceId }: Props) {
    const { data, loadNext, hasNext } = usePaginationFragment<WorkspaceLockedTerraformProvidersTablePaginationQuery, WorkspaceLockedTerraformProvidersTableFragment_workspace$key>(
        tableFragment, useLockedTerraformProviders(workspaceId)
    );
    const [hashesFor, setHashesFor] = useState<{ id: string, source: string, version: string } | null>(null);
    // Relay renders a connection it hasn't loaded yet as undefined, despite the generated type.
    const connection: WorkspaceLockedTerraformProvidersTableFragment_workspace$data['lockedTerraformProviders'] | undefined = data?.lockedTerraformProviders;
    if (data && !connection) {
        return loading;
    }
    const edges = connection?.edges ?? [];

    if (edges.length === 0) {
        // The catalog can lag the file, for example when it was saved by a server without the catalog.
        return data?.hasDependencyLockFile ? <NoResults sx={{ mt: 4 }}>
            This workspace doesn't use any Terraform providers. View Lock File shows the lock file they're read from.
        </NoResults> : emptyState;
    }

    return (
        <LockedTerraformProviderTableFrame>
            <InfiniteScroll
                dataLength={edges.length}
                next={() => loadNext(INITIAL_ITEM_COUNT)}
                hasMore={hasNext}
                loader={<ListSkeleton rowCount={3} />}
            >
                <ResponsiveTable ariaLabel="Terraform providers" minWidth={650} columns={[
                    { label: 'Provider' },
                    { label: 'Version' },
                    { label: 'Constraints' },
                    { label: 'Last Used', align: 'right' },
                ]}>
                    {edges.map(edge => {
                        const node = edge?.node;
                        if (!node) {
                            return null;
                        }
                        return <ResponsiveRow key={node.id} cells={[
                            { primary: true, content: <LockedTerraformProviderSource namespace={node.namespace} type={node.type} hostname={node.hostname} /> },
                            {
                                label: 'Version', content: <LockedTerraformProviderVersion
                                    version={node.version}
                                    onShowDigests={() => setHashesFor({ id: node.id, source: node.source, version: node.version })}
                                />
                            },
                            { label: 'Constraints', content: node.constraints && <Box sx={{ fontFamily: monoFontFamily, fontSize: 13 }}>{node.constraints}</Box> },
                            { label: 'Last Used', align: 'right', content: <Timestamp variant="body2" color="textSecondary" timestamp={node.metadata.createdAt} /> },
                        ]} />;
                    })}
                </ResponsiveTable>
            </InfiniteScroll>
            {hashesFor && <LockedTerraformProviderHashesDialog
                providerId={hashesFor.id}
                source={hashesFor.source}
                version={hashesFor.version}
                onClose={() => setHashesFor(null)}
            />}
        </LockedTerraformProviderTableFrame>
    );
}

// LockFileContent is its own component so the object store is only read once the dialog opens.
function LockFileContent({ workspaceId }: Props) {
    const queryData = useLazyLoadQuery<WorkspaceLockedTerraformProvidersLockFileQuery>(graphql`
        query WorkspaceLockedTerraformProvidersLockFileQuery($id: String!) {
            node(id: $id) {
                ... on Workspace {
                    dependencyLockFile
                }
            }
        }
    `, { id: workspaceId }, { fetchPolicy: 'store-and-network' });

    const lockFile = queryData.node?.dependencyLockFile;
    if (!lockFile) {
        return <Typography color="textSecondary">The workspace has no lock file.</Typography>;
    }

    return (
        <Box sx={{ position: 'relative', fontSize: 14 }}>
            <Box sx={{ position: 'absolute', top: 8, right: 8 }}>
                <CopyButton data={lockFile} toolTip="Copy lock file" sxCopyIconStyles={{ width: 16, height: 16, color: 'common.white' }} />
            </Box>
            <SyntaxHighlighter language="hcl" style={prismTheme} customStyle={{ margin: 0 }}>
                {lockFile}
            </SyntaxHighlighter>
        </Box>
    );
}

interface LockFileActionsProps extends Props {
    onError: (error: MutationError | undefined) => void
}

function LockFileActions({ workspaceId, onError }: LockFileActionsProps) {
    const data = useLockedTerraformProvidersData(workspaceId);
    const [showLockFile, setShowLockFile] = useState(false);
    const [showDelete, setShowDelete] = useState(false);
    const [menuAnchorEl, setMenuAnchorEl] = useState<Element | null>(null);

    const [commitDelete, isInFlight] = useMutation<WorkspaceLockedTerraformProvidersDeleteMutation>(graphql`
        mutation WorkspaceLockedTerraformProvidersDeleteMutation($input: DeleteWorkspaceDependencyLockFileInput!) {
            deleteWorkspaceDependencyLockFile(input: $input) {
                workspace {
                    id
                    dependencyLockFile
                    hasDependencyLockFile
                }
                problems {
                    message
                    field
                    type
                }
            }
        }
    `);

    if (!data?.hasDependencyLockFile) {
        return null;
    }

    const onConfirmDelete = () => {
        commitDelete({
            variables: { input: { workspaceId } },
            updater: (store, response) => {
                if (response?.deleteWorkspaceDependencyLockFile.problems.length) {
                    return;
                }
                const workspace = store.get(workspaceId);
                const connection = workspace && ConnectionHandler.getConnection(workspace, CONNECTION_KEY, CONNECTION_FILTERS);
                // Deleting the lock file deletes the providers read from it.
                connection?.setLinkedRecords([], 'edges');
                connection?.setValue(0, 'totalCount');
            },
            onCompleted: response => {
                const problems = response.deleteWorkspaceDependencyLockFile.problems;
                onError(problems.length ? { severity: 'warning', message: problems.map(problem => problem.message).join('; ') } : undefined);
                setShowDelete(false);
            },
            onError: err => {
                onError({ severity: 'error', message: `Unexpected error occurred: ${err.message}` });
                setShowDelete(false);
            }
        });
    };

    return (
        <>
            <ButtonGroup size="small" variant="outlined" color="secondary">
                <Button onClick={() => setShowLockFile(true)}>View Lock File</Button>
                <Button
                    aria-label="more lock file options"
                    aria-haspopup="menu"
                    onClick={event => setMenuAnchorEl(event.currentTarget)}
                >
                    <ArrowDropDownIcon fontSize="small" />
                </Button>
            </ButtonGroup>
            <Menu
                anchorEl={menuAnchorEl}
                open={Boolean(menuAnchorEl)}
                onClose={() => setMenuAnchorEl(null)}
                anchorOrigin={{ vertical: 'bottom', horizontal: 'right' }}
                transformOrigin={{ vertical: 'top', horizontal: 'right' }}
            >
                <MenuItem onClick={() => { setMenuAnchorEl(null); setShowDelete(true); }}>
                    Delete Lock File
                </MenuItem>
            </Menu>
            {showLockFile && <Dialog open fullWidth maxWidth="md" onClose={() => setShowLockFile(false)}>
                <DialogTitle>.terraform.lock.hcl</DialogTitle>
                <DialogContent>
                    <Suspense fallback={loading}>
                        <LockFileContent workspaceId={workspaceId} />
                    </Suspense>
                </DialogContent>
                <DialogActions>
                    <Button color="inherit" onClick={() => setShowLockFile(false)}>Close</Button>
                </DialogActions>
            </Dialog>}
            {showDelete && <ConfirmationDialog
                title="Delete Dependency Lock File"
                maxWidth="sm"
                confirmLabel="Delete"
                confirmInProgress={isInFlight}
                onConfirm={onConfirmDelete}
                onClose={() => setShowDelete(false)}
            >
                The next run selects provider versions again, within the configuration's version constraints, and saves a
                new lock file when it applies. A run that is already planned still puts its own lock file back when it
                applies.
            </ConfirmationDialog>}
        </>
    );
}

// LockedTerraformProvidersTitle counts the providers above the table, and is left out while there are none to count.
function LockedTerraformProvidersTitle({ workspaceId }: Props) {
    const count = useLockedTerraformProvidersData(workspaceId)?.lockedTerraformProviders?.totalCount ?? 0;
    if (count === 0) {
        return null;
    }
    return <Typography variant="subtitle1" color="textSecondary">{count} Terraform Provider{count === 1 ? '' : 's'}</Typography>;
}

function WorkspaceLockedTerraformProviders({ workspaceId }: Props) {
    const [error, setError] = useState<MutationError>();

    return (
        <Box sx={{ mt: 2 }}>
            <Box sx={{ display: 'flex', justifyContent: 'space-between', alignItems: 'flex-end', gap: 2, mt: 3, mb: 1 }}>
                <Suspense fallback={null}>
                    <LockedTerraformProvidersTitle workspaceId={workspaceId} />
                </Suspense>
                <Box sx={{ ml: 'auto' }}>
                    <Suspense fallback={null}>
                        <LockFileActions workspaceId={workspaceId} onError={setError} />
                    </Suspense>
                </Box>
            </Box>
            {error && <Alert sx={{ mb: 2 }} severity={error.severity}>{error.message}</Alert>}
            <Suspense fallback={loading}>
                <LockedTerraformProvidersTable workspaceId={workspaceId} />
            </Suspense>
        </Box>
    );
}

function WorkspaceLockedTerraformProvidersContainer(props: Props) {
    return (
        <ErrorBoundary fallbackRender={({ error }) => {
            if (!error?.codes?.includes('FORBIDDEN')) {
                throw error;
            }
            return (
                <Paper variant="outlined" sx={{ padding: 4, mt: 4, display: 'flex', justifyContent: 'center' }}>
                    <Typography color="textSecondary">You do not have permission to view the Terraform providers of this workspace</Typography>
                </Paper>
            );
        }}>
            <WorkspaceLockedTerraformProviders {...props} />
        </ErrorBoundary>
    );
}

export default WorkspaceLockedTerraformProvidersContainer;
