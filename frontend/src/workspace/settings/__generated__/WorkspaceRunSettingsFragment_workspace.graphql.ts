/**
 * @generated SignedSource<<455823d689e93193b009fa7a8e7bf87d>>
 * @lightSyntaxTransform
 */

/* tslint:disable */
/* eslint-disable */
// @ts-nocheck

import { ReaderFragment } from 'relay-runtime';
export type NamespaceDependencyLockFilePrecedenceLevel = "configuration_first" | "configuration_only" | "workspace_first" | "%future added value";
import { FragmentRefs } from "relay-runtime";
export type WorkspaceRunSettingsFragment_workspace$data = {
  readonly dependencyLockFilePrecedence: {
    readonly inherited: boolean;
    readonly namespacePath: string;
    readonly value: NamespaceDependencyLockFilePrecedenceLevel;
  };
  readonly description: string;
  readonly fullPath: string;
  readonly maxJobDuration: number;
  readonly name: string;
  readonly preventDestroyPlan: boolean;
  readonly terraformVersion: string;
  readonly " $fragmentSpreads": FragmentRefs<"MaxJobDurationSettingFragment_workspace">;
  readonly " $fragmentType": "WorkspaceRunSettingsFragment_workspace";
};
export type WorkspaceRunSettingsFragment_workspace$key = {
  readonly " $data"?: WorkspaceRunSettingsFragment_workspace$data;
  readonly " $fragmentSpreads": FragmentRefs<"WorkspaceRunSettingsFragment_workspace">;
};

const node: ReaderFragment = {
  "argumentDefinitions": [],
  "kind": "Fragment",
  "metadata": null,
  "name": "WorkspaceRunSettingsFragment_workspace",
  "selections": [
    {
      "alias": null,
      "args": null,
      "kind": "ScalarField",
      "name": "name",
      "storageKey": null
    },
    {
      "alias": null,
      "args": null,
      "kind": "ScalarField",
      "name": "description",
      "storageKey": null
    },
    {
      "alias": null,
      "args": null,
      "kind": "ScalarField",
      "name": "fullPath",
      "storageKey": null
    },
    {
      "alias": null,
      "args": null,
      "kind": "ScalarField",
      "name": "maxJobDuration",
      "storageKey": null
    },
    {
      "alias": null,
      "args": null,
      "kind": "ScalarField",
      "name": "terraformVersion",
      "storageKey": null
    },
    {
      "alias": null,
      "args": null,
      "kind": "ScalarField",
      "name": "preventDestroyPlan",
      "storageKey": null
    },
    {
      "alias": null,
      "args": null,
      "concreteType": "NamespaceDependencyLockFilePrecedence",
      "kind": "LinkedField",
      "name": "dependencyLockFilePrecedence",
      "plural": false,
      "selections": [
        {
          "alias": null,
          "args": null,
          "kind": "ScalarField",
          "name": "inherited",
          "storageKey": null
        },
        {
          "alias": null,
          "args": null,
          "kind": "ScalarField",
          "name": "namespacePath",
          "storageKey": null
        },
        {
          "alias": null,
          "args": null,
          "kind": "ScalarField",
          "name": "value",
          "storageKey": null
        }
      ],
      "storageKey": null
    },
    {
      "args": null,
      "kind": "FragmentSpread",
      "name": "MaxJobDurationSettingFragment_workspace"
    }
  ],
  "type": "Workspace",
  "abstractKey": null
};

(node as any).hash = "000667eae3c0a7f93aa5ae89ddca64e3";

export default node;
