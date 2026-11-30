/**
 * @generated SignedSource<<4140ddc667f50b3650709ec9556d7afc>>
 * @lightSyntaxTransform
 */

/* tslint:disable */
/* eslint-disable */
// @ts-nocheck

import { ReaderFragment } from 'relay-runtime';
import { FragmentRefs } from "relay-runtime";
export type NamespaceAuditEventsFragment_namespace$data = {
  readonly __typename: string;
  readonly fullPath: string;
  readonly id: string;
  readonly " $fragmentType": "NamespaceAuditEventsFragment_namespace";
};
export type NamespaceAuditEventsFragment_namespace$key = {
  readonly " $data"?: NamespaceAuditEventsFragment_namespace$data;
  readonly " $fragmentSpreads": FragmentRefs<"NamespaceAuditEventsFragment_namespace">;
};

const node: ReaderFragment = {
  "argumentDefinitions": [],
  "kind": "Fragment",
  "metadata": null,
  "name": "NamespaceAuditEventsFragment_namespace",
  "selections": [
    {
      "alias": null,
      "args": null,
      "kind": "ScalarField",
      "name": "__typename",
      "storageKey": null
    },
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
  "type": "Namespace",
  "abstractKey": "__isNamespace"
};

(node as any).hash = "bc34b3611bc307c69d08e603b6ea00c7";

export default node;
