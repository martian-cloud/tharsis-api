/**
 * @generated SignedSource<<985f7885766249fdb73e28c9f902446b>>
 * @lightSyntaxTransform
 */

/* tslint:disable */
/* eslint-disable */
// @ts-nocheck

import { ReaderFragment } from 'relay-runtime';
export type NamespaceDependencyLockFilePrecedenceLevel = "configuration_first" | "configuration_only" | "workspace_first" | "%future added value";
import { FragmentRefs } from "relay-runtime";
export type GroupRunSettingsFragment_group$data = {
  readonly dependencyLockFilePrecedence: {
    readonly inherited: boolean;
    readonly namespacePath: string;
    readonly value: NamespaceDependencyLockFilePrecedenceLevel;
  };
  readonly fullPath: string;
  readonly " $fragmentType": "GroupRunSettingsFragment_group";
};
export type GroupRunSettingsFragment_group$key = {
  readonly " $data"?: GroupRunSettingsFragment_group$data;
  readonly " $fragmentSpreads": FragmentRefs<"GroupRunSettingsFragment_group">;
};

const node: ReaderFragment = {
  "argumentDefinitions": [],
  "kind": "Fragment",
  "metadata": null,
  "name": "GroupRunSettingsFragment_group",
  "selections": [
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
    }
  ],
  "type": "Group",
  "abstractKey": null
};

(node as any).hash = "a5bbf5b3996695854f62e9254def5df0";

export default node;
