import { Box, Button, CircularProgress, Collapse, Typography } from "@mui/material";
import graphql from 'babel-plugin-relay/macro';
import { ReactNode, Suspense, useState } from "react";
import { useFragment } from "react-relay/hooks";
import RunAnnotationEditor from "./RunAnnotationEditor";
import SectionHeader from "./SectionHeader";
import TargetAddressEditor from "./TargetAddressEditor";
import TerraformVersionSelect from "./TerraformVersionSelect";
import { CommonRunOptions, RunOptionErrors, sanitizeAnnotations, sanitizeTargetAddresses } from "./runForm";
import { AdvancedRunOptionsFragment_workspace$key } from "./__generated__/AdvancedRunOptionsFragment_workspace.graphql";

interface Props {
    fragmentRef: AdvancedRunOptionsFragment_workspace$key
    data: CommonRunOptions
    validationErrors: RunOptionErrors
    onChange: (patch: Partial<CommonRunOptions>) => void
}

// One advanced setting, marked "Changed" with a reset button when it differs from its default.
function SettingRow({ title, hint, changed, resetLabel = 'Reset', onReset, children }: {
    title: string
    hint: string
    changed: boolean
    resetLabel?: string
    onReset: () => void
    children: ReactNode
}) {
    return (
        <Box sx={{ mt: 3 }}>
            <Box sx={{ display: 'flex', alignItems: 'center', gap: 1, flexWrap: 'wrap' }}>
                <Typography variant="body2" sx={{ fontWeight: 500 }}>{title}</Typography>
                {changed && <>
                    <Typography variant="caption" sx={{ color: 'info.main' }}>• Changed</Typography>
                    <Button size="small" variant="text" sx={{ minWidth: 0, p: 0, textTransform: 'none' }} onClick={onReset}>
                        {resetLabel}
                    </Button>
                </>}
            </Box>
            <Typography variant="caption" color="textSecondary" sx={{ display: 'block', mb: 1 }}>{hint}</Typography>
            {children}
        </Box>
    );
}

const plural = (count: number, singular: string, pluralForm = `${singular}s`) => `${count} ${count === 1 ? singular : pluralForm}`;

// Lists the advanced options that are set, so they stay visible while the section is collapsed.
function changedOptions(data: CommonRunOptions): string[] {
    const summary: string[] = [];
    if (data.terraformVersion) {
        summary.push(`Terraform ${data.terraformVersion}`);
    }
    const targets = sanitizeTargetAddresses(data.targetAddresses).length;
    if (targets) {
        summary.push(plural(targets, 'target address', 'target addresses'));
    }
    const annotations = sanitizeAnnotations(data.annotations).length;
    if (annotations) {
        summary.push(plural(annotations, 'annotation'));
    }
    return summary;
}

// The line shown under the collapsed section: any errors first, then what is set, otherwise what is inside.
function collapsedCaption(data: CommonRunOptions, hasErrors: boolean): string {
    if (hasErrors) {
        return 'Some advanced options are invalid. Show them to fix the errors.';
    }
    const changed = changedOptions(data);
    if (changed.length) {
        return `Set: ${changed.join(', ')}`;
    }
    return 'Terraform version, target addresses, annotations';
}

// AdvancedRunOptions holds the rarely used run options in a section that is collapsed by default.
function AdvancedRunOptions({ fragmentRef, data, validationErrors, onChange }: Props) {
    const [show, setShow] = useState(false);

    const workspace = useFragment<AdvancedRunOptionsFragment_workspace$key>(
        graphql`
        fragment AdvancedRunOptionsFragment_workspace on Workspace
        {
            terraformVersion
        }
    `, fragmentRef);

    const hasErrors = validationErrors.targetAddresses.length > 0 ||
        validationErrors.annotations.length > 0 ||
        validationErrors.annotationLimits !== null;

    return (
        <Box>
            <SectionHeader
                title="Advanced Options"
                description={collapsedCaption(data, hasErrors)}
                descriptionColor={hasErrors ? 'error' : undefined}
                divider={show}
                action={<Button size="small" color="info" variant="outlined" aria-expanded={show} onClick={() => setShow(!show)}>
                    {show ? 'Hide' : 'Show'}
                </Button>}
            />
            {/* unmountOnExit also defers the Terraform version query until the section is opened. */}
            <Collapse in={show} timeout="auto" unmountOnExit>
                <Box>
                    <SettingRow
                        title="Terraform version"
                        hint="For this run only."
                        changed={data.terraformVersion !== ''}
                        onReset={() => onChange({ terraformVersion: '' })}
                    >
                        <Suspense fallback={<CircularProgress size={20} />}>
                            <TerraformVersionSelect
                                value={data.terraformVersion}
                                workspaceVersion={workspace.terraformVersion}
                                onChange={terraformVersion => onChange({ terraformVersion })} />
                        </Suspense>
                    </SettingRow>
                    {/* "Changed" counts only filled rows, the same as the collapsed caption, so an untouched
                        blank row doesn't mark the setting as changed. */}
                    <SettingRow
                        title="Target addresses"
                        hint="Limit this run to specific resources, as with Terraform's -target option. Only the resources you list and the resources they depend on are planned. Use it to troubleshoot or recover, not for routine runs."
                        changed={sanitizeTargetAddresses(data.targetAddresses).length > 0}
                        resetLabel="Clear"
                        onReset={() => onChange({ targetAddresses: [] })}
                    >
                        <TargetAddressEditor
                            targets={data.targetAddresses}
                            errors={validationErrors.targetAddresses}
                            onChange={targetAddresses => onChange({ targetAddresses })} />
                    </SettingRow>
                    <SettingRow
                        title="Annotations"
                        hint="Key-value labels saved on the run to show why it was created or where it came from, such as a ticket number with a link to it. They can't be changed after the run is created."
                        changed={sanitizeAnnotations(data.annotations).length > 0}
                        resetLabel="Clear"
                        onReset={() => onChange({ annotations: [] })}
                    >
                        <RunAnnotationEditor
                            annotations={data.annotations}
                            errors={validationErrors.annotations}
                            onChange={annotations => onChange({ annotations })} />
                        {validationErrors.annotationLimits && <Typography variant="caption" color="error" sx={{ display: 'block', mt: 1 }}>
                            {validationErrors.annotationLimits}
                        </Typography>}
                    </SettingRow>
                </Box>
            </Collapse>
        </Box>
    );
}

export default AdvancedRunOptions
