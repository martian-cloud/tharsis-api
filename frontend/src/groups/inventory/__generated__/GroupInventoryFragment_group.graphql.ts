/**
 * @generated SignedSource<<bbfdd3921592f593f82a73d6092926bd>>
 * @lightSyntaxTransform
 */

/* tslint:disable */
/* eslint-disable */
// @ts-nocheck

import { ReaderFragment } from 'relay-runtime';
import { FragmentRefs } from "relay-runtime";
export type GroupInventoryFragment_group$data = {
  readonly fullPath: string;
  readonly id: string;
  readonly " $fragmentType": "GroupInventoryFragment_group";
};
export type GroupInventoryFragment_group$key = {
  readonly " $data"?: GroupInventoryFragment_group$data;
  readonly " $fragmentSpreads": FragmentRefs<"GroupInventoryFragment_group">;
};

const node: ReaderFragment = {
  "argumentDefinitions": [],
  "kind": "Fragment",
  "metadata": null,
  "name": "GroupInventoryFragment_group",
  "selections": [
    {
      "alias": null,
      "args": null,
      "kind": "ScalarField",
      "name": "id",
      "storageKey": null
    },
    {
      "alias": null,
      "args": null,
      "kind": "ScalarField",
      "name": "fullPath",
      "storageKey": null
    }
  ],
  "type": "Group",
  "abstractKey": null
};

(node as any).hash = "e6e53bdd544db20ab1e3802e451acf15";

export default node;
