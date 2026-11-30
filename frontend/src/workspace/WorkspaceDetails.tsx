import { CircularProgress } from '@mui/material';
import Box from '@mui/material/Box';
import { PageLayoutProvider } from '../layout/PageLayoutContext';
import graphql from 'babel-plugin-relay/macro';
import { Suspense, useMemo } from 'react';
import { useFragment, useSubscription } from 'react-relay/hooks';
import { Route, Routes } from 'react-router-dom';
import { ConnectionHandler, ConnectionInterface, GraphQLSubscriptionConfig, RecordSourceProxy } from 'relay-runtime';
import NamespaceActivity from '../namespace/activity/NamespaceActivity';
import NamespaceAuditEvents from '../namespace/audit/NamespaceAuditEvents';
import NamespaceMemberships from '../namespace/members/NamespaceMemberships';
import Variables from '../namespace/variables/Variables';
import CleanupPolicies from '../namespace/cleanuppolicy/CleanupPolicies';
import ProviderMirrors from '../namespace/providermirror/ProviderMirrors';
import WorkspaceSettings from './settings/WorkspaceSettings';
import AssignedManagedIdentityList from './managedidentity/AssignedManagedIdentityList';
import AssignedPolicyList from './AssignedPolicyList';
import ConfigurationVersionDetails from './runs/ConfigurationVersionDetails';
import { GetConnections } from './runs/WorkspaceRunList';
import Runs from './runs/Runs';
import JobDetails from './runs/jobs/JobDetails';
import StateVersions from './state/StateVersions';
import VCSEvents from './vcsevents/VCSEvents';
import WorkspaceDetailsDrawer from './WorkspaceDetailsDrawer';
import WorkspaceDetailsIndex from './WorkspaceDetailsIndex';
import WorkspaceRoleBinding from './WorkspaceRoleBinding';
import { WorkspaceDetailsFragment_workspace$key } from './__generated__/WorkspaceDetailsFragment_workspace.graphql';
import { WorkspaceDetailsRunSubscription, WorkspaceDetailsRunSubscription$data } from './__generated__/WorkspaceDetailsRunSubscription.graphql';
import { WorkspaceDetailsWorkspaceEventSubscription } from './__generated__/WorkspaceDetailsWorkspaceEventSubscription.graphql';

const runSubscription = graphql`subscription WorkspaceDetailsRunSubscription($input: RunSubscriptionInput!) {
  workspaceRunEvents(input: $input) {
    action
    run {
      id
      assessment
      ...RunListItemFragment_run
      ...RunDetailsSidebarFragment_details
      ...RunDetailsPlanStageFragment_plan
      ...RunDetailsRunTaskStageFragment_taskStage
      ...RunDetailsApplyStageFragment_apply
    }
  }
}`;

const workspaceSubscription = graphql`subscription WorkspaceDetailsWorkspaceEventSubscription($input: WorkspaceSubscriptionInput!) {
  workspaceEvents(input: $input) {
      workspace {
          id
          ...WorkspaceDetailsIndexFragment_workspace
      }
  }
}`;

interface Props {
  fragmentRef: WorkspaceDetailsFragment_workspace$key
  route: string
}

