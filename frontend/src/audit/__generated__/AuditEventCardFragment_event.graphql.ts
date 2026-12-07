/**
 * @generated SignedSource<<6c83b979c52efe42a57d4a713d7f641e>>
 * @lightSyntaxTransform
 */

/* tslint:disable */
/* eslint-disable */
// @ts-nocheck

import { ReaderFragment } from 'relay-runtime';
export type ActorType = "FEDERATED_REGISTRY" | "JOB" | "SCIM" | "SERVICE_ACCOUNT" | "SYSTEM" | "USER" | "VCS_PROVIDER" | "%future added value";
export type AuditEventAuthMethod = "CLIENT_SECRET" | "FEDERATED_REGISTRY_TOKEN" | "IDP_TOKEN" | "JOB_TOKEN" | "OIDC_TOKEN" | "SCIM_TOKEN" | "SERVICE_ACCOUNT_TOKEN" | "USER_SESSION" | "VCS_LINK_TOKEN" | "%future added value";
export type AuditEventOutcomeReason = "CONFLICT" | "EXPIRED_CREDENTIALS" | "FORBIDDEN" | "INTERNAL" | "INVALID_CREDENTIALS" | "INVALID_INPUT" | "LIMIT_EXCEEDED" | "NOT_FOUND" | "TRUST_POLICY_MISMATCH" | "UNAUTHENTICATED" | "%future added value";
export type AuditEventOutcomeResult = "DENIED" | "FAILURE" | "SUCCESS" | "%future added value";
export type AuditEventTargetType = "ANNOUNCEMENT" | "ASYM_SIGNING_KEY" | "AUDIT_LOG" | "CLEANUP_POLICY" | "CONFIGURATION_VERSION" | "EMAIL_SUPPRESSION" | "FEDERATED_REGISTRY" | "GPG_KEY" | "GROUP" | "JOB" | "MAINTENANCE_MODE" | "MANAGED_IDENTITY" | "MANAGED_IDENTITY_ACCESS_RULE" | "NAMESPACE_MEMBERSHIP" | "PACKAGE" | "PACKAGE_VERSION" | "POLICY" | "RESOURCE_LIMIT" | "ROLE" | "RUN" | "RUNNER" | "RUNNER_SESSION" | "RUN_GATE" | "SERVICE_ACCOUNT" | "STATE_VERSION" | "TEAM" | "TERRAFORM_MODULE" | "TERRAFORM_MODULE_ATTESTATION" | "TERRAFORM_MODULE_VERSION" | "TERRAFORM_PROVIDER" | "TERRAFORM_PROVIDER_PLATFORM" | "TERRAFORM_PROVIDER_PLATFORM_MIRROR" | "TERRAFORM_PROVIDER_VERSION" | "TERRAFORM_PROVIDER_VERSION_MIRROR" | "USER" | "USER_SESSION" | "VARIABLE" | "VCS_PROVIDER" | "WORKSPACE" | "WORKSPACE_ROLE_BINDING" | "WORKSPACE_VCS_PROVIDER_LINK" | "%future added value";
export type NamespaceType = "GROUP" | "WORKSPACE" | "%future added value";
export type RunnerType = "group" | "shared" | "%future added value";
import { FragmentRefs } from "relay-runtime";
export type AuditEventCardFragment_event$data = {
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
  readonly authMethod: AuditEventAuthMethod | null | undefined;
  readonly canonicalJson: string;
  readonly currentNamespacePath: string | null | undefined;
  readonly details: {
    readonly " $fragmentSpreads": FragmentRefs<"AuditEventDetailsFragment_details">;
  };
  readonly eventHash: string;
  readonly id: string;
  readonly logIndex: number;
  readonly namespacePathSnapshot: string | null | undefined;
  readonly namespaceType: NamespaceType | null | undefined;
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
    readonly resource: {
      readonly __typename: string;
      readonly fullPath?: string;
      readonly group?: {
        readonly fullPath: string;
      };
      readonly groupPath?: string;
      readonly hostname?: string;
      readonly id: string;
      readonly name?: string;
      readonly namespace?: {
        readonly fullPath: string;
      } | null | undefined;
      readonly namespacePath?: string;
      readonly registryNamespace?: string;
      readonly resourcePath?: string;
      readonly system?: string;
      readonly type?: RunnerType;
      readonly username?: string;
    } | null | undefined;
    readonly resourceId: string;
    readonly type: AuditEventTargetType;
  }>;
  readonly " $fragmentType": "AuditEventCardFragment_event";
};
export type AuditEventCardFragment_event$key = {
  readonly " $data"?: AuditEventCardFragment_event$data;
  readonly " $fragmentSpreads": FragmentRefs<"AuditEventCardFragment_event">;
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
v2 = [
  (v1/*:: as any*/)
],
v3 = {
  "alias": null,
  "args": null,
  "kind": "ScalarField",
  "name": "type",
  "storageKey": null
},
v4 = {
  "alias": null,
  "args": null,
  "kind": "ScalarField",
  "name": "groupPath",
  "storageKey": null
},
v5 = [
  {
    "alias": null,
    "args": null,
    "kind": "ScalarField",
    "name": "resourcePath",
    "storageKey": null
  },
  (v4/*:: as any*/)
],
v6 = [
  {
    "alias": null,
    "args": null,
    "kind": "ScalarField",
    "name": "fullPath",
    "storageKey": null
  }
],
v7 = [
  (v1/*:: as any*/),
  (v4/*:: as any*/)
],
v8 = {
  "alias": null,
  "args": null,
  "kind": "ScalarField",
  "name": "registryNamespace",
  "storageKey": null
},
v9 = [
  {
    "alias": null,
    "args": null,
    "kind": "ScalarField",
    "name": "namespacePath",
    "storageKey": null
  }
];
return {
  "argumentDefinitions": [],
  "kind": "Fragment",
  "metadata": null,
  "name": "AuditEventCardFragment_event",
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
          "selections": (v2/*:: as any*/),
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
      "kind": "ScalarField",
      "name": "namespaceType",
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
      "concreteType": "AuditEventDetails",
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
      "concreteType": "AuditEventTarget",
      "kind": "LinkedField",
      "name": "targets",
      "plural": true,
      "selections": [
        (v3/*:: as any*/),
        {
          "alias": null,
          "args": null,
          "kind": "ScalarField",
          "name": "resourceId",
          "storageKey": null
        },
        (v1/*:: as any*/),
        (v4/*:: as any*/),
        {
          "alias": null,
          "args": null,
          "concreteType": null,
          "kind": "LinkedField",
          "name": "resource",
          "plural": false,
          "selections": [
            {
              "alias": null,
              "args": null,
              "kind": "ScalarField",
              "name": "__typename",
              "storageKey": null
            },
            (v0/*:: as any*/),
            {
              "kind": "InlineFragment",
              "selections": [
                {
                  "alias": null,
                  "args": null,
                  "kind": "ScalarField",
                  "name": "username",
                  "storageKey": null
                }
              ],
              "type": "User",
              "abstractKey": null
            },
            {
              "kind": "InlineFragment",
              "selections": (v5/*:: as any*/),
              "type": "ServiceAccount",
              "abstractKey": null
            },
            {
              "kind": "InlineFragment",
              "selections": (v2/*:: as any*/),
              "type": "Team",
              "abstractKey": null
            },
            {
              "kind": "InlineFragment",
              "selections": (v6/*:: as any*/),
              "type": "Group",
              "abstractKey": null
            },
            {
              "kind": "InlineFragment",
              "selections": (v6/*:: as any*/),
              "type": "Workspace",
              "abstractKey": null
            },
            {
              "kind": "InlineFragment",
              "selections": (v2/*:: as any*/),
              "type": "Role",
              "abstractKey": null
            },
            {
              "kind": "InlineFragment",
              "selections": (v7/*:: as any*/),
              "type": "Policy",
              "abstractKey": null
            },
            {
              "kind": "InlineFragment",
              "selections": [
                {
                  "alias": null,
                  "args": null,
                  "kind": "ScalarField",
                  "name": "hostname",
                  "storageKey": null
                },
                {
                  "alias": null,
                  "args": null,
                  "concreteType": "Group",
                  "kind": "LinkedField",
                  "name": "group",
                  "plural": false,
                  "selections": (v6/*:: as any*/),
                  "storageKey": null
                }
              ],
              "type": "FederatedRegistry",
              "abstractKey": null
            },
            {
              "kind": "InlineFragment",
              "selections": (v5/*:: as any*/),
              "type": "ManagedIdentity",
              "abstractKey": null
            },
            {
              "kind": "InlineFragment",
              "selections": (v7/*:: as any*/),
              "type": "VCSProvider",
              "abstractKey": null
            },
            {
              "kind": "InlineFragment",
              "selections": [
                (v1/*:: as any*/),
                (v4/*:: as any*/),
                (v3/*:: as any*/)
              ],
              "type": "Runner",
              "abstractKey": null
            },
            {
              "kind": "InlineFragment",
              "selections": (v7/*:: as any*/),
              "type": "Package",
              "abstractKey": null
            },
            {
              "kind": "InlineFragment",
              "selections": [
                (v1/*:: as any*/),
                (v8/*:: as any*/),
                {
                  "alias": null,
                  "args": null,
                  "kind": "ScalarField",
                  "name": "system",
                  "storageKey": null
                }
              ],
              "type": "TerraformModule",
              "abstractKey": null
            },
            {
              "kind": "InlineFragment",
              "selections": [
                (v1/*:: as any*/),
                (v8/*:: as any*/)
              ],
              "type": "TerraformProvider",
              "abstractKey": null
            },
            {
              "kind": "InlineFragment",
              "selections": [
                {
                  "alias": null,
                  "args": null,
                  "concreteType": null,
                  "kind": "LinkedField",
                  "name": "namespace",
                  "plural": false,
                  "selections": (v6/*:: as any*/),
                  "storageKey": null
                }
              ],
              "type": "NamespaceMembership",
              "abstractKey": null
            },
            {
              "kind": "InlineFragment",
              "selections": (v9/*:: as any*/),
              "type": "NamespaceVariable",
              "abstractKey": null
            },
            {
              "kind": "InlineFragment",
              "selections": (v9/*:: as any*/),
              "type": "CleanupPolicy",
              "abstractKey": null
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
        (v3/*:: as any*/),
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

(node as any).hash = "3af733640f7acbbe2a361cd4ed14f8b4";

export default node;
