import StateIcon from '@mui/icons-material/InsertDriveFileOutlined';
import MembersIcon from '@mui/icons-material/PeopleOutlined';
import SettingsIcon from '@mui/icons-material/SettingsOutlined';
import ActivityIcon from '@mui/icons-material/TimelineOutlined';
import VariablesIcon from '@mui/icons-material/WindowOutlined';
import { Box, List, ListItemButton, ListItemIcon, ListItemText, ListSubheader, Typography, useMediaQuery, useTheme } from '@mui/material';
import { alpha } from '@mui/material/styles';
import { AuditIcon } from '../common/Icons';
import { AccountLockOutline as ManagedIdentityIcon, ContentDuplicate as ProviderMirrorIcon, DeleteClockOutline as CleanupPolicyIcon, RocketLaunchOutline as RunIcon, SourceBranch as VCSEventsIcon, ShieldAccountOutline as RoleBindingIcon, ShieldLockOutline as PolicyIcon } from 'mdi-material-ui';
import { Link } from 'react-router-dom';
import Drawer from '../common/Drawer';
import NamespaceIcon from '../common/NamespaceIcon';

interface Props {
    workspacePath: string
    workspaceName: string
    route: string
    hasVCSProvider: boolean
}

const DRAWER_WIDTH = 224;

const NAV_SECTIONS = [
    {
        items: [
            { route: 'activity', label: 'Activity', icon: <ActivityIcon /> },
            { route: 'runs', label: 'Runs', icon: <RunIcon /> },
            { route: 'vcs_events', label: 'VCS Events', icon: <VCSEventsIcon /> },
            { route: 'variables', label: 'Variables', icon: <VariablesIcon /> },
            { route: 'state_versions', label: 'State Versions', icon: <StateIcon /> },
        ],
    },
    {
        label: 'Security',
        items: [
            { route: 'managed_identities', label: 'Assigned Managed Identities', icon: <ManagedIdentityIcon /> },
            { route: 'policies', label: 'Assigned Policies', icon: <PolicyIcon /> },
            { route: 'members', label: 'Members', icon: <MembersIcon /> },
            { route: 'role_binding', label: 'Role Binding', icon: <RoleBindingIcon /> },
            { route: 'audit_events', label: 'Audit Events', icon: <AuditIcon /> },
        ],
    },
    {
        label: 'Administration',
        items: [
            { route: 'provider_mirror', label: 'Provider Mirror', icon: <ProviderMirrorIcon /> },
            { route: 'cleanup_policies', label: 'Cleanup', icon: <CleanupPolicyIcon /> },
            { route: 'settings', label: 'Settings', icon: <SettingsIcon /> },
        ],
    },
];

