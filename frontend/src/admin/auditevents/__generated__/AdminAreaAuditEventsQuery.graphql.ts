/**
 * @generated SignedSource<<2e92c723f93e11959a6a3b42e433f42b>>
 * @lightSyntaxTransform
 */

/* tslint:disable */
/* eslint-disable */
// @ts-nocheck

import { ConcreteRequest } from 'relay-runtime';
import { FragmentRefs } from "relay-runtime";
export type ActorType = "FEDERATED_REGISTRY" | "JOB" | "SCIM" | "SERVICE_ACCOUNT" | "SYSTEM" | "USER" | "VCS_PROVIDER" | "%future added value";
export type AuditEventOutcomeResult = "DENIED" | "FAILURE" | "SUCCESS" | "%future added value";
export type AuditEventTargetType = "ANNOUNCEMENT" | "ASYM_SIGNING_KEY" | "AUDIT_LOG" | "CLEANUP_POLICY" | "CONFIGURATION_VERSION" | "EMAIL_SUPPRESSION" | "FEDERATED_REGISTRY" | "GPG_KEY" | "GROUP" | "JOB" | "MAINTENANCE_MODE" | "MANAGED_IDENTITY" | "MANAGED_IDENTITY_ACCESS_RULE" | "NAMESPACE_MEMBERSHIP" | "PACKAGE" | "PACKAGE_VERSION" | "POLICY" | "RESOURCE_LIMIT" | "ROLE" | "RUN" | "RUNNER" | "RUNNER_SESSION" | "RUN_GATE" | "SERVICE_ACCOUNT" | "STATE_VERSION" | "TEAM" | "TERRAFORM_MODULE" | "TERRAFORM_MODULE_ATTESTATION" | "TERRAFORM_MODULE_VERSION" | "TERRAFORM_PROVIDER" | "TERRAFORM_PROVIDER_PLATFORM" | "TERRAFORM_PROVIDER_PLATFORM_MIRROR" | "TERRAFORM_PROVIDER_VERSION" | "TERRAFORM_PROVIDER_VERSION_MIRROR" | "USER" | "USER_SESSION" | "VARIABLE" | "VCS_PROVIDER" | "WORKSPACE" | "WORKSPACE_ROLE_BINDING" | "WORKSPACE_VCS_PROVIDER_LINK" | "%future added value";
export type AdminAreaAuditEventsQuery$variables = {
  actions?: ReadonlyArray<string> | null | undefined;
  actorId?: string | null | undefined;
  actorIp?: string | null | undefined;
  actorTypes?: ReadonlyArray<ActorType> | null | undefined;
  adminModeOnly?: boolean | null | undefined;
  after?: string | null | undefined;
  first?: number | null | undefined;
  includeDescendants?: boolean | null | undefined;
  namespacePath?: string | null | undefined;
  requestId?: string | null | undefined;
  resourceTypes?: ReadonlyArray<AuditEventTargetType> | null | undefined;
  results?: ReadonlyArray<AuditEventOutcomeResult> | null | undefined;
  targetId?: string | null | undefined;
  timeRangeEnd?: any | null | undefined;
  timeRangeStart?: any | null | undefined;
};
export type AdminAreaAuditEventsQuery$data = {
  readonly " $fragmentSpreads": FragmentRefs<"AdminAreaAuditEventsFragment_events">;
};
export type AdminAreaAuditEventsQuery = {
  response: AdminAreaAuditEventsQuery$data;
  variables: AdminAreaAuditEventsQuery$variables;
};

