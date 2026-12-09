/**
 * @generated SignedSource<<fcd8d1a1cd781cd6f81f9dc2174c32ab>>
 * @lightSyntaxTransform
 */

/* tslint:disable */
/* eslint-disable */
// @ts-nocheck

import { ReaderFragment } from 'relay-runtime';
import { FragmentRefs } from "relay-runtime";
export type InheritedVariablesFragment_workspace$data = {
  readonly id: string;
  readonly " $fragmentType": "InheritedVariablesFragment_workspace";
};
export type InheritedVariablesFragment_workspace$key = {
  readonly " $data"?: InheritedVariablesFragment_workspace$data;
  readonly " $fragmentSpreads": FragmentRefs<"InheritedVariablesFragment_workspace">;
};

const node: ReaderFragment = {
  "argumentDefinitions": [],
  "kind": "Fragment",
  "metadata": null,
  "name": "InheritedVariablesFragment_workspace",
  "selections": [
    {
      "alias": null,
      "args": null,
      "kind": "ScalarField",
      "name": "id",
      "storageKey": null
    }
  ],
  "type": "Workspace",
  "abstractKey": null
};

(node as any).hash = "2c65f4d8f861876c223440d513517942";

export default node;
