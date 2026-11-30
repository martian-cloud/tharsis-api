/**
 * @generated SignedSource<<62c66df0d04e93f270c02f6c6cd2c501>>
 * @lightSyntaxTransform
 */

/* tslint:disable */
/* eslint-disable */
// @ts-nocheck

import { ReaderFragment } from 'relay-runtime';
import { FragmentRefs } from "relay-runtime";
export type AuditEventListFragment_connection$data = {
  readonly edges: ReadonlyArray<{
    readonly node: {
      readonly id: string;
      readonly occurredAt: any;
      readonly " $fragmentSpreads": FragmentRefs<"AuditEventListItemFragment_event">;
    } | null | undefined;
  } | null | undefined> | null | undefined;
  readonly " $fragmentType": "AuditEventListFragment_connection";
};
export type AuditEventListFragment_connection$key = {
  readonly " $data"?: AuditEventListFragment_connection$data;
  readonly " $fragmentSpreads": FragmentRefs<"AuditEventListFragment_connection">;
};

const node: ReaderFragment = {
  "argumentDefinitions": [],
  "kind": "Fragment",
  "metadata": null,
  "name": "AuditEventListFragment_connection",
  "selections": [
    {
      "alias": null,
      "args": null,
      "concreteType": "AuditEventEdge",
      "kind": "LinkedField",
      "name": "edges",
      "plural": true,
      "selections": [
        {
          "alias": null,
          "args": null,
          "concreteType": "AuditEvent",
          "kind": "LinkedField",
          "name": "node",
          "plural": false,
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
              "name": "occurredAt",
              "storageKey": null
            },
            {
              "args": null,
              "kind": "FragmentSpread",
              "name": "AuditEventListItemFragment_event"
            }
          ],
          "storageKey": null
        }
      ],
      "storageKey": null
    }
  ],
  "type": "AuditEventConnection",
  "abstractKey": null
};

(node as any).hash = "6c724e8aa1e7762cb2dc695e83252d16";

export default node;
