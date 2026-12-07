import GroupIcon from '@mui/icons-material/FolderOutlined';
import WorkspaceIcon from '@mui/icons-material/WorkspacesOutlined';
import MemberIcon from '@mui/icons-material/PeopleOutlined';
import SettingsIcon from '@mui/icons-material/SettingsOutlined';
import StateVersionIcon from '@mui/icons-material/InsertDriveFileOutlined'
import VariableIcon from '@mui/icons-material/WindowOutlined';
import UserIcon from '@mui/icons-material/PersonOutlined';
import AnnouncementIcon from '@mui/icons-material/Campaign';
import AuditIcon from '@mui/icons-material/FactCheckOutlined';
// A question mark rather than a trash can: a target the API declined to resolve is far more often one
// the viewer lost access to than one that was deleted, and the two cannot be told apart client-side.
import UnavailableResourceIcon from '@mui/icons-material/HelpOutlined';
import TharsisIcon from './TharsisIcon';
import {
    SourceMerge as VCSProviderIcon,
    RocketLaunchOutline as RunIcon,
    AccountLockOutline as ManagedIdentityIcon,
    LanConnect as ServiceAccountIcon,
    KeyVariant as KeyIcon,
    Terraform as TerraformIcon,
    RobotOutline as RunnerIcon,
    ConsoleLine as JobIcon,
    ServerNetwork as FederatedRegistryIcon,
    DeleteClockOutline as CleanupPolicyIcon,
    GhostOutline as DeletedUserIcon,
} from 'mdi-material-ui';

export {
    AuditIcon,
    CleanupPolicyIcon,
    DeletedUserIcon,
    GroupIcon,
    WorkspaceIcon,
    MemberIcon,
    MemberIcon as TeamIcon,
    MemberIcon as RoleIcon,
    SettingsIcon,
    StateVersionIcon,
    VariableIcon,
    RunIcon,
    ManagedIdentityIcon,
    ServiceAccountIcon,
    KeyIcon,
    TerraformIcon,
    VCSProviderIcon,
    RunnerIcon,
    JobIcon,
    UserIcon,
    FederatedRegistryIcon,
    AnnouncementIcon,
    TharsisIcon,
    UnavailableResourceIcon,
};
