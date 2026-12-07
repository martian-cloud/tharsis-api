import React, { useEffect, useMemo, useState } from 'react';
import TreeViewIcon from '@mui/icons-material/AccountTree';
import ListViewIcon from '@mui/icons-material/ViewList';
import { Box, Link, List, ListItem, ToggleButton, ToggleButtonGroup, Tooltip, Typography } from '@mui/material';
import throttle from 'lodash.throttle';
import graphql from 'babel-plugin-relay/macro';
import InfiniteScroll from 'react-infinite-scroll-component';
import { fetchQuery, useLazyLoadQuery, usePaginationFragment, useRelayEnvironment } from 'react-relay/hooks';
import ListSkeleton from '../skeletons/ListSkeleton';
import NamespaceListItem from './NamespaceListItem';
import SearchInput from '../common/SearchInput';
import { NamespaceListFragment_namespaces$key } from './__generated__/NamespaceListFragment_namespaces.graphql';
import { NamespaceListPaginationQuery } from './__generated__/NamespaceListPaginationQuery.graphql';
import { NamespaceListQuery } from './__generated__/NamespaceListQuery.graphql';

const INITIAL_ITEM_COUNT = 50;
// How many more namespaces infinite scroll loads each time the page reaches the end.
const SCROLL_ITEM_COUNT = 20;

// Tree lists one level at a time and expands groups in place; list shows every level below as a flat list
type View = 'tree' | 'list';

// A search always spans every level, so its results are flat whichever view is selected
function queryVariables(parentPath: string | undefined, view: View, pageSize: number, search?: string) {
    const flat = view === 'list' || !!search;
    // parentId accepts a TRN, so the group doesn't need to be looked up by ID first
    const parentId = parentPath ? `trn:group:${parentPath}` : undefined;
    return { first: pageSize, parentId, search, includeNested: flat, topLevel: !parentId && !flat };
}

interface Props {
    // Full path of the group whose direct children are listed; search results show their path relative to it.
    // Omit to list the top of the caller's hierarchy
    parentPath?: string
    // Shown above the search and view controls
    header?: React.ReactNode
    // Shown instead of the default message when there is nothing to list. When given, an empty list
    // with no search active shows only this, without the header or the search and view controls
    emptyState?: React.ReactNode
    // How more namespaces load: as the page scrolls to the end, or with a Show more link, for a list in a sidebar,
    // which scrolls apart from the page
    pagination?: 'infiniteScroll' | 'showMore'
    // How many namespaces the first page, and each Show more, loads
    pageSize?: number
    // dense rows, for a sidebar, are shorter and leave out descriptions
    dense?: boolean
}

const query = graphql`
    query NamespaceListQuery($first: Int, $last: Int, $after: String, $before: String, $parentId: String, $search: String, $topLevel: Boolean, $includeNested: Boolean) {
        ...NamespaceListFragment_namespaces
    }
`;

