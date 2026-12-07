/**
 * @generated SignedSource<<1783cbd36347e7fbdd3a9fdb84e4b7f9>>
 * @lightSyntaxTransform
 */

/* tslint:disable */
/* eslint-disable */
// @ts-nocheck

import { ReaderFragment } from 'relay-runtime';
export type ActorType = "FEDERATED_REGISTRY" | "JOB" | "SCIM" | "SERVICE_ACCOUNT" | "SYSTEM" | "USER" | "VCS_PROVIDER" | "%future added value";
export type AuditEventOutcomeResult = "DENIED" | "FAILURE" | "SUCCESS" | "%future added value";
export type NamespaceType = "GROUP" | "WORKSPACE" | "%future added value";
import { FragmentRefs } from "relay-runtime";
export type AuditEventListItemFragment_event$data = {
  readonly action: string;
  readonly actor: {
    readonly type: ActorType;
    readonly " $fragmentSpreads": FragmentRefs<"AuditEventActorFragment_actor">;
  };
  readonly adminMode: boolean;
  readonly auditLog: {
    readonly rootGroup: {
      readonly name: string;
    } | null | undefined;
    readonly systemLog: boolean;
  } | null | undefined;
  readonly currentNamespacePath: string | null | undefined;
  readonly details: {
    readonly " $fragmentSpreads": FragmentRefs<"AuditEventDetailsFragment_summary">;
  };
  readonly id: string;
  readonly namespacePathSnapshot: string | null | undefined;
  readonly namespaceType: NamespaceType | null | undefined;
  readonly occurredAt: any;
  readonly outcome: {
    readonly result: AuditEventOutcomeResult;
  };
  readonly " $fragmentType": "AuditEventListItemFragment_event";
};
export type AuditEventListItemFragment_event$key = {
  readonly " $data"?: AuditEventListItemFragment_event$data;
  readonly " $fragmentSpreads": FragmentRefs<"AuditEventListItemFragment_event">;
};

const node: ReaderFragment = {
  "argumentDefinitions": [],
  "kind": "Fragment",
  "metadata": null,
  "name": "AuditEventListItemFragment_event",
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
      "name": "adminMode",
      "storageKey": null
    },
    {
      "alias": null,
      "args": null,
      "kind": "ScalarField",
      "name": "namespacePathSnapshot",
      "storageKey": null
    },
    {
      "alias": null,
      "args": null,
      "kind": "ScalarField",
      "name": "currentNamespacePath",
      "storageKey": null
    },
    {
      "alias": null,
      "args": null,
      "kind": "ScalarField",
      "name": "namespaceType",
      "storageKey": null
    },
    {
      "alias": null,
      "args": null,
      "concreteType": "AuditLog",
      "kind": "LinkedField",
      "name": "auditLog",
      "plural": false,
      "selections": [
        {
          "alias": null,
          "args": null,
          "kind": "ScalarField",
          "name": "systemLog",
          "storageKey": null
        },
        {
          "alias": null,
          "args": null,
          "concreteType": "Group",
          "kind": "LinkedField",
          "name": "rootGroup",
          "plural": false,
          "selections": [
            {
              "alias": null,
              "args": null,
              "kind": "ScalarField",
              "name": "name",
              "storageKey": null
            }
          ],
          "storageKey": null
        }
      ],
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
      "concreteType": "AuditEventDetails",
      "kind": "LinkedField",
      "name": "details",
      "plural": false,
      "selections": [
        {
          "args": null,
          "kind": "FragmentSpread",
          "name": "AuditEventDetailsFragment_summary"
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
          "alias": null,
          "args": null,
          "kind": "ScalarField",
          "name": "type",
          "storageKey": null
        },
        {
          "args": null,
          "kind": "FragmentSpread",
          "name": "AuditEventActorFragment_actor"
        }
      ],
      "storageKey": null
    }
  ],
  "type": "AuditEvent",
  "abstractKey": null
};

(node as any).hash = "2fc7a965001be32ee6b0af619d366f5c";

export default node;
