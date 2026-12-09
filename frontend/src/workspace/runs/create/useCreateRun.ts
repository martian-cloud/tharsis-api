import graphql from 'babel-plugin-relay/macro';
import { useContext, useState } from "react";
import { useMutation, UseMutationConfig } from "react-relay/hooks";
import { Disposable, MutationParameters } from "relay-runtime";
import AuthServiceContext from "../../../auth/AuthServiceContext";
import AuthenticationService from "../../../auth/AuthenticationService";
import { MutationError } from '../../../common/error';
import { uploadConfigVersionPackage } from "./configVersion";
import { buildCommonRunInput, isExactModuleVersion, resolvedSource, RunFormData } from "./runForm";
import { useCreateRun_ConfigVersionMutation } from "./__generated__/useCreateRun_ConfigVersionMutation.graphql";
import { useCreateRun_RunMutation } from "./__generated__/useCreateRun_RunMutation.graphql";
import { useCreateRun_VCSRunMutation } from "./__generated__/useCreateRun_VCSRunMutation.graphql";

// Where to go once the run is created, relative to the create page, or why it wasn't.
export type CreateRunResult = { path: string } | { error: MutationError };

// Carries a message to show the user out of the create sequence.
class CreateRunError extends Error {
    constructor(readonly mutationError: MutationError) {
        super(mutationError.message);
    }
}

type Problems = ReadonlyArray<{ readonly message: string }>;

const throwIfProblems = (problems: Problems) => {
    if (problems.length) {
        throw new CreateRunError({ severity: 'warning', message: problems.map(problem => problem.message).join('; ') });
    }
};

function commitAsync<T extends MutationParameters>(commit: (config: UseMutationConfig<T>) => Disposable, variables: T['variables']): Promise<T['response']> {
    return new Promise((resolve, reject) => {
        commit({ variables, onCompleted: response => resolve(response), onError: reject });
    });
}

// Creates a run from the form, including uploading a new configuration version first.
export function useCreateRun(workspace: { id: string, fullPath: string }) {
    const authService = useContext<AuthenticationService>(AuthServiceContext);
    const [submitting, setSubmitting] = useState(false);

    const [commitRun] = useMutation<useCreateRun_RunMutation>(graphql`
        mutation useCreateRun_RunMutation($input: CreateRunInput!) {
            createRun(input: $input) {
                run {
                    id
                }
                problems {
                    message
                    field
                    type
                }
            }
        }
    `);

    const [commitVCSRun] = useMutation<useCreateRun_VCSRunMutation>(graphql`
        mutation useCreateRun_VCSRunMutation($input: CreateVCSRunInput!) {
            createVCSRun(input: $input) {
                problems {
                    message
                    field
                    type
                }
            }
        }
    `);

    const [commitConfigVersion] = useMutation<useCreateRun_ConfigVersionMutation>(graphql`
        mutation useCreateRun_ConfigVersionMutation($input: CreateConfigurationVersionInput!) {
            createConfigurationVersion(input: $input) {
                configurationVersion {
                    id
                }
                problems {
                    message
                    field
                    type
                }
            }
        }
    `);

    const uploadConfigurationVersion = async (file: File | null, speculative: boolean): Promise<string> => {
        if (!file) {
            throw new Error('no file was chosen');
        }
        const response = await commitAsync(commitConfigVersion, { input: { workspacePath: workspace.fullPath, speculative } });
        throwIfProblems(response.createConfigurationVersion.problems);
        const configurationVersion = response.createConfigurationVersion.configurationVersion;
        if (!configurationVersion) {
            throw new Error('no configuration version was returned');
        }
        try {
            await uploadConfigVersionPackage(file, workspace.id, configurationVersion.id, authService);
        } catch (error) {
            throw new CreateRunError({ severity: 'warning', message: `failed to upload configuration version: ${(error as Error).message}` });
        }
        return configurationVersion.id;
    };

    const run = async (data: RunFormData): Promise<string> => {
        const source = resolvedSource(data);
        if (!source) {
            throw new Error('no source is selected');
        }
        if (!data.runType) {
            throw new Error('no run type is selected');
        }
        const common = buildCommonRunInput(data);

        if (source.kind === 'vcs') {
            const response = await commitAsync(commitVCSRun, {
                input: {
                    workspacePath: workspace.fullPath,
                    referenceName: source.options.referenceName?.trim() || undefined,
                    ...common
                }
            });
            throwIfProblems(response.createVCSRun.problems);
            // A VCS run is created asynchronously, so there is no run to open yet.
            return '../';
        }

        const runSource = source.kind === 'module'
            ? {
                // Spaces around a typed module source or version are never part of it.
                moduleSource: source.options.moduleSource.trim(),
                moduleVersion: source.options.moduleVersion?.trim() || null,
                // The API ignores prereleases for an exact version, and the form shows the option as off then.
                includeModulePrereleases: data.includeModulePrereleases && !isExactModuleVersion(source.options.moduleVersion)
            }
            : { configurationVersionId: source.options.existingId || await uploadConfigurationVersion(source.options.file, data.runType === 'plan') };

        const response = await commitAsync(commitRun, { input: { workspacePath: workspace.fullPath, ...runSource, ...common } });
        throwIfProblems(response.createRun.problems);
        if (!response.createRun.run) {
            throw new Error('no run was returned');
        }
        return `../${response.createRun.run.id}`;
    };

    const createRun = async (data: RunFormData): Promise<CreateRunResult> => {
        setSubmitting(true);
        try {
            return { path: await run(data) };
        } catch (error) {
            return {
                error: error instanceof CreateRunError
                    ? error.mutationError
                    : { severity: 'error', message: `Unexpected error occurred: ${(error as Error).message}` }
            };
        } finally {
            setSubmitting(false);
        }
    };

    return { createRun, submitting };
}