function NamespaceList({ parentPath, header, emptyState, pagination = 'infiniteScroll', pageSize = INITIAL_ITEM_COUNT, dense = false }: Props) {
    const [search, setSearch] = useState<string | undefined>('');
    const [isRefreshing, setIsRefreshing] = useState(false);
    const [view, setView] = useState<View>('tree');

    // Only the first load goes through here; later view and search changes use fetchQuery + refetch below.
    // Passing the current view would change the variables on every switch and suspend the whole list.
    const [initialVariables] = useState(() => queryVariables(parentPath, view, pageSize));

    const queryData = useLazyLoadQuery<NamespaceListQuery>(
        query,
        initialVariables,
        { fetchPolicy: 'store-and-network' }
    );

    const { data, loadNext, hasNext, isLoadingNext, refetch } = usePaginationFragment<NamespaceListPaginationQuery, NamespaceListFragment_namespaces$key>(
        graphql`
            fragment NamespaceListFragment_namespaces on Query
            @refetchable(queryName: "NamespaceListPaginationQuery") {
                namespaces(
                    after: $after
                    before: $before
                    first: $first
                    includeNested: $includeNested
                    last: $last
                    parentId: $parentId
                    search: $search
                    sort: FULL_PATH_ASC
                    topLevel: $topLevel
                ) @connection(key: "NamespaceList_namespaces") {
                    edges {
                        node {
                            id
                            ...NamespaceListItemFragment_namespace
                        }
                    }
                }
            }
        `, queryData);

    const environment = useRelayEnvironment();

    const load = useMemo(
        () => (input: string | undefined, nextView: View) => {
            setIsRefreshing(true);

            const variables = queryVariables(parentPath, nextView, pageSize, input?.trim());

            fetchQuery(environment, query, variables)
                .subscribe({
                    complete: () => {
                        setIsRefreshing(false);
                        setSearch(input);
                        refetch(variables, { fetchPolicy: 'store-only' });
                    },
                    error: () => {
                        setIsRefreshing(false);
                    }
                });
        },
        [environment, refetch, parentPath, pageSize],
    );

    const fetch = useMemo(
        () => throttle((input?: string) => load(input, view), 2000, { leading: false, trailing: true }),
        [load, view],
    );

    useEffect(() => {
        return () => {
            fetch.cancel();
        };
    }, [fetch]);

    const onSearchChange = (event: React.ChangeEvent<HTMLInputElement>) => {
        fetch(event.target.value.toLowerCase());
    };

    const onKeyPress = (event: React.KeyboardEvent<HTMLInputElement>) => {
        if (event.which === 13) {
            fetch.flush();
        }
    };

    const onViewChange = (_event: React.MouseEvent<HTMLElement>, value: View | null) => {
        // ToggleButtonGroup reports null when the active button is clicked again; keep the current view
        if (value && value !== view) {
            setView(value);
            // The current rows stay, dimmed, until the new view's have loaded
            load(search, value);
        }
    };

    const edges = data.namespaces?.edges ?? [];
    const edgeCount = edges.length - 1;
    const flat = view === 'list' || !!search;

    const list = (
        <List sx={{ opacity: isRefreshing ? 0.5 : 1, transition: 'opacity 150ms' }} disablePadding>
            {edges.map((edge: any, index: number) => (
                <NamespaceListItem
                    key={edge.node.id}
                    namespaceKey={edge.node}
                    last={index === edgeCount}
                    // A flat list already includes every level, so rows show their path and don't expand
                    expandable={!flat}
                    // The top level can include namespaces nested in groups the caller isn't a member
                    // of, so it shows full paths; a root group's full path is just its name
                    pathRelativeTo={flat || !parentPath ? (parentPath ?? '') : undefined}
                    dense={dense}
                />
            ))}
            {pagination === 'showMore' && hasNext && <ListItem>
                {isLoadingNext
                    ? <Typography variant="body2" color="textSecondary">Loading…</Typography>
                    : <Link
                        component="button"
                        variant="body2"
                        color="textSecondary"
                        underline="hover"
                        onClick={() => loadNext(pageSize)}
                    >
                        Show more
                    </Link>}
            </ListItem>}
        </List>
    );

    if (emptyState && edges.length === 0 && !search && !isRefreshing) {
        return <React.Fragment>{emptyState}</React.Fragment>;
    }

    return (
        <React.Fragment>
            {header}
            <Box
                sx={{
                    display: "flex",
                    alignItems: "stretch",
                    gap: 1,
                    marginBottom: 2
                }}>
                <SearchInput
                    placeholder="search namespaces"
                    fullWidth
                    onChange={onSearchChange}
                    onKeyPress={onKeyPress}
                />
                <ToggleButtonGroup size="small" value={view} exclusive onChange={onViewChange} sx={{ flexShrink: 0 }}>
                    <ToggleButton value="tree" aria-label="tree view">
                        <Tooltip title="Tree view"><TreeViewIcon fontSize="small" /></Tooltip>
                    </ToggleButton>
                    <ToggleButton value="list" aria-label="list view">
                        <Tooltip title="List all nested namespaces"><ListViewIcon fontSize="small" /></Tooltip>
                    </ToggleButton>
                </ToggleButtonGroup>
            </Box>
            {edges.length === 0 && search !== '' && (
                <Typography sx={{ p: 4 }} align="center" color="textSecondary">
                    No namespaces matching search <strong>{search}</strong>
                </Typography>
            )}
            {edges.length === 0 && !search && (emptyState ?? (
                <Box
                    sx={{
                        padding: 4,
                        display: "flex",
                        justifyContent: "center",
                        alignItems: "center"
                    }}>
                    <Typography color="textSecondary">No subgroups or workspaces in this group</Typography>
                </Box>
            ))}
            {pagination === 'showMore' ? list : (
                <InfiniteScroll
                    dataLength={edges.length}
                    next={() => loadNext(SCROLL_ITEM_COUNT)}
                    hasMore={hasNext}
                    loader={<ListSkeleton rowCount={3} />}
                >
                    {list}
                </InfiniteScroll>
            )}
        </React.Fragment>
    );
}

export default NamespaceList;