function WorkspaceDetails(props: Props) {
  const { route, fragmentRef } = props;

  const data = useFragment<WorkspaceDetailsFragment_workspace$key>(
    graphql`
    fragment WorkspaceDetailsFragment_workspace on Workspace
    {
      id
      name
      description
      fullPath
      workspaceVcsProviderLink {
        id
      }
      ...WorkspaceDetailsIndexFragment_workspace
      ...AssignedPolicyListFragment_workspace
      ...AssignedManagedIdentityListFragment_workspace
      ...RunsFragment_runs
      ...ConfigurationVersionDetailsFragment_workspace
      ...StateVersionsFragment_stateVersions
      ...VCSEventsFragment_vcsEvents
      ...VariablesFragment_variables
      ...NamespaceMembershipsFragment_memberships
      ...WorkspaceSettingsFragment_workspace
      ...NamespaceActivityFragment_activity
      ...NamespaceAuditEventsFragment_namespace
      ...ProviderMirrorsFragment_namespace
      ...CleanupPoliciesFragment_namespace
      ...WorkspaceRoleBindingFragment_workspace
    }
`, fragmentRef);

  const runSubscriptionConfig = useMemo<GraphQLSubscriptionConfig<WorkspaceDetailsRunSubscription>>(() => ({
    variables: { input: { workspacePath: data.fullPath } },
    subscription: runSubscription,
    onCompleted: () => console.log("Subscription completed"),
    onError: () => console.warn("Subscription error"),
    updater: (store: RecordSourceProxy, payload: WorkspaceDetailsRunSubscription$data | null | undefined) => {
      if (!payload) {
        return;
      }
      const record = store.get(payload.workspaceRunEvents.run.id);
      if (record == null) {
        return;
      }
      GetConnections(data.id, payload.workspaceRunEvents.run.assessment).forEach(id => {
        const connectionRecord = store.get(id);
        if (connectionRecord) {
          const { NODE, EDGES } = ConnectionInterface.get();

          const recordId = record.getDataID();
          // Check if edge already exists in connection
          const nodeAlreadyExistsInConnection = connectionRecord
            .getLinkedRecords(EDGES)
            ?.some(
              edge => edge?.getLinkedRecord(NODE)?.getDataID() === recordId,
            );
          if (!nodeAlreadyExistsInConnection) {
            // Create Edge
            const edge = ConnectionHandler.createEdge(
              store,
              connectionRecord,
              record,
              'RunEdge'
            );
            if (edge) {
              // Add edge to the beginning of the connection
              ConnectionHandler.insertEdgeBefore(
                connectionRecord,
                edge,
              );
            }
          }
        }
      });
    }
  }), [data.fullPath, data.id]);

  const wsSubscriptionConfig = useMemo<GraphQLSubscriptionConfig<WorkspaceDetailsWorkspaceEventSubscription>>(() => ({
    variables: { input: { workspacePath: data.fullPath } },
    subscription: workspaceSubscription,
    onCompleted: () => console.log("Subscription completed"),
    onError: () => console.warn("Subscription error")
  }), [data.fullPath]);

  useSubscription<WorkspaceDetailsRunSubscription>(runSubscriptionConfig);
  useSubscription<WorkspaceDetailsWorkspaceEventSubscription>(wsSubscriptionConfig);

  const workspacePath = data.fullPath;

  return (
    <Box sx={{
      display: "flex"
    }}>
      <WorkspaceDetailsDrawer workspaceName={data.name} workspacePath={workspacePath} route={route} hasVCSProvider={!!data.workspaceVcsProviderLink} />
      <Box
        component="main"
        sx={{
          flexGrow: 1,
          minWidth: 0
        }}>
        <Suspense fallback={<Box
          sx={{
            width: '100%',
            height: `calc(100vh - 64px)`,
            display: 'flex',
            alignItems: 'center',
            justifyContent: 'center'
          }}
        >
          <CircularProgress />
        </Box>}>
          <PageLayoutProvider>
            <Routes>
              <Route path={`${workspacePath}/*`} element={<WorkspaceDetailsIndex fragmentRef={data} />} />
              <Route path={`${workspacePath}/-/activity/*`} element={<NamespaceActivity fragmentRef={data} />} />
              <Route path={`${workspacePath}/-/audit_events/*`} element={<NamespaceAuditEvents fragmentRef={data} />} />
              <Route path={`${workspacePath}/-/jobs/:jobId`} element={<JobDetails />} />
              <Route path={`${workspacePath}/-/runs/*`} element={<Runs fragmentRef={data} />} />
              <Route path={`${workspacePath}/-/vcs_events/*`} element={<VCSEvents fragmentRef={data} />} />
              <Route path={`${workspacePath}/-/configuration_versions/:id/*`} element={<ConfigurationVersionDetails fragmentRef={data} />} />
              <Route path={`${workspacePath}/-/state_versions/*`} element={<StateVersions fragmentRef={data} />} />
              <Route path={`${workspacePath}/-/managed_identities/*`} element={<AssignedManagedIdentityList fragmentRef={data} />} />
              <Route path={`${workspacePath}/-/policies/*`} element={<AssignedPolicyList fragmentRef={data} />} />
              <Route path={`${workspacePath}/-/variables/*`} element={<Variables fragmentRef={data} />} />
              <Route path={`${workspacePath}/-/members/*`} element={<NamespaceMemberships fragmentRef={data} />} />
              <Route path={`${workspacePath}/-/provider_mirror/*`} element={<ProviderMirrors fragmentRef={data} />} />
              <Route path={`${workspacePath}/-/cleanup_policies/*`} element={<CleanupPolicies fragmentRef={data} />} />
              <Route path={`${workspacePath}/-/role_binding/*`} element={<WorkspaceRoleBinding fragmentRef={data} />} />
              <Route path={`${workspacePath}/-/settings/*`} element={<WorkspaceSettings fragmentRef={data} />} />
            </Routes>
          </PageLayoutProvider>
        </Suspense>
      </Box>
    </Box>
  );
}

export default WorkspaceDetails;
