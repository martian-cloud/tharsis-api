/**
 * @generated SignedSource<<e6eea84fb03823929c32015747c2a3af>>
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
export type NamespaceAuditEventsQuery$variables = {
  after?: string | null | undefined;
  filter?: AuditEventFilter | null | undefined;
  first?: number | null | undefined;
  id: string;
};
export type NamespaceAuditEventsQuery$data = {
  readonly node: {
    readonly namespace: {
      readonly " $fragmentSpreads": FragmentRefs<"NamespaceAuditEventsResultsFragment_namespace">;
    } | null | undefined;
  } | null | undefined;
};
export type NamespaceAuditEventsQuery = {
  response: NamespaceAuditEventsQuery$data;
  variables: NamespaceAuditEventsQuery$variables;
};

const node: ConcreteRequest = (function(){
var v0 = {
  "defaultValue": null,
  "kind": "LocalArgument",
  "name": "after"
},
v1 = {
  "defaultValue": null,
  "kind": "LocalArgument",
  "name": "filter"
},
v2 = {
  "defaultValue": null,
  "kind": "LocalArgument",
  "name": "first"
},
v3 = {
  "defaultValue": null,
  "kind": "LocalArgument",
  "name": "id"
},
v4 = [
  {
    "kind": "Variable",
    "name": "id",
    "variableName": "id"
  }
],
v5 = {
  "alias": null,
  "args": null,
  "kind": "ScalarField",
  "name": "__typename",
  "storageKey": null
},
v6 = {
  "alias": null,
  "args": null,
  "kind": "ScalarField",
  "name": "id",
  "storageKey": null
},
v7 = [
  {
    "kind": "Variable",
    "name": "after",
    "variableName": "after"
  },
  {
    "kind": "Variable",
    "name": "filter",
    "variableName": "filter"
  },
  {
    "kind": "Variable",
    "name": "first",
    "variableName": "first"
  }
],
v8 = {
  "alias": null,
  "args": null,
  "kind": "ScalarField",
  "name": "name",
  "storageKey": null
},
v9 = [
  {
    "alias": null,
    "args": null,
    "kind": "ScalarField",
    "name": "resourcePath",
    "storageKey": null
  }
],
v10 = [
  (v8/*:: as any*/)
],
v11 = [
  (v5/*:: as any*/),
  {
    "kind": "TypeDiscriminator",
    "abstractKey": "__isAuditEventDetailValue"
  },
  {
    "kind": "InlineFragment",
    "selections": [
      {
        "alias": null,
        "args": null,
        "kind": "ScalarField",
        "name": "string",
        "storageKey": null
      }
    ],
    "type": "AuditEventStringValue",
    "abstractKey": null
  },
  {
    "kind": "InlineFragment",
    "selections": [
      {
        "alias": null,
        "args": null,
        "kind": "ScalarField",
        "name": "boolean",
        "storageKey": null
      }
    ],
    "type": "AuditEventBooleanValue",
    "abstractKey": null
  },
  {
    "kind": "InlineFragment",
    "selections": [
      {
        "alias": null,
        "args": null,
        "kind": "ScalarField",
        "name": "integer",
        "storageKey": null
      }
    ],
    "type": "AuditEventIntegerValue",
    "abstractKey": null
  },
  {
    "kind": "InlineFragment",
    "selections": [
      {
        "alias": null,
        "args": null,
        "kind": "ScalarField",
        "name": "time",
        "storageKey": null
      }
    ],
    "type": "AuditEventTimeValue",
    "abstractKey": null
  },
  {
    "kind": "InlineFragment",
    "selections": [
      {
        "alias": null,
        "args": null,
        "kind": "ScalarField",
        "name": "enum",
        "storageKey": null
      }
    ],
    "type": "AuditEventEnumValue",
    "abstractKey": null
  },
  {
    "kind": "InlineFragment",
    "selections": [
      {
        "alias": null,
        "args": null,
        "kind": "ScalarField",
        "name": "resourceType",
        "storageKey": null
      },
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
        "concreteType": null,
        "kind": "LinkedField",
        "name": "resource",
        "plural": false,
        "selections": [
          (v5/*:: as any*/),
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
            "selections": (v9/*:: as any*/),
            "type": "ServiceAccount",
            "abstractKey": null
          },
          {
            "kind": "InlineFragment",
            "selections": (v10/*:: as any*/),
            "type": "Team",
            "abstractKey": null
          },
          {
            "kind": "InlineFragment",
            "selections": [
              {
                "alias": null,
                "args": null,
                "kind": "ScalarField",
                "name": "fullPath",
                "storageKey": null
              }
            ],
            "type": "Group",
            "abstractKey": null
          },
          {
            "kind": "InlineFragment",
            "selections": (v10/*:: as any*/),
            "type": "Role",
            "abstractKey": null
          },
          {
            "kind": "InlineFragment",
            "selections": (v10/*:: as any*/),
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
              }
            ],
            "type": "FederatedRegistry",
            "abstractKey": null
          },
          {
            "kind": "InlineFragment",
            "selections": (v9/*:: as any*/),
            "type": "ManagedIdentity",
            "abstractKey": null
          },
          (v6/*:: as any*/)
        ],
        "storageKey": null
      }
    ],
    "type": "AuditEventReferenceValue",
    "abstractKey": null
  }
],
v12 = {
  "alias": null,
  "args": null,
  "kind": "ScalarField",
  "name": "trnSnapshot",
  "storageKey": null
},
v13 = [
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
  (v6/*:: as any*/)
];
return {
  "fragment": {
    "argumentDefinitions": [
      (v0/*:: as any*/),
      (v1/*:: as any*/),
      (v2/*:: as any*/),
      (v3/*:: as any*/)
    ],
    "kind": "Fragment",
    "metadata": null,
    "name": "NamespaceAuditEventsQuery",
    "selections": [
      {
        "alias": null,
        "args": (v4/*:: as any*/),
        "concreteType": null,
        "kind": "LinkedField",
        "name": "node",
        "plural": false,
        "selections": [
          {
            "fragment": {
              "kind": "InlineFragment",
              "selections": [
                {
                  "args": null,
                  "kind": "FragmentSpread",
                  "name": "NamespaceAuditEventsResultsFragment_namespace"
                }
              ],
              "type": "Namespace",
              "abstractKey": "__isNamespace"
            },
            "kind": "AliasedInlineFragmentSpread",
            "name": "namespace"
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
      (v3/*:: as any*/),
      (v2/*:: as any*/),
      (v0/*:: as any*/),
      (v1/*:: as any*/)
    ],
    "kind": "Operation",
    "name": "NamespaceAuditEventsQuery",
    "selections": [
      {
        "alias": null,
        "args": (v4/*:: as any*/),
        "concreteType": null,
        "kind": "LinkedField",
        "name": "node",
        "plural": false,
        "selections": [
          (v5/*:: as any*/),
          (v6/*:: as any*/),
          {
            "kind": "InlineFragment",
            "selections": [
              {
                "alias": null,
                "args": (v7/*:: as any*/),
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
                          (v6/*:: as any*/),
                          (v5/*:: as any*/),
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
                                  (v8/*:: as any*/),
                                  (v6/*:: as any*/)
                                ],
                                "storageKey": null
                              },
                              (v6/*:: as any*/)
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
                                "alias": null,
                                "args": null,
                                "concreteType": "AuditEventDetailChange",
                                "kind": "LinkedField",
                                "name": "changes",
                                "plural": true,
                                "selections": [
                                  (v8/*:: as any*/),
                                  {
                                    "alias": null,
                                    "args": null,
                                    "kind": "ScalarField",
                                    "name": "summary",
                                    "storageKey": null
                                  },
                                  {
                                    "alias": null,
                                    "args": null,
                                    "concreteType": null,
                                    "kind": "LinkedField",
                                    "name": "previous",
                                    "plural": false,
                                    "selections": (v11/*:: as any*/),
                                    "storageKey": null
                                  },
                                  {
                                    "alias": null,
                                    "args": null,
                                    "concreteType": null,
                                    "kind": "LinkedField",
                                    "name": "current",
                                    "plural": false,
                                    "selections": (v11/*:: as any*/),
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
                            "concreteType": null,
                            "kind": "LinkedField",
                            "name": "actor",
                            "plural": false,
                            "selections": [
                              (v5/*:: as any*/),
                              {
                                "alias": null,
                                "args": null,
                                "kind": "ScalarField",
                                "name": "type",
                                "storageKey": null
                              },
                              {
                                "kind": "TypeDiscriminator",
                                "abstractKey": "__isActor"
                              },
                              {
                                "alias": null,
                                "args": null,
                                "kind": "ScalarField",
                                "name": "principalId",
                                "storageKey": null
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
                                      (v6/*:: as any*/)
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
                                  (v12/*:: as any*/),
                                  {
                                    "alias": null,
                                    "args": null,
                                    "concreteType": "ServiceAccount",
                                    "kind": "LinkedField",
                                    "name": "serviceAccount",
                                    "plural": false,
                                    "selections": (v13/*:: as any*/),
                                    "storageKey": null
                                  }
                                ],
                                "type": "ServiceAccountActor",
                                "abstractKey": null
                              },
                              {
                                "kind": "InlineFragment",
                                "selections": [
                                  (v12/*:: as any*/),
                                  {
                                    "alias": null,
                                    "args": null,
                                    "concreteType": "VCSProvider",
                                    "kind": "LinkedField",
                                    "name": "vcsProvider",
                                    "plural": false,
                                    "selections": (v13/*:: as any*/),
                                    "storageKey": null
                                  }
                                ],
                                "type": "VCSProviderActor",
                                "abstractKey": null
                              },
                              {
                                "kind": "InlineFragment",
                                "selections": [
                                  (v12/*:: as any*/),
                                  {
                                    "alias": null,
                                    "args": null,
                                    "concreteType": "Job",
                                    "kind": "LinkedField",
                                    "name": "job",
                                    "plural": false,
                                    "selections": (v13/*:: as any*/),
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
                "args": (v7/*:: as any*/),
                "filters": [
                  "filter"
                ],
                "handle": "connection",
                "key": "NamespaceAuditEvents_auditEvents",
                "kind": "LinkedHandle",
                "name": "auditEvents"
              }
            ],
            "type": "Namespace",
            "abstractKey": "__isNamespace"
          }
        ],
        "storageKey": null
      }
    ]
  },
  "params": {
    "cacheID": "0237eba6ab655dc650ef446537ca3356",
    "id": null,
    "metadata": {},
    "name": "NamespaceAuditEventsQuery",
    "operationKind": "query",
    "text": "query NamespaceAuditEventsQuery(\n  $id: String!\n  $first: Int\n  $after: String\n  $filter: AuditEventFilter\n) {\n  node(id: $id) {\n    __typename\n    ... on Namespace {\n      __isNamespace: __typename\n      ...NamespaceAuditEventsResultsFragment_namespace\n    }\n    id\n  }\n}\n\nfragment AuditEventActorFragment_actor on Actor {\n  __isActor: __typename\n  type\n  principalId\n  ... on UserActor {\n    user {\n      email\n      id\n    }\n  }\n  ... on ServiceAccountActor {\n    trnSnapshot\n    serviceAccount {\n      metadata {\n        trn\n      }\n      id\n    }\n  }\n  ... on VCSProviderActor {\n    trnSnapshot\n    vcsProvider {\n      metadata {\n        trn\n      }\n      id\n    }\n  }\n  ... on JobActor {\n    trnSnapshot\n    job {\n      metadata {\n        trn\n      }\n      id\n    }\n  }\n}\n\nfragment AuditEventDetailsFragment_summary on AuditEventDetails {\n  changes {\n    name\n    summary\n    previous {\n      __typename\n      __isAuditEventDetailValue: __typename\n      ... on AuditEventStringValue {\n        string\n      }\n      ... on AuditEventBooleanValue {\n        boolean\n      }\n      ... on AuditEventIntegerValue {\n        integer\n      }\n      ... on AuditEventTimeValue {\n        time\n      }\n      ... on AuditEventEnumValue {\n        enum\n      }\n      ... on AuditEventReferenceValue {\n        resourceType\n        resourceId\n        resource {\n          __typename\n          ... on User {\n            username\n          }\n          ... on ServiceAccount {\n            resourcePath\n          }\n          ... on Team {\n            name\n          }\n          ... on Group {\n            fullPath\n          }\n          ... on Role {\n            name\n          }\n          ... on Policy {\n            name\n          }\n          ... on FederatedRegistry {\n            hostname\n          }\n          ... on ManagedIdentity {\n            resourcePath\n          }\n          id\n        }\n      }\n    }\n    current {\n      __typename\n      __isAuditEventDetailValue: __typename\n      ... on AuditEventStringValue {\n        string\n      }\n      ... on AuditEventBooleanValue {\n        boolean\n      }\n      ... on AuditEventIntegerValue {\n        integer\n      }\n      ... on AuditEventTimeValue {\n        time\n      }\n      ... on AuditEventEnumValue {\n        enum\n      }\n      ... on AuditEventReferenceValue {\n        resourceType\n        resourceId\n        resource {\n          __typename\n          ... on User {\n            username\n          }\n          ... on ServiceAccount {\n            resourcePath\n          }\n          ... on Team {\n            name\n          }\n          ... on Group {\n            fullPath\n          }\n          ... on Role {\n            name\n          }\n          ... on Policy {\n            name\n          }\n          ... on FederatedRegistry {\n            hostname\n          }\n          ... on ManagedIdentity {\n            resourcePath\n          }\n          id\n        }\n      }\n    }\n  }\n}\n\nfragment AuditEventListFragment_connection on AuditEventConnection {\n  edges {\n    node {\n      id\n      occurredAt\n      ...AuditEventListItemFragment_event\n    }\n  }\n}\n\nfragment AuditEventListItemFragment_event on AuditEvent {\n  id\n  occurredAt\n  action\n  adminMode\n  namespacePathSnapshot\n  currentNamespacePath\n  namespaceType\n  auditLog {\n    systemLog\n    rootGroup {\n      name\n      id\n    }\n    id\n  }\n  outcome {\n    result\n  }\n  details {\n    ...AuditEventDetailsFragment_summary\n  }\n  actor {\n    __typename\n    type\n    ...AuditEventActorFragment_actor\n  }\n}\n\nfragment NamespaceAuditEventsResultsFragment_namespace on Namespace {\n  __isNamespace: __typename\n  auditEvents(first: $first, after: $after, filter: $filter) {\n    edges {\n      node {\n        id\n        __typename\n      }\n      cursor\n    }\n    ...AuditEventListFragment_connection\n    pageInfo {\n      endCursor\n      hasNextPage\n    }\n  }\n  id\n}\n"
  }
};
})();

(node as any).hash = "5591613a9978f7e034c2a198a04f7afd";

export default node;
