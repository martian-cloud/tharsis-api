/**
 * @generated SignedSource<<1da12ffadc661d848ff346f6024334b4>>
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
  readonly actor: {
    readonly " $fragmentSpreads": FragmentRefs<"AuditEventActorFragment_actor">;
  };
  readonly canonicalJson: string;
  readonly details: {
    readonly " $fragmentSpreads": FragmentRefs<"AuditEventDetailsFragment_details">;
  } | null | undefined;
  readonly occurredAt: any;
  readonly outcome: {
    readonly result: AuditEventOutcomeResult;
  };
  readonly targets: ReadonlyArray<{
    readonly groupPath: string | null | undefined;
    readonly name: string | null | undefined;
  }>;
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
      "kind": "ScalarField",
      "name": "canonicalJson",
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
    },
    {
      "alias": null,
      "args": null,
      "concreteType": "AuditEventTarget",
      "kind": "LinkedField",
      "name": "targets",
      "plural": true,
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
          "name": "groupPath",
          "storageKey": null
        }
      ],
      "storageKey": null
    },
    {
      "alias": null,
      "args": null,
      "concreteType": null,
      "kind": "LinkedField",
      "name": "actor",
      "plural": false,
      "selections": [
        {
          "args": null,
          "kind": "FragmentSpread",
          "name": "AuditEventActorFragment_actor"
        }
      ],
      "storageKey": null
    },
    {
      "alias": null,
      "args": null,
      "concreteType": null,
      "kind": "LinkedField",
      "name": "details",
      "plural": false,
      "selections": [
        {
          "args": null,
          "kind": "FragmentSpread",
          "name": "AuditEventDetailsFragment_details"
        }
      ],
      "storageKey": null
    }
  ],
  "type": "AuditEvent",
  "abstractKey": null
};

(node as any).hash = "ff80bfec7269d5b9f5d5d1dfa084f247";

export default node;
