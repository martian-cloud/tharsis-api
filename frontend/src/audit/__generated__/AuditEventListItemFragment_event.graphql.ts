/**
 * @generated SignedSource<<201b34571eda080bbc53a47e4a310d14>>
 * @lightSyntaxTransform
 */

/* tslint:disable */
/* eslint-disable */
// @ts-nocheck

import { ReaderFragment } from 'relay-runtime';
export type ActorType = "FEDERATED_REGISTRY" | "JOB" | "SCIM" | "SERVICE_ACCOUNT" | "SYSTEM" | "USER" | "VCS_PROVIDER" | "%future added value";
export type AuditEventAuthMethod = "CLIENT_SECRET" | "FEDERATED_REGISTRY_TOKEN" | "IDP_TOKEN" | "INTERNAL" | "JOB_TOKEN" | "OIDC_TOKEN" | "SCIM_TOKEN" | "SERVICE_ACCOUNT_TOKEN" | "USER_SESSION" | "VCS_LINK_TOKEN" | "%future added value";
export type AuditEventOutcomeReason = "CONFLICT" | "EXPIRED_CREDENTIALS" | "FORBIDDEN" | "INTERNAL" | "INVALID_CREDENTIALS" | "INVALID_INPUT" | "LIMIT_EXCEEDED" | "NOT_FOUND" | "TRUST_POLICY_MISMATCH" | "UNAUTHENTICATED" | "%future added value";
export type AuditEventOutcomeResult = "DENIED" | "FAILURE" | "SUCCESS" | "%future added value";
export type AuditEventTargetType = "ANNOUNCEMENT" | "ASYM_SIGNING_KEY" | "AUDIT_LOG" | "CLEANUP_POLICY" | "CONFIGURATION_VERSION" | "EMAIL_SUPPRESSION" | "FEDERATED_REGISTRY" | "GPG_KEY" | "GROUP" | "JOB" | "MAINTENANCE_MODE" | "MANAGED_IDENTITY" | "MANAGED_IDENTITY_ACCESS_RULE" | "NAMESPACE_MEMBERSHIP" | "PACKAGE" | "PACKAGE_VERSION" | "POLICY" | "RESOURCE_LIMIT" | "ROLE" | "RUN" | "RUNNER" | "RUNNER_SESSION" | "RUN_GATE" | "SERVICE_ACCOUNT" | "STATE_VERSION" | "TEAM" | "TERRAFORM_MODULE" | "TERRAFORM_MODULE_ATTESTATION" | "TERRAFORM_MODULE_VERSION" | "TERRAFORM_PROVIDER" | "TERRAFORM_PROVIDER_PLATFORM" | "TERRAFORM_PROVIDER_PLATFORM_MIRROR" | "TERRAFORM_PROVIDER_VERSION" | "TERRAFORM_PROVIDER_VERSION_MIRROR" | "USER" | "USER_SESSION" | "VARIABLE" | "VCS_PROVIDER" | "WORKSPACE" | "WORKSPACE_ROLE_BINDING" | "WORKSPACE_VCS_PROVIDER_LINK" | "%future added value";
import { FragmentRefs } from "relay-runtime";
export type AuditEventListItemFragment_event$data = {
  readonly action: string;
  readonly actor: {
    readonly principalId: string | null | undefined;
    readonly type: ActorType;
    readonly " $fragmentSpreads": FragmentRefs<"AuditEventActorFragment_actor">;
  };
  readonly adminMode: boolean;
  readonly auditLog: {
    readonly id: string;
    readonly publishedAt: any | null | undefined;
    readonly publishedSize: number;
    readonly rootGroup: {
      readonly name: string;
    } | null | undefined;
    readonly systemLog: boolean;
  } | null | undefined;
  readonly authMethod: AuditEventAuthMethod;
  readonly canonicalJson: string;
  readonly currentNamespacePath: string | null | undefined;
  readonly details: {
    readonly " $fragmentSpreads": FragmentRefs<"AuditEventDetailsFragment_details">;
  } | null | undefined;
  readonly eventHash: string;
  readonly id: string;
  readonly logIndex: number;
  readonly namespacePathSnapshot: string | null | undefined;
  readonly occurredAt: any;
  readonly outcome: {
    readonly reason: AuditEventOutcomeReason | null | undefined;
    readonly result: AuditEventOutcomeResult;
  };
  readonly request: {
    readonly id: string | null | undefined;
    readonly ip: string | null | undefined;
    readonly userAgent: string | null | undefined;
  } | null | undefined;
  readonly sequencedAt: any;
  readonly targets: ReadonlyArray<{
    readonly groupPath: string | null | undefined;
    readonly name: string | null | undefined;
    readonly resourceId: string;
    readonly type: AuditEventTargetType;
  }>;
  readonly " $fragmentType": "AuditEventListItemFragment_event";
};
export type AuditEventListItemFragment_event$key = {
  readonly " $data"?: AuditEventListItemFragment_event$data;
  readonly " $fragmentSpreads": FragmentRefs<"AuditEventListItemFragment_event">;
};

const node: ReaderFragment = (function(){
var v0 = {
  "alias": null,
  "args": null,
  "kind": "ScalarField",
  "name": "id",
  "storageKey": null
},
v1 = {
  "alias": null,
  "args": null,
  "kind": "ScalarField",
  "name": "name",
  "storageKey": null
},
v2 = {
  "alias": null,
  "args": null,
  "kind": "ScalarField",
  "name": "type",
  "storageKey": null
};
return {
  "argumentDefinitions": [],
  "kind": "Fragment",
  "metadata": null,
  "name": "AuditEventListItemFragment_event",
  "selections": [
    (v0/*:: as any*/),
    {
      "alias": null,
      "args": null,
      "concreteType": "AuditLog",
      "kind": "LinkedField",
      "name": "auditLog",
      "plural": false,
      "selections": [
        (v0/*:: as any*/),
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
          "kind": "ScalarField",
          "name": "publishedSize",
          "storageKey": null
        },
        {
          "alias": null,
          "args": null,
          "kind": "ScalarField",
          "name": "publishedAt",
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
            (v1/*:: as any*/)
          ],
          "storageKey": null
        }
      ],
      "storageKey": null
    },
    {
      "alias": null,
      "args": null,
      "kind": "ScalarField",
      "name": "logIndex",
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
      "name": "sequencedAt",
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
      "name": "authMethod",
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
      "kind": "ScalarField",
      "name": "eventHash",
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
        },
        {
          "alias": null,
          "args": null,
          "kind": "ScalarField",
          "name": "reason",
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
        (v2/*:: as any*/),
        {
          "alias": null,
          "args": null,
          "kind": "ScalarField",
          "name": "resourceId",
          "storageKey": null
        },
        (v1/*:: as any*/),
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
      "concreteType": "AuditEventRequest",
      "kind": "LinkedField",
      "name": "request",
      "plural": false,
      "selections": [
        (v0/*:: as any*/),
        {
          "alias": null,
          "args": null,
          "kind": "ScalarField",
          "name": "ip",
          "storageKey": null
        },
        {
          "alias": null,
          "args": null,
          "kind": "ScalarField",
          "name": "userAgent",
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
        (v2/*:: as any*/),
        {
          "alias": null,
          "args": null,
          "kind": "ScalarField",
          "name": "principalId",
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
})();

(node as any).hash = "d43b9e88a80c75a9dddf854ae1e131f1";

export default node;
