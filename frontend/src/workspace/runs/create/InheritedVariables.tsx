import LockIcon from '@mui/icons-material/LockOutlined';
import { Box, Button, Chip, ToggleButton, ToggleButtonGroup, Typography } from '@mui/material';
import graphql from 'babel-plugin-relay/macro';
import { useMemo } from 'react';
import { useFragment, useLazyLoadQuery } from 'react-relay/hooks';
import { MASKED_VALUE, monoFontFamily } from '../../../common/DataTableCell';
import { ResponsiveRow, ResponsiveTable } from '../../../common/ResponsiveTable';
import Link from '../../../routes/Link';
import { RunVariableRow, sanitizeVariables, VariableCategory } from './runForm';
import SectionHeader from './SectionHeader';
import { InheritedVariablesFragment_workspace$key } from './__generated__/InheritedVariablesFragment_workspace.graphql';
import { InheritedVariablesQuery } from './__generated__/InheritedVariablesQuery.graphql';

// Values are masked until shown, and sensitive ones, which the form never loads, show a lock.
function variableValue(variable: { sensitive: boolean, value: string | null | undefined }, showValues: boolean) {
    if (!showValues) {
        return MASKED_VALUE;
    }
    if (variable.sensitive || variable.value === null || variable.value === undefined) {
        return <LockIcon color="disabled" />;
    }
    return variable.value;
}

// How the list is shown. The form keeps it, so it survives this list being remounted.
export type InheritedVariablesView = {
    // One category at a time. null opens on Terraform, or Environment if that's all.
    category: VariableCategory | null
    showValues: boolean
    // Collapsed by default, since most runs don't need it.
    expanded: boolean
}

export const DEFAULT_INHERITED_VARIABLES_VIEW: InheritedVariablesView = { category: null, showValues: false, expanded: false };

interface Props {
    fragmentRef: InheritedVariablesFragment_workspace$key
    // The run variables in the form, used to mark the workspace and group variables they override.
    runVariables: RunVariableRow[]
    view: InheritedVariablesView
    onViewChange: (view: InheritedVariablesView) => void
}

// InheritedVariables lists, read only, the workspace and group variables the run will use, so the user can
// see every variable the run resolves without leaving the form. They are edited on the Variables page.
function InheritedVariables({ fragmentRef, runVariables, view, onViewChange }: Props) {
    const { showValues, expanded } = view;

    const workspace = useFragment<InheritedVariablesFragment_workspace$key>(
        graphql`
        fragment InheritedVariablesFragment_workspace on Workspace
        {
            id
        }
    `, fragmentRef);

    // One variable per key and category, from the closest namespace, which the run uses unless overridden.
    // ExistingConfigLoaderQuery selects the same fields, so this reads them from the store when it can.
    const data = useLazyLoadQuery<InheritedVariablesQuery>(graphql`
        query InheritedVariablesQuery($id: String!) {
            node(id: $id) {
                ... on Workspace {
                    variables {
                        id
                        key
                        value
                        category
                        sensitive
                        namespacePath
                    }
                }
            }
        }
    `, { id: workspace.id }, { fetchPolicy: 'store-or-network' });

    const allVariables = data.node?.variables ?? [];
    const count = (c: VariableCategory) => allVariables.filter(v => v.category === c).length;
    const category: VariableCategory = view.category ??
        (count('terraform') === 0 && count('environment') > 0 ? 'environment' : 'terraform');
    const variables = allVariables.filter(v => v.category === category);

    const overridden = useMemo(
        () => new Set(sanitizeVariables(runVariables).map(v => `${v.category}:${v.key}`)),
        [runVariables]
    );

    const overriddenCount = allVariables.filter(v => overridden.has(`${v.category}:${v.key}`)).length;

    return (
        <Box>
            <SectionHeader
                title={<Box sx={{ display: 'flex', alignItems: 'center', gap: 1, flexWrap: 'wrap' }}>
                    {`Workspace and Group Variables (${allVariables.length})`}
                    {overriddenCount > 0 && <Chip color="info" size="xs" label={`${overriddenCount} overridden`} />}
                </Box>}
                divider={expanded && allVariables.length > 0}
                description={allVariables.length === 0
                    ? 'None set on this workspace or its groups.'
                    : 'Read only. A run variable with the same key and category overrides these.'}
                action={allVariables.length > 0 && <Button size="small" color="info" variant="outlined" aria-expanded={expanded} onClick={() => onViewChange({ ...view, expanded: !expanded })}>
                    {expanded ? 'Hide' : 'Show'}
                </Button>}
            />
            {expanded && allVariables.length > 0 && <Box sx={{ mt: 2 }}>
                <Box sx={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', gap: 2, flexWrap: 'wrap' }}>
                    <ToggleButtonGroup
                        size="small"
                        color="primary"
                        value={category}
                        exclusive
                        onChange={(_event, value: VariableCategory | null) => value && onViewChange({ ...view, category: value })}
                    >
                        <ToggleButton value="terraform" size="small">{`Terraform (${count('terraform')})`}</ToggleButton>
                        <ToggleButton value="environment" size="small">{`Environment (${count('environment')})`}</ToggleButton>
                    </ToggleButtonGroup>
                    {variables.length > 0 && <Button size="small" color="info" onClick={() => onViewChange({ ...view, showValues: !showValues })}>
                        {showValues ? 'Hide Values' : 'Show Values'}
                    </Button>}
                </Box>
                {variables.length === 0 && <Typography variant="body2" color="textSecondary" sx={{ mt: 1.5 }}>
                    {`No ${category} variables from the workspace or its groups.`}
                </Typography>}
                {variables.length > 0 && <Box sx={{ mt: 1 }}>
                    <ResponsiveTable ariaLabel="workspace and group variables" columns={[{ label: 'Key' }, { label: 'Value' }, { label: 'Source' }]}>
                        {variables.map(v => {
                            const isOverridden = overridden.has(`${v.category}:${v.key}`);
                            return <ResponsiveRow key={v.id} cells={[
                                {
                                    primary: true,
                                    // Only the key is dimmed, so the chips stay readable.
                                    content: <Box sx={{ fontWeight: 'bold', wordBreak: 'break-word', fontFamily: monoFontFamily }}>
                                        <Box component="span" sx={{ opacity: isOverridden ? 0.6 : 1 }}>{v.key}</Box>
                                        {v.sensitive && <Chip sx={{ ml: 1 }} color="warning" size="xs" label="Sensitive" />}
                                        {isOverridden && <Chip sx={{ ml: 1 }} color="info" size="xs" label="Overridden by run variable" />}
                                    </Box>
                                },
                                {
                                    label: 'Value',
                                    content: <Box sx={{ wordBreak: 'break-word', fontFamily: showValues ? monoFontFamily : undefined, opacity: isOverridden ? 0.6 : 1 }}>
                                        {variableValue(v, showValues)}
                                    </Box>
                                },
                                {
                                    label: 'Source',
                                    content: <Box sx={{ wordBreak: 'break-word' }}>
                                        <Link to={`/groups/${v.namespacePath}/-/variables`} color="inherit" variant="body1">{v.namespacePath}</Link>
                                    </Box>
                                },
                            ]} />;
                        })}
                    </ResponsiveTable>
                </Box>}
            </Box>}
        </Box>
    );
}

export default InheritedVariables
