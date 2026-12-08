import { Box, Typography } from '@mui/material';
import Drawer from '../common/Drawer';
import NamespaceList from '../groups/NamespaceList';
import HomeTeamList from './HomeTeamList';

const DRAWER_WIDTH = 350;
// The sidebar shows a few namespaces at a time, so the teams below stay in view.
const NAMESPACE_PAGE_SIZE = 7;

function HomeDrawer() {
    return (
        <Drawer
            width={DRAWER_WIDTH}
            mobileWidth={0}
            variant="permanent"
        >
            <Box sx={{
                padding: 2
            }}>
                <Box sx={{
                    mb: 4
                }}>
                    <NamespaceList
                        pagination="showMore"
                        pageSize={NAMESPACE_PAGE_SIZE}
                        dense
                        emptyState={<Box sx={{ p: 2, border: 1, borderStyle: 'dashed', borderColor: 'divider', borderRadius: 2 }}>
                            <Typography color="textSecondary" variant="body2">You are not currently a member of any groups or workspaces.</Typography>
                        </Box>}
                    />
                </Box>
                <Box>
                    <Typography
                        variant="subtitle1"
                        sx={{
                            mb: 1,
                            fontWeight: 600
                        }}>Teams</Typography>
                    <HomeTeamList />
                </Box>
            </Box>
        </Drawer>
    );
}

export default HomeDrawer;
