/**
 * @generated SignedSource<<d8f3e114630e8d8c1eaa7699aa0863f6>>
 * @lightSyntaxTransform
 */

/* tslint:disable */
/* eslint-disable */
// @ts-nocheck

import { ConcreteRequest } from 'relay-runtime';
export type ActorType = "FEDERATED_REGISTRY" | "JOB" | "SCIM" | "SERVICE_ACCOUNT" | "SYSTEM" | "USER" | "VCS_PROVIDER" | "%future added value";
export type AuditEventOutcomeResult = "DENIED" | "FAILURE" | "SUCCESS" | "%future added value";
export type AuditEventTargetType = "ANNOUNCEMENT" | "ASYM_SIGNING_KEY" | "AUDIT_LOG" | "CLEANUP_POLICY" | "CONFIGURATION_VERSION" | "EMAIL_SUPPRESSION" | "FEDERATED_REGISTRY" | "GPG_KEY" | "GROUP" | "JOB" | "MAINTENANCE_MODE" | "MANAGED_IDENTITY" | "MANAGED_IDENTITY_ACCESS_RULE" | "NAMESPACE_MEMBERSHIP" | "PACKAGE" | "PACKAGE_VERSION" | "POLICY" | "RESOURCE_LIMIT" | "ROLE" | "RUN" | "RUNNER" | "RUNNER_SESSION" | "RUN_GATE" | "SERVICE_ACCOUNT" | "STATE_VERSION" | "TEAM" | "TERRAFORM_MODULE" | "TERRAFORM_MODULE_ATTESTATION" | "TERRAFORM_MODULE_VERSION" | "TERRAFORM_PROVIDER" | "TERRAFORM_PROVIDER_PLATFORM" | "TERRAFORM_PROVIDER_PLATFORM_MIRROR" | "TERRAFORM_PROVIDER_VERSION" | "TERRAFORM_PROVIDER_VERSION_MIRROR" | "USER" | "USER_SESSION" | "VARIABLE" | "VCS_PROVIDER" | "WORKSPACE" | "WORKSPACE_ROLE_BINDING" | "WORKSPACE_VCS_PROVIDER_LINK" | "%future added value";
export type AuditEventFilter = {
  actions?: ReadonlyArray<string> | null | undefined;
  actorId?: string | null | undefined;
  actorIp?: string | null | undefined;
  actorTypes?: ReadonlyArray<ActorType> | null | undefined;
  adminModeOnly?: boolean | null | undefined;
  exclude?: AuditEventExclusions | null | undefined;
  includeDescendants?: boolean | null | undefined;
  requestId?: string | null | undefined;
  resourceTypes?: ReadonlyArray<AuditEventTargetType> | null | undefined;
  results?: ReadonlyArray<AuditEventOutcomeResult> | null | undefined;
  targetId?: string | null | undefined;
  timeRangeEnd?: any | null | undefined;
  timeRangeStart?: any | null | undefined;
};
export type AuditEventExclusions = {
  actions?: ReadonlyArray<string> | null | undefined;
  actorId?: string | null | undefined;
  actorTypes?: ReadonlyArray<ActorType> | null | undefined;
  resourceTypes?: ReadonlyArray<AuditEventTargetType> | null | undefined;
  results?: ReadonlyArray<AuditEventOutcomeResult> | null | undefined;
};
export type useResolvedOptionsTargetQuery$variables = {
  filter: AuditEventFilter;
  namespacePath?: string | null | undefined;
};
export type useResolvedOptionsTargetQuery$data = {
  readonly auditEvents: {
    readonly edges: ReadonlyArray<{
      readonly node: {
        readonly targets: ReadonlyArray<{
          readonly groupPath: string | null | undefined;
          readonly name: string | null | undefined;
          readonly resourceId: string;
        }>;
      } | null | undefined;
    } | null | undefined> | null | undefined;
  };
};
export type useResolvedOptionsTargetQuery = {
  response: useResolvedOptionsTargetQuery$data;
  variables: useResolvedOptionsTargetQuery$variables;
};

const node: ConcreteRequest = (function(){
var v0 = {
  "defaultValue": null,
  "kind": "LocalArgument",
  "name": "filter"
},
v1 = {
  "defaultValue": null,
  "kind": "LocalArgument",
  "name": "namespacePath"
},
v2 = [
  {
    "kind": "Variable",
    "name": "filter",
    "variableName": "filter"
  },
  {
    "kind": "Literal",
    "name": "first",
    "value": 1
  },
  {
    "kind": "Variable",
    "name": "namespacePath",
    "variableName": "namespacePath"
  }
],
v3 = {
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
      "name": "resourceId",
      "storageKey": null
    },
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
};
return {
  "fragment": {
    "argumentDefinitions": [
      (v0/*:: as any*/),
      (v1/*:: as any*/)
    ],
    "kind": "Fragment",
    "metadata": null,
    "name": "useResolvedOptionsTargetQuery",
    "selections": [
      {
        "alias": null,
        "args": (v2/*:: as any*/),
        "concreteType": "AuditEventConnection",
        "kind": "LinkedField",
        "name": "auditEvents",
        "plural": false,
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
                  (v3/*:: as any*/)
                ],
                "storageKey": null
              }
            ],
            "storageKey": null
          }
        ],
        "storageKey": null
      }
    ],
    "type": "Query",
    "abstractKey": null
  },
  "kind": "Request",
  "operation": {
    "argumentDefinitions": [
      (v1/*:: as any*/),
      (v0/*:: as any*/)
    ],
    "kind": "Operation",
    "name": "useResolvedOptionsTargetQuery",
    "selections": [
      {
        "alias": null,
        "args": (v2/*:: as any*/),
        "concreteType": "AuditEventConnection",
        "kind": "LinkedField",
        "name": "auditEvents",
        "plural": false,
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
                  (v3/*:: as any*/),
                  {
                    "alias": null,
                    "args": null,
                    "kind": "ScalarField",
                    "name": "id",
                    "storageKey": null
                  }
                ],
                "storageKey": null
              }
            ],
            "storageKey": null
          }
        ],
        "storageKey": null
      }
    ]
  },
  "params": {
    "cacheID": "6fece6cab84c65007159b5cb2764e294",
    "id": null,
    "metadata": {},
    "name": "useResolvedOptionsTargetQuery",
    "operationKind": "query",
    "text": "query useResolvedOptionsTargetQuery(\n  $namespacePath: String\n  $filter: AuditEventFilter!\n) {\n  auditEvents(first: 1, namespacePath: $namespacePath, filter: $filter) {\n    edges {\n      node {\n        targets {\n          resourceId\n          name\n          groupPath\n        }\n        id\n      }\n    }\n  }\n}\n"
  }
};
})();

(node as any).hash = "1909cb48b0ce5d0342376186e8d33641";

export default node;
