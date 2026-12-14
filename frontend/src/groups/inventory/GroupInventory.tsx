import NoResults from '@/common/NoResults';
import { Alert, Box, Link, Typography } from '@mui/material';
import graphql from 'babel-plugin-relay/macro';
import { Suspense, useState } from 'react';
import InfiniteScroll from 'react-infinite-scroll-component';
import { useFragment, useLazyLoadQuery, usePaginationFragment } from 'react-relay/hooks';
import { Link as RouterLink } from 'react-router-dom';
import { LockedTerraformProviderSource, LockedTerraformProviderTableFrame, LockedTerraformProviderVersion } from '../../namespace/lockedterraformprovider/LockedTerraformProviderTableParts';
import { ResponsiveRow, ResponsiveTable } from '../../common/ResponsiveTable';
import FilterableSearchBar from '../../common/search/FilterableSearchBar';
import { useSearchQueryParam } from '../../common/search/useSearchQueryParam';
import { useSearchRefetch } from '../../common/search/useSearchRefetch';
import Timestamp from '../../common/Timestamp';
import NamespaceBreadcrumbs from '../../namespace/NamespaceBreadcrumbs';
import ListSkeleton from '../../skeletons/ListSkeleton';
import { GroupInventoryFragment_group$key } from './__generated__/GroupInventoryFragment_group.graphql';
import { GroupInventoryListFragment_group$key } from './__generated__/GroupInventoryListFragment_group.graphql';
import { GroupInventoryListPaginationQuery } from './__generated__/GroupInventoryListPaginationQuery.graphql';
import { GroupInventoryListQuery, GroupInventoryListQuery$variables } from './__generated__/GroupInventoryListQuery.graphql';
import LockedTerraformProviderHashesDialog from '../../namespace/lockedterraformprovider/LockedTerraformProviderHashesDialog';
import { NO_LOCKED_TERRAFORM_PROVIDER_FILTERS, LOCKED_TERRAFORM_PROVIDER_SEARCH, LockedTerraformProviderFilters, lockedTerraformProviderFilterVariables, LockedTerraformProviderSearchContext } from './lockedTerraformProviderSearchFields';

const INITIAL_ITEM_COUNT = 50;
const SEARCH_CONTEXT: LockedTerraformProviderSearchContext = {};

const query = graphql`
    query GroupInventoryListQuery(
        $id: String!
        $first: Int
        $after: String
        $providerHostname: String
        $providerNamespace: String
        $providerType: String
        $version: String
        $versionOperator: LockedTerraformProviderVersionOperator
    ) {
        node(id: $id) {
            ... on Group @alias(as: "group") {
                ...GroupInventoryListFragment_group
            }
        }
    }
`;

function toVariables(groupId: string, filters: LockedTerraformProviderFilters): GroupInventoryListQuery$variables {
    return { first: INITIAL_ITEM_COUNT, id: groupId, ...lockedTerraformProviderFilterVariables(filters) };
}

interface ListProps {
    groupId: string
}