function WorkspaceDetailsDrawer(props: Props) {
    const { route, workspaceName, workspacePath, hasVCSProvider } = props;
    const theme = useTheme();
    const fullSize = useMediaQuery(theme.breakpoints.up('md'));

    const navItemSx = {
        borderRadius: '7px',
        mx: theme.spacing(1),
        py: theme.spacing(0.375),
        px: theme.spacing(1.25),
        minHeight: 0,
        my: fullSize ? theme.spacing(0.125) : theme.spacing(2),
        position: 'relative',
        justifyContent: fullSize ? 'flex-start' : 'center',
        '& .MuiListItemIcon-root': {
            minWidth: 0,
            mr: fullSize ? theme.spacing(1.25) : 0,
            color: fullSize ? theme.palette.text.secondary : 'inherit',
            '& svg': { width: fullSize ? 16 : undefined, height: fullSize ? 16 : undefined },
        },
        '& .MuiListItemText-primary': {
            fontSize: theme.typography.body2.fontSize,
            fontWeight: 500,
            lineHeight: 1.5,
        },
        '&:hover': { background: theme.palette.action.hover },
        '&.Mui-selected': {
            background: alpha(theme.palette.primary.main, 0.08),
            '&::before': {
                content: '""',
                position: 'absolute',
                left: 0,
                top: theme.spacing(0.625),
                bottom: theme.spacing(0.625),
                width: '3px',
                borderRadius: '0 3px 3px 0',
                background: theme.palette.primary.main,
            },
            '& .MuiListItemIcon-root': { color: theme.palette.primary.main },
            '& .MuiListItemText-primary': { color: theme.palette.text.primary, fontWeight: 500 },
            '&:hover': { background: alpha(theme.palette.primary.main, 0.12) },
        },
    } as const;

    return (
        <Drawer
            width={DRAWER_WIDTH}
            mobileWidth={`calc(${theme.spacing(7)} + 1px)`}
            variant="permanent"
        >
            {/* Workspace header */}
            <Box sx={{ px: theme.spacing(1), pt: theme.spacing(1), pb: theme.spacing(0.75), borderBottom: `1px solid ${theme.palette.divider}`, mb: theme.spacing(0.25) }}>
                <ListItemButton
                    component={Link}
                    to={`/groups/${workspacePath}`}
                    selected={route === ''}
                    sx={{
                        py: theme.spacing(0.75),
                        px: theme.spacing(1),
                        borderRadius: '8px',
                        minHeight: 0,
                        gap: theme.spacing(0.5),
                        position: 'relative',
                        justifyContent: fullSize ? 'flex-start' : 'center',
                        '&:hover': { background: theme.palette.action.hover },
                        // The header doubles as the nav item for the index page
                        '&.Mui-selected': {
                            background: alpha(theme.palette.primary.main, 0.08),
                            '&::before': {
                                content: '""',
                                position: 'absolute',
                                left: 0,
                                top: theme.spacing(0.75),
                                bottom: theme.spacing(0.75),
                                width: '3px',
                                borderRadius: '0 3px 3px 0',
                                background: theme.palette.primary.main,
                            },
                            '&:hover': { background: alpha(theme.palette.primary.main, 0.12) },
                        },
                    }}
                >
                    <NamespaceIcon type="workspace" size="sm" sx={route === '' ? { color: 'primary.main' } : undefined} />
                    {fullSize && (
                        <Box sx={{ flex: 1, minWidth: 0 }}>
                            <Typography variant="subtitle2" component="div" sx={{ color: theme.palette.text.primary, whiteSpace: 'nowrap', overflow: 'hidden', textOverflow: 'ellipsis', lineHeight: 1.3 }}>
                                {workspaceName}
                            </Typography>
                            <Typography variant="caption" component="div" sx={{ color: theme.palette.text.disabled, mt: theme.spacing(0.125), lineHeight: 1 }}>
                                Workspace
                            </Typography>
                        </Box>
                    )}
                </ListItemButton>
            </Box>

            {/* Nav sections */}
            <List disablePadding sx={{ pt: theme.spacing(0.25), pb: theme.spacing(1) }}>
                {NAV_SECTIONS.map((section, idx) => (
                    <Box key={section.label ?? idx}>
                        {fullSize && section.label && (
                            <ListSubheader
                                disableSticky
                                sx={{
                                    mt: 1,
                                    px: theme.spacing(2.25),
                                    py: 0,
                                    lineHeight: '28px',
                                    fontSize: theme.typography.caption.fontSize,
                                    fontWeight: 600,
                                    letterSpacing: '0.08em',
                                    color: theme.palette.text.secondary,
                                    bgcolor: 'transparent',
                                    textTransform: 'uppercase',
                                }}
                            >
                                {section.label}
                            </ListSubheader>
                        )}
                        {section.items.filter(item => item.route !== 'vcs_events' || hasVCSProvider).map(item => (
                            <ListItemButton
                                key={item.route}
                                selected={route === item.route}
                                component={Link}
                                to={`/groups/${workspacePath}/-/${item.route}`}
                                sx={navItemSx}
                            >
                                <ListItemIcon>{item.icon}</ListItemIcon>
                                {fullSize && <ListItemText primary={item.label} />}
                            </ListItemButton>
                        ))}
                    </Box>
                ))}
            </List>
        </Drawer>
    );
}

export default WorkspaceDetailsDrawer;
