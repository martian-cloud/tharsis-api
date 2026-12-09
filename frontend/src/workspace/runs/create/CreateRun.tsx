import { Box, Button, Typography } from "@mui/material";
import graphql from 'babel-plugin-relay/macro';
import { useCallback, useMemo, useState } from "react";
import { useFragment } from "react-relay/hooks";
import { Link as RouterLink, useNavigate } from 'react-router-dom';
import ConfirmationDialog from "../../../common/ConfirmationDialog";
import { MutationError } from '../../../common/error';
import NamespaceBreadcrumbs from '../../../namespace/NamespaceBreadcrumbs';
import CreateRunForm from "./CreateRunForm";
import { useExistingConfigLoader } from "./ExistingConfigLoader";
import { canCreateRun, DEFAULT_RUN_FORM_DATA, RunFormData, validateCommonRunOptions } from "./runForm";
import { useCreateRun } from "./useCreateRun";
import { CreateRunFragment_workspace$key } from "./__generated__/CreateRunFragment_workspace.graphql";

interface Props {
    fragmentRef: CreateRunFragment_workspace$key
}

function CreateRun({ fragmentRef }: Props) {
    const navigate = useNavigate();
    const [error, setError] = useState<MutationError>();
    const [confirmDestroy, setConfirmDestroy] = useState(false);
    const [formData, setFormData] = useState<RunFormData>(DEFAULT_RUN_FORM_DATA);

    const workspace = useFragment<CreateRunFragment_workspace$key>(
        graphql`
        fragment CreateRunFragment_workspace on Workspace
        {
            id
            fullPath
            preventDestroyPlan
            workspaceVcsProviderLink {
                id
            }
            ...CreateRunFormFragment_workspace
        }
    `, fragmentRef);

    const { createRun, submitting } = useCreateRun(workspace);
    const existingConfig = useExistingConfigLoader(workspace.id);

    const update = useCallback((change: (data: RunFormData) => RunFormData) => {
        setFormData(change);
        setError(undefined);
    }, []);

    const validationErrors = useMemo(() => validateCommonRunOptions(formData), [formData]);
    const canCreate = canCreateRun(formData, { vcsLinked: !!workspace.workspaceVcsProviderLink, preventDestroyPlan: workspace.preventDestroyPlan }, validationErrors);

    const submit = async () => {
        const result = await createRun(formData);
        if ('error' in result) {
            setConfirmDestroy(false);
            setError(result.error);
        } else {
            navigate(result.path);
        }
    };

    return (
        <Box>
            <NamespaceBreadcrumbs
                namespacePath={workspace.fullPath}
                childRoutes={[
                    { title: "runs", path: 'runs' },
                    { title: "create", path: 'create' }
                ]}
            />
            <Typography variant="h5">Create Run</Typography>
            <CreateRunForm
                data={formData}
                error={error}
                fragmentRef={workspace}
                validationErrors={validationErrors}
                update={update}
                existingConfig={existingConfig}
            />
            <Box sx={{
                marginTop: 2
            }}>
                <Button
                    sx={{ marginRight: 2 }}
                    loading={submitting}
                    // A loading existing config replaces the form, so the run waits for it.
                    disabled={!canCreate || existingConfig.loading}
                    variant="outlined"
                    color="primary"
                    // Destroying resources is hard to undo, so it needs a confirmation first.
                    onClick={() => formData.runType === 'destroy' ? setConfirmDestroy(true) : submit()}
                >
                    Create Run
                </Button>
                <Button component={RouterLink} color="inherit" to={-1 as any}>Cancel</Button>
            </Box>
            {confirmDestroy && <ConfirmationDialog
                title="Create Destroy Run"
                confirmLabel="Create Destroy Run"
                confirmInProgress={submitting}
                onClose={() => !submitting && setConfirmDestroy(false)}
                onConfirm={submit}
            >
                This will create a run that plans the destruction of all resources managed by workspace <strong>{workspace.fullPath}</strong>.
                {formData.autoApply
                    ? <> <strong>Auto Apply is enabled</strong>, so the resources will be destroyed as soon as the plan completes, without waiting for manual approval.</>
                    : <> The destruction will not happen until the plan is approved and applied.</>}
            </ConfirmationDialog>}
        </Box>
    );
}

export default CreateRun
