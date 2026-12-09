/**
 * @generated SignedSource<<c512e0db34a59d6624dfe8195bc89929>>
 * @lightSyntaxTransform
 */

/* tslint:disable */
/* eslint-disable */
// @ts-nocheck

import { ReaderFragment } from 'relay-runtime';
import { FragmentRefs } from "relay-runtime";
export type AdvancedRunOptionsFragment_workspace$data = {
  readonly terraformVersion: string;
  readonly " $fragmentType": "AdvancedRunOptionsFragment_workspace";
};
export type AdvancedRunOptionsFragment_workspace$key = {
  readonly " $data"?: AdvancedRunOptionsFragment_workspace$data;
  readonly " $fragmentSpreads": FragmentRefs<"AdvancedRunOptionsFragment_workspace">;
};

const node: ReaderFragment = {
  "argumentDefinitions": [],
  "kind": "Fragment",
  "metadata": null,
  "name": "AdvancedRunOptionsFragment_workspace",
  "selections": [
    {
      "alias": null,
      "args": null,
      "kind": "ScalarField",
      "name": "terraformVersion",
      "storageKey": null
    }
  ],
  "type": "Workspace",
  "abstractKey": null
};

(node as any).hash = "3a00f1ad2945d0d350e58fca65135848";

export default node;