function GroupInventoryList({ groupId }: ListProps) {
    // The filters are kept in the URL, so a search can be shared and Back undoes a change.
    const { filters, errors, setFilters } = useSearchQueryParam(LOCKED_TERRAFORM_PROVIDER_SEARCH, NO_LOCKED_TERRAFORM_PROVIDER_FILTERS, SEARCH_CONTEXT);
    const [hashesFor, setHashesFor] = useState<{ id: string, source: string, version: string } | null>(null);

    const variables = toVariables(groupId, filters);
    // Later searches go through useSearchRefetch; changing these would make useLazyLoadQuery suspend the list.
    const [initialVariables] = useState(variables);
    const queryData = useLazyLoadQuery<GroupInventoryListQuery>(query, initialVariables, { fetchPolicy: 'store-and-network' });

    const { data, loadNext, hasNext, refetch } = usePaginationFragment<GroupInventoryListPaginationQuery, GroupInventoryListFragment_group$key>(
        graphql`
            fragment GroupInventoryListFragment_group on Group
            @refetchable(queryName: "GroupInventoryListPaginationQuery") {
                lockedTerraformProviders(
                    first: $first
                    after: $after
                    providerHostname: $providerHostname
                    providerNamespace: $providerNamespace
                    providerType: $providerType
                    version: $version
                    versionOperator: $versionOperator
                    sort: WORKSPACE_PATH_ASC
                ) @connection(key: "GroupInventoryList_lockedTerraformProviders") {
                    edges {
                        node {
                            id
                            source
                            hostname
                            namespace
                            type
                            version
                            metadata {
                                createdAt
                            }
                            workspace {
                                name
                                fullPath
                            }
                        }
                    }
                }
            }
        `, queryData.node?.group ?? null
    );

    const { isRefreshing, error } = useSearchRefetch(query, variables, refetch);

    const filtered = Object.values(filters).some(value => value !== null);
    const edges = data?.lockedTerraformProviders.edges ?? [];
    const dimmed = { opacity: isRefreshing ? 0.5 : 1 };

    return (
        <Box>
            {(filtered || edges.length > 0 || errors.length > 0) && <FilterableSearchBar
                config={LOCKED_TERRAFORM_PROVIDER_SEARCH}
                value={filters}
                onChange={setFilters}
                context={SEARCH_CONTEXT}
                placeholder="Filter by provider or version…"
                aria-label="Filter providers"
                hintText="Or type terms such as hashicorp/aws version:>=5.0.0, and press Enter."
                errors={errors}
                sx={{ my: 2 }}
            />}
            {error && <Alert severity="error" sx={{ mb: 2 }}>{error}</Alert>}
            {edges.length === 0 && <NoResults sx={{ mt: filtered ? 0 : 4, ...dimmed }}>
                {filtered
                    ? 'No workspaces use a Terraform provider matching these filters'
                    : 'No Terraform providers are in use in this group or its subgroups yet.'}
            </NoResults>}
            {edges.length > 0 && <LockedTerraformProviderTableFrame sx={dimmed}>
                <InfiniteScroll
                    dataLength={edges.length}
                    next={() => loadNext(INITIAL_ITEM_COUNT)}
                    hasMore={hasNext}
                    loader={<ListSkeleton rowCount={3} />}
                >
                    <ResponsiveTable ariaLabel="Terraform providers in use" minWidth={880} columns={[
                        { label: 'Provider' },
                        { label: 'Version' },
                        { label: 'Workspace' },
                        { label: 'Last Used', align: 'right' },
                    ]}>
                        {edges.map(edge => {
                            const node = edge?.node;
                            if (!node) {
                                return null;
                            }
                            const groupPath = node.workspace.fullPath.split('/').slice(0, -1).join(' / ');
                            return <ResponsiveRow key={node.id} cells={[
                                {
                                    primary: true, content: <LockedTerraformProviderSource namespace={node.namespace} type={node.type} hostname={node.hostname} />
                                },
                                {
                                    label: 'Version', content: <LockedTerraformProviderVersion
                                        version={node.version}
                                        onShowDigests={() => setHashesFor({ id: node.id, source: node.source, version: node.version })}
                                    />
                                },
                                {
                                    label: 'Workspace', content: <Box sx={{ minWidth: 0, maxWidth: 480 }}>
                                        <Link component={RouterLink} underline="hover" color="textPrimary" variant="body2" noWrap sx={{ display: 'block' }} to={`/groups/${node.workspace.fullPath}?tab=providers`}>
                                            {node.workspace.name}
                                        </Link>
                                        <Typography variant="caption" color="textSecondary" noWrap sx={{ display: 'block' }}>{groupPath}</Typography>
                                    </Box>
                                },
                                { label: 'Last Used', align: 'right', content: <Timestamp variant="body2" color="textSecondary" timestamp={node.metadata.createdAt} /> },
                            ]} />;
                        })}
                    </ResponsiveTable>
                </InfiniteScroll>
            </LockedTerraformProviderTableFrame>}
            {hashesFor && <LockedTerraformProviderHashesDialog
                providerId={hashesFor.id}
                source={hashesFor.source}
                version={hashesFor.version}
                onClose={() => setHashesFor(null)}
            />}
        </Box>
    );
}

interface Props {
    fragmentRef: GroupInventoryFragment_group$key
}

function GroupInventory({ fragmentRef }: Props) {
    const group = useFragment<GroupInventoryFragment_group$key>(graphql`
        fragment GroupInventoryFragment_group on Group {
            id
            fullPath
        }
    `, fragmentRef);

    return (
        <Box>
            <NamespaceBreadcrumbs
                namespacePath={group.fullPath}
                childRoutes={[{ title: 'inventory', path: 'inventory' }]}
            />
            <Typography variant="h5" component="h1" gutterBottom>Inventory</Typography>
            <Typography variant="body2">
                The Terraform providers that workspaces in this group and its subgroups use, at the versions their lock files pin.
            </Typography>
            <Suspense fallback={<ListSkeleton rowCount={10} />}>
                {/* Keyed so another group remounts and suspends; only filter changes refetch in place. */}
                <GroupInventoryList key={group.id} groupId={group.id} />
            </Suspense>
        </Box>
    );
}

export default GroupInventory;
