/**
 * @generated SignedSource<<cb583a0db10fcf0c1a45e5d9adff79c8>>
 * @lightSyntaxTransform
 */

/* tslint:disable */
/* eslint-disable */
// @ts-nocheck

import { ReaderFragment } from 'relay-runtime';
import { FragmentRefs } from "relay-runtime";
export type GroupRunSettingsFragment_group$data = {
  readonly dependencyLockFileIgnored: {
    readonly inherited: boolean;
    readonly namespacePath: string;
    readonly value: boolean;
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
      "concreteType": "NamespaceDependencyLockFileIgnored",
      "kind": "LinkedField",
      "name": "dependencyLockFileIgnored",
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

(node as any).hash = "d7f5aea9e5481790727384fc28fda1e4";

export default node;