const node: ConcreteRequest = (function(){
var v0 = {
  "defaultValue": null,
  "kind": "LocalArgument",
  "name": "actions"
},
v1 = {
  "defaultValue": null,
  "kind": "LocalArgument",
  "name": "actorId"
},
v2 = {
  "defaultValue": null,
  "kind": "LocalArgument",
  "name": "actorIp"
},
v3 = {
  "defaultValue": null,
  "kind": "LocalArgument",
  "name": "actorTypes"
},
v4 = {
  "defaultValue": null,
  "kind": "LocalArgument",
  "name": "adminModeOnly"
},
v5 = {
  "defaultValue": null,
  "kind": "LocalArgument",
  "name": "after"
},
v6 = {
  "defaultValue": null,
  "kind": "LocalArgument",
  "name": "first"
},
v7 = {
  "defaultValue": null,
  "kind": "LocalArgument",
  "name": "includeDescendants"
},
v8 = {
  "defaultValue": null,
  "kind": "LocalArgument",
  "name": "namespacePath"
},
v9 = {
  "defaultValue": null,
  "kind": "LocalArgument",
  "name": "requestId"
},
v10 = {
  "defaultValue": null,
  "kind": "LocalArgument",
  "name": "resourceTypes"
},
v11 = {
  "defaultValue": null,
  "kind": "LocalArgument",
  "name": "results"
},
v12 = {
  "defaultValue": null,
  "kind": "LocalArgument",
  "name": "targetId"
},
v13 = {
  "defaultValue": null,
  "kind": "LocalArgument",
  "name": "timeRangeEnd"
},
v14 = {
  "defaultValue": null,
  "kind": "LocalArgument",
  "name": "timeRangeStart"
},
v15 = [
  {
    "kind": "Variable",
    "name": "actions",
    "variableName": "actions"
  },
  {
    "kind": "Variable",
    "name": "actorId",
    "variableName": "actorId"
  },
  {
    "kind": "Variable",
    "name": "actorIp",
    "variableName": "actorIp"
  },
  {
    "kind": "Variable",
    "name": "actorTypes",
    "variableName": "actorTypes"
  },
  {
    "kind": "Variable",
    "name": "adminModeOnly",
    "variableName": "adminModeOnly"
  },
  {
    "kind": "Variable",
    "name": "after",
    "variableName": "after"
  },
  {
    "kind": "Variable",
    "name": "first",
    "variableName": "first"
  },
  {
    "kind": "Variable",
    "name": "includeDescendants",
    "variableName": "includeDescendants"
  },
  {
    "kind": "Variable",
    "name": "namespacePath",
    "variableName": "namespacePath"
  },
  {
    "kind": "Variable",
    "name": "requestId",
    "variableName": "requestId"
  },
  {
    "kind": "Variable",
    "name": "resourceTypes",
    "variableName": "resourceTypes"
  },
  {
    "kind": "Variable",
    "name": "results",
    "variableName": "results"
  },
  {
    "kind": "Variable",
    "name": "targetId",
    "variableName": "targetId"
  },
  {
    "kind": "Variable",
    "name": "timeRangeEnd",
    "variableName": "timeRangeEnd"
  },
  {
    "kind": "Variable",
    "name": "timeRangeStart",
    "variableName": "timeRangeStart"
  }
],
v16 = {
  "alias": null,
  "args": null,
  "kind": "ScalarField",
  "name": "id",
  "storageKey": null
},
v17 = {
  "alias": null,
  "args": null,
  "kind": "ScalarField",
  "name": "__typename",
  "storageKey": null
},
v18 = {
  "alias": null,
  "args": null,
  "kind": "ScalarField",
  "name": "name",
  "storageKey": null
},
v19 = [
  (v18/*:: as any*/),
  (v16/*:: as any*/)
],
v20 = {
  "alias": null,
  "args": null,
  "kind": "ScalarField",
  "name": "type",
  "storageKey": null
},
v21 = {
  "alias": null,
  "args": null,
  "kind": "ScalarField",
  "name": "trnSnapshot",
  "storageKey": null
},
v22 = [
  {
    "alias": null,
    "args": null,
    "concreteType": "ResourceMetadata",
    "kind": "LinkedField",
    "name": "metadata",
    "plural": false,
    "selections": [
      {
        "alias": null,
        "args": null,
        "kind": "ScalarField",
        "name": "trn",
        "storageKey": null
      }
    ],
    "storageKey": null
  },
  (v16/*:: as any*/)
];
return {
  "fragment": {
    "argumentDefinitions": [
      (v0/*:: as any*/),
      (v1/*:: as any*/),
      (v2/*:: as any*/),
      (v3/*:: as any*/),
      (v4/*:: as any*/),
      (v5/*:: as any*/),
      (v6/*:: as any*/),
      (v7/*:: as any*/),
      (v8/*:: as any*/),
      (v9/*:: as any*/),
      (v10/*:: as any*/),
      (v11/*:: as any*/),
      (v12/*:: as any*/),
      (v13/*:: as any*/),
      (v14/*:: as any*/)
    ],
    "kind": "Fragment",
    "metadata": null,
    "name": "AdminAreaAuditEventsQuery",
    "selections": [
      {
        "args": null,
        "kind": "FragmentSpread",
        "name": "AdminAreaAuditEventsFragment_events"
      }
    ],
    "type": "Query",
    "abstractKey": null
  },
  "kind": "Request",
  "operation": {
    "argumentDefinitions": [
      (v6/*:: as any*/),
      (v5/*:: as any*/),
      (v14/*:: as any*/),
      (v13/*:: as any*/),
      (v0/*:: as any*/),
      (v1/*:: as any*/),
      (v3/*:: as any*/),
      (v10/*:: as any*/),
      (v11/*:: as any*/),
      (v4/*:: as any*/),
      (v12/*:: as any*/),
      (v9/*:: as any*/),
      (v2/*:: as any*/),
      (v7/*:: as any*/),
      (v8/*:: as any*/)
    ],
    "kind": "Operation",
    "name": "AdminAreaAuditEventsQuery",
    "selections": [
      {
        "alias": null,
        "args": (v15/*:: as any*/),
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
                  (v16/*:: as any*/),
                  (v17/*:: as any*/),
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
                    "concreteType": "AuditLog",
                    "kind": "LinkedField",
                    "name": "auditLog",
                    "plural": false,
                    "selections": [
                      (v16/*:: as any*/),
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
                        "selections": (v19/*:: as any*/),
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
                      (v17/*:: as any*/),
                      {
                        "kind": "TypeDiscriminator",
                        "abstractKey": "__isAuditEventDetails"
                      },
                      {
                        "kind": "InlineFragment",
                        "selections": [
                          {
                            "alias": null,
                            "args": null,
                            "kind": "ScalarField",
                            "name": "expiresAt",
                            "storageKey": null
                          }
                        ],
                        "type": "AuditEventAdminModeDetails",
                        "abstractKey": null
                      },
                      {
                        "kind": "InlineFragment",
                        "selections": [
                          {
                            "alias": null,
                            "args": null,
                            "kind": "ScalarField",
                            "name": "memberType",
                            "storageKey": null
                          },
                          {
                            "alias": null,
                            "args": null,
                            "kind": "ScalarField",
                            "name": "memberId",
                            "storageKey": null
                          },
                          {
                            "alias": null,
                            "args": null,
                            "concreteType": null,
                            "kind": "LinkedField",
                            "name": "member",
                            "plural": false,
                            "selections": [
                              (v17/*:: as any*/),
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
                                "selections": [
                                  {
                                    "alias": null,
                                    "args": null,
                                    "kind": "ScalarField",
                                    "name": "resourcePath",
                                    "storageKey": null
                                  }
                                ],
                                "type": "ServiceAccount",
                                "abstractKey": null
                              },
                              {
                                "kind": "InlineFragment",
                                "selections": [
                                  (v18/*:: as any*/)
                                ],
                                "type": "Team",
                                "abstractKey": null
                              },
                              {
                                "kind": "InlineFragment",
                                "selections": [
                                  (v16/*:: as any*/)
                                ],
                                "type": "Node",
                                "abstractKey": "__isNode"
                              }
                            ],
                            "storageKey": null
                          },
                          {
                            "alias": null,
                            "args": null,
                            "kind": "ScalarField",
                            "name": "previousRoleId",
                            "storageKey": null
                          },
                          {
                            "alias": null,
                            "args": null,
                            "concreteType": "Role",
                            "kind": "LinkedField",
                            "name": "previousRole",
                            "plural": false,
                            "selections": (v19/*:: as any*/),
                            "storageKey": null
                          },
                          {
                            "alias": null,
                            "args": null,
                            "kind": "ScalarField",
                            "name": "roleId",
                            "storageKey": null
                          },
                          {
                            "alias": null,
                            "args": null,
                            "concreteType": "Role",
                            "kind": "LinkedField",
                            "name": "role",
                            "plural": false,
                            "selections": (v19/*:: as any*/),
                            "storageKey": null
                          }
                        ],
                        "type": "AuditEventMembershipUpdateDetails",
                        "abstractKey": null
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
                      (v20/*:: as any*/),
                      {
                        "alias": null,
                        "args": null,
                        "kind": "ScalarField",
                        "name": "resourceId",
                        "storageKey": null
                      },
                      (v18/*:: as any*/),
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
                      (v16/*:: as any*/),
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
                      (v17/*:: as any*/),
                      (v20/*:: as any*/),
                      {
                        "alias": null,
                        "args": null,
                        "kind": "ScalarField",
                        "name": "principalId",
                        "storageKey": null
                      },
                      {
                        "kind": "TypeDiscriminator",
                        "abstractKey": "__isActor"
                      },
                      {
                        "kind": "InlineFragment",
                        "selections": [
                          {
                            "alias": null,
                            "args": null,
                            "concreteType": "User",
                            "kind": "LinkedField",
                            "name": "user",
                            "plural": false,
                            "selections": [
                              {
                                "alias": null,
                                "args": null,
                                "kind": "ScalarField",
                                "name": "email",
                                "storageKey": null
                              },
                              (v16/*:: as any*/)
                            ],
                            "storageKey": null
                          }
                        ],
                        "type": "UserActor",
                        "abstractKey": null
                      },
                      {
                        "kind": "InlineFragment",
                        "selections": [
                          (v21/*:: as any*/),
                          {
                            "alias": null,
                            "args": null,
                            "concreteType": "ServiceAccount",
                            "kind": "LinkedField",
                            "name": "serviceAccount",
                            "plural": false,
                            "selections": (v22/*:: as any*/),
                            "storageKey": null
                          }
                        ],
                        "type": "ServiceAccountActor",
                        "abstractKey": null
                      },
                      {
                        "kind": "InlineFragment",
                        "selections": [
                          (v21/*:: as any*/),
                          {
                            "alias": null,
                            "args": null,
                            "concreteType": "VCSProvider",
                            "kind": "LinkedField",
                            "name": "vcsProvider",
                            "plural": false,
                            "selections": (v22/*:: as any*/),
                            "storageKey": null
                          }
                        ],
                        "type": "VCSProviderActor",
                        "abstractKey": null
                      },
                      {
                        "kind": "InlineFragment",
                        "selections": [
                          (v21/*:: as any*/),
                          {
                            "alias": null,
                            "args": null,
                            "concreteType": "Job",
                            "kind": "LinkedField",
                            "name": "job",
                            "plural": false,
                            "selections": (v22/*:: as any*/),
                            "storageKey": null
                          }
                        ],
                        "type": "JobActor",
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
                "kind": "ScalarField",
                "name": "cursor",
                "storageKey": null
              }
            ],
            "storageKey": null
          },
          {
            "alias": null,
            "args": null,
            "concreteType": "PageInfo",
            "kind": "LinkedField",
            "name": "pageInfo",
            "plural": false,
            "selections": [
              {
                "alias": null,
                "args": null,
                "kind": "ScalarField",
                "name": "endCursor",
                "storageKey": null
              },
              {
                "alias": null,
                "args": null,
                "kind": "ScalarField",
                "name": "hasNextPage",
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
        "args": (v15/*:: as any*/),
        "filters": [
          "timeRangeStart",
          "timeRangeEnd",
          "actions",
          "actorId",
          "actorTypes",
          "resourceTypes",
          "results",
          "adminModeOnly",
          "targetId",
          "requestId",
          "actorIp",
          "includeDescendants",
          "namespacePath"
        ],
        "handle": "connection",
        "key": "AdminAreaAuditEvents_auditEvents",
        "kind": "LinkedHandle",
        "name": "auditEvents"
      }
    ]
  },
  "params": {
    "cacheID": "807b2adb079b6ae9f9aed8853114a22b",
    "id": null,
    "metadata": {},
    "name": "AdminAreaAuditEventsQuery",
    "operationKind": "query",
    "text": "query AdminAreaAuditEventsQuery(\n  $first: Int\n  $after: String\n  $timeRangeStart: Time\n  $timeRangeEnd: Time\n  $actions: [String!]\n  $actorId: String\n  $actorTypes: [ActorType!]\n  $resourceTypes: [AuditEventTargetType!]\n  $results: [AuditEventOutcomeResult!]\n  $adminModeOnly: Boolean\n  $targetId: ID\n  $requestId: String\n  $actorIp: String\n  $includeDescendants: Boolean\n  $namespacePath: String\n) {\n  ...AdminAreaAuditEventsFragment_events\n}\n\nfragment AdminAreaAuditEventsFragment_events on Query {\n  auditEvents(first: $first, after: $after, timeRangeStart: $timeRangeStart, timeRangeEnd: $timeRangeEnd, actions: $actions, actorId: $actorId, actorTypes: $actorTypes, resourceTypes: $resourceTypes, results: $results, adminModeOnly: $adminModeOnly, targetId: $targetId, requestId: $requestId, actorIp: $actorIp, includeDescendants: $includeDescendants, namespacePath: $namespacePath) {\n    edges {\n      node {\n        id\n        __typename\n      }\n      cursor\n    }\n    ...AuditEventListFragment_connection\n    pageInfo {\n      endCursor\n      hasNextPage\n    }\n  }\n}\n\nfragment AuditEventActorFragment_actor on Actor {\n  __isActor: __typename\n  type\n  principalId\n  ... on UserActor {\n    user {\n      email\n      id\n    }\n  }\n  ... on ServiceAccountActor {\n    trnSnapshot\n    serviceAccount {\n      metadata {\n        trn\n      }\n      id\n    }\n  }\n  ... on VCSProviderActor {\n    trnSnapshot\n    vcsProvider {\n      metadata {\n        trn\n      }\n      id\n    }\n  }\n  ... on JobActor {\n    trnSnapshot\n    job {\n      metadata {\n        trn\n      }\n      id\n    }\n  }\n}\n\nfragment AuditEventDetailsFragment_details on AuditEventDetails {\n  __isAuditEventDetails: __typename\n  __typename\n  ... on AuditEventAdminModeDetails {\n    expiresAt\n  }\n  ... on AuditEventMembershipUpdateDetails {\n    memberType\n    memberId\n    member {\n      __typename\n      ... on User {\n        username\n      }\n      ... on ServiceAccount {\n        resourcePath\n      }\n      ... on Team {\n        name\n      }\n      ... on Node {\n        __isNode: __typename\n        id\n      }\n    }\n    previousRoleId\n    previousRole {\n      name\n      id\n    }\n    roleId\n    role {\n      name\n      id\n    }\n  }\n}\n\nfragment AuditEventListFragment_connection on AuditEventConnection {\n  edges {\n    node {\n      id\n      occurredAt\n      ...AuditEventListItemFragment_event\n    }\n  }\n}\n\nfragment AuditEventListItemFragment_event on AuditEvent {\n  id\n  auditLog {\n    id\n    systemLog\n    publishedSize\n    publishedAt\n    rootGroup {\n      name\n      id\n    }\n  }\n  logIndex\n  occurredAt\n  sequencedAt\n  action\n  authMethod\n  adminMode\n  namespacePathSnapshot\n  currentNamespacePath\n  details {\n    __typename\n    ...AuditEventDetailsFragment_details\n  }\n  canonicalJson\n  eventHash\n  outcome {\n    result\n    reason\n  }\n  targets {\n    type\n    resourceId\n    name\n    groupPath\n  }\n  request {\n    id\n    ip\n    userAgent\n  }\n  actor {\n    __typename\n    type\n    principalId\n    ...AuditEventActorFragment_actor\n  }\n}\n"
  }
};
})();

(node as any).hash = "cb371799d46241d5341ba72b76d698d8";

export default node;
