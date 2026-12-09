import { Alert, Box, TextField } from "@mui/material";
import graphql from 'babel-plugin-relay/macro';
import { ChangeEvent } from "react";
import { useFragment } from "react-relay/hooks";
import SectionHeader from "./SectionHeader";
import { VCSRunDataOptions } from "./runForm";
import { VCSWorkspaceLinkSourceFragment_workspace$key } from "./__generated__/VCSWorkspaceLinkSourceFragment_workspace.graphql";

interface Props {
    onChange: (update: (options: VCSRunDataOptions) => VCSRunDataOptions) => void
    fragmentRef: VCSWorkspaceLinkSourceFragment_workspace$key
}

function VCSWorkspaceLinkSource({ onChange, fragmentRef }: Props) {

    const workspace = useFragment<VCSWorkspaceLinkSourceFragment_workspace$key>(
        graphql`
        fragment VCSWorkspaceLinkSourceFragment_workspace on Workspace
        {
            workspaceVcsProviderLink {
                branch
            }
        }
    `, fragmentRef);

    return (workspace.workspaceVcsProviderLink ? <Box>
        <SectionHeader
            title="Select Branch"
            description="Optional. The branch to clone. Leave it empty to use the VCS workspace link's default branch." />
        <Box sx={{
            mt: 2
        }}>
            <TextField
                autoComplete="off"
                size="small"
                fullWidth
                label="Branch"
                defaultValue={workspace.workspaceVcsProviderLink.branch}
                onChange={(event: ChangeEvent<HTMLInputElement>) => {
                    const referenceName = event.target.value;
                    onChange(options => ({ ...options, referenceName }));
                }}
            />
        </Box>
    </Box> : <Alert severity="warning">
        This option is not available because this workspace is not linked to a VCS Provider.
    </Alert>);
}

export default VCSWorkspaceLinkSource
