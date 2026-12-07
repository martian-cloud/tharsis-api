/**
 * @generated SignedSource<<6057c8fb3edae0facfc619690623974c>>
 * @lightSyntaxTransform
 */

/* tslint:disable */
/* eslint-disable */
// @ts-nocheck

import { ReaderFragment } from 'relay-runtime';
export type AuditEventOutcomeResult = "DENIED" | "FAILURE" | "SUCCESS" | "%future added value";
import { FragmentRefs } from "relay-runtime";
export type AuditEventTargetHistoryEntryFragment_event$data = {
  readonly action: string;
  readonly occurredAt: any;
  readonly outcome: {
    readonly result: AuditEventOutcomeResult;
  };
  readonly " $fragmentType": "AuditEventTargetHistoryEntryFragment_event";
};
export type AuditEventTargetHistoryEntryFragment_event$key = {
  readonly " $data"?: AuditEventTargetHistoryEntryFragment_event$data;
  readonly " $fragmentSpreads": FragmentRefs<"AuditEventTargetHistoryEntryFragment_event">;
};

const node: ReaderFragment = {
  "argumentDefinitions": [],
  "kind": "Fragment",
  "metadata": null,
  "name": "AuditEventTargetHistoryEntryFragment_event",
  "selections": [
    {
      "alias": null,
      "args": null,
      "kind": "ScalarField",
      "name": "occurredAt",
      "storageKey": null
    },
    {
      "alias": null,
      "args": null,
      "kind": "ScalarField",
      "name": "action",
      "storageKey": null
    },
    {
      "alias": null,
      "args": null,
      "concreteType": "AuditEventOutcome",
      "kind": "LinkedField",
      "name": "outcome",
      "plural": false,
      "selections": [
        {
          "alias": null,
          "args": null,
          "kind": "ScalarField",
          "name": "result",
          "storageKey": null
        }
      ],
      "storageKey": null
    }
  ],
  "type": "AuditEvent",
  "abstractKey": null
};

(node as any).hash = "38d36561d8532f58cff868d1e7ef2501";

export default node;
