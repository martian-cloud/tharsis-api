/**
 * @generated SignedSource<<1cd912effc7e1ce1690ad247a0911a8e>>
 * @lightSyntaxTransform
 */

/* tslint:disable */
/* eslint-disable */
// @ts-nocheck

import { ConcreteRequest } from 'relay-runtime';
import { FragmentRefs } from "relay-runtime";
export type AuditEventPageQuery$variables = {
  id: string;
};
export type AuditEventPageQuery$data = {
  readonly node: {
    readonly auditEvent: {
      readonly currentNamespacePath: string | null | undefined;
      readonly metadata: {
        readonly trn: string;
      };
      readonly namespacePathSnapshot: string | null | undefined;
      readonly occurredAt: any;
      readonly " $fragmentSpreads": FragmentRefs<"AuditEventCardFragment_event" | "AuditEventListItemFragment_event">;
    } | null | undefined;
  } | null | undefined;
};
export type AuditEventPageQuery = {
  response: AuditEventPageQuery$data;
  variables: AuditEventPageQuery$variables;
};

const node: ConcreteRequest = (function(){
var v0 = [
  {
    "defaultValue": null,
    "kind": "LocalArgument",
    "name": "id"
  }
],
v1 = [
  {
    "kind": "Variable",
    "name": "id",
    "variableName": "id"
  }
],
v2 = {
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
v3 = {
  "alias": null,
  "args": null,
  "kind": "ScalarField",
  "name": "occurredAt",
  "storageKey": null
},
v4 = {
  "alias": null,
  "args": null,
  "kind": "ScalarField",
  "name": "namespacePathSnapshot",
  "storageKey": null
},
v5 = {
  "alias": null,
  "args": null,
  "kind": "ScalarField",
  "name": "currentNamespacePath",
  "storageKey": null
},
v6 = {
  "alias": null,
  "args": null,
  "kind": "ScalarField",
  "name": "__typename",
  "storageKey": null
},
v7 = {
  "alias": null,
  "args": null,
  "kind": "ScalarField",
  "name": "id",
  "storageKey": null
},
v8 = {
  "alias": null,
  "args": null,
  "kind": "ScalarField",
  "name": "name",
  "storageKey": null
},
v9 = {
  "kind": "TypeDiscriminator",
  "abstractKey": "__isAuditEventDetailValue"
},
v10 = {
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
v11 = {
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
v12 = {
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
v13 = {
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
v14 = {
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
v15 = {
  "alias": null,
  "args": null,
  "kind": "ScalarField",
  "name": "resourceId",
  "storageKey": null
},
v16 = {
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
v17 = {
  "alias": null,
  "args": null,
  "kind": "ScalarField",
  "name": "resourcePath",
  "storageKey": null
},
v18 = [
  (v17/*:: as any*/)
],
v19 = [
  (v8/*:: as any*/)
],
v20 = {
  "kind": "InlineFragment",
  "selections": (v19/*:: as any*/),
  "type": "Team",
  "abstractKey": null
},
v21 = {
  "alias": null,
  "args": null,
  "kind": "ScalarField",
  "name": "fullPath",
  "storageKey": null
},
v22 = [
  (v21/*:: as any*/)
],
v23 = {
  "kind": "InlineFragment",
  "selections": (v22/*:: as any*/),
  "type": "Group",
  "abstractKey": null
},
v24 = {
  "kind": "InlineFragment",
  "selections": (v19/*:: as any*/),
  "type": "Role",
  "abstractKey": null
},
v25 = {
  "alias": null,
  "args": null,
  "kind": "ScalarField",
  "name": "hostname",
  "storageKey": null
},
v26 = {
  "kind": "InlineFragment",
  "selections": [
    {
      "alias": null,
      "args": null,
      "kind": "ScalarField",
      "name": "resourceType",
      "storageKey": null
    },
    (v15/*:: as any*/),
    {
      "alias": null,
      "args": null,
      "concreteType": null,
      "kind": "LinkedField",
      "name": "resource",
      "plural": false,
      "selections": [
        (v6/*:: as any*/),
        (v16/*:: as any*/),
        {
          "kind": "InlineFragment",
          "selections": (v18/*:: as any*/),
          "type": "ServiceAccount",
          "abstractKey": null
        },
        (v20/*:: as any*/),
        (v23/*:: as any*/),
        (v24/*:: as any*/),
        {
          "kind": "InlineFragment",
          "selections": (v19/*:: as any*/),
          "type": "Policy",
          "abstractKey": null
        },
        {
          "kind": "InlineFragment",
          "selections": [
            (v25/*:: as any*/)
          ],
          "type": "FederatedRegistry",
          "abstractKey": null
        },
        {
          "kind": "InlineFragment",
          "selections": (v18/*:: as any*/),
          "type": "ManagedIdentity",
          "abstractKey": null
        },
        (v7/*:: as any*/)
      ],
      "storageKey": null
    }
  ],
  "type": "AuditEventReferenceValue",
  "abstractKey": null
},
v27 = [
  (v6/*:: as any*/),
  (v9/*:: as any*/),
  (v10/*:: as any*/),
  (v11/*:: as any*/),
  (v12/*:: as any*/),
  (v13/*:: as any*/),
  (v14/*:: as any*/),
  (v26/*:: as any*/)
],
v28 = {
  "kind": "InlineFragment",
  "selections": [
    {
      "alias": null,
      "args": null,
      "concreteType": null,
      "kind": "LinkedField",
      "name": "items",
      "plural": true,
      "selections": (v27/*:: as any*/),
      "storageKey": null
    }
  ],
  "type": "AuditEventListValue",
  "abstractKey": null
},
v29 = [
  (v6/*:: as any*/),
  (v9/*:: as any*/),
  (v10/*:: as any*/),
  (v11/*:: as any*/),
  (v12/*:: as any*/),
  (v13/*:: as any*/),
  (v14/*:: as any*/),
  (v26/*:: as any*/),
  (v28/*:: as any*/)
],
v30 = {
  "alias": null,
  "args": null,
  "kind": "ScalarField",
  "name": "type",
  "storageKey": null
},
v31 = {
  "alias": null,
  "args": null,
  "kind": "ScalarField",
  "name": "trnSnapshot",
  "storageKey": null
},
v32 = [
  (v2/*:: as any*/),
  (v7/*:: as any*/)
],
v33 = {
  "alias": null,
  "args": null,
  "kind": "ScalarField",
  "name": "groupPath",
  "storageKey": null
},
v34 = [
  (v17/*:: as any*/),
  (v33/*:: as any*/)
],
v35 = [
  (v8/*:: as any*/),
  (v33/*:: as any*/)
],
v36 = {
  "alias": null,
  "args": null,
  "kind": "ScalarField",
  "name": "registryNamespace",
  "storageKey": null
},
v37 = [
  {
    "alias": null,
    "args": null,
    "kind": "ScalarField",
    "name": "namespacePath",
    "storageKey": null
  }
];
return {
  "fragment": {
    "argumentDefinitions": (v0/*:: as any*/),
    "kind": "Fragment",
    "metadata": null,
    "name": "AuditEventPageQuery",
    "selections": [
      {
        "alias": null,
        "args": (v1/*:: as any*/),
        "concreteType": null,
        "kind": "LinkedField",
        "name": "node",
        "plural": false,
        "selections": [
          {
            "fragment": {
              "kind": "InlineFragment",
              "selections": [
                (v2/*:: as any*/),
                (v3/*:: as any*/),
                (v4/*:: as any*/),
                (v5/*:: as any*/),
                {
                  "args": null,
                  "kind": "FragmentSpread",
                  "name": "AuditEventListItemFragment_event"
                },
                {
                  "args": null,
                  "kind": "FragmentSpread",
                  "name": "AuditEventCardFragment_event"
                }
              ],
              "type": "AuditEvent",
              "abstractKey": null
            },
            "kind": "AliasedInlineFragmentSpread",
            "name": "auditEvent"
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
    "argumentDefinitions": (v0/*:: as any*/),
    "kind": "Operation",
    "name": "AuditEventPageQuery",
    "selections": [
      {
        "alias": null,
        "args": (v1/*:: as any*/),
        "concreteType": null,
        "kind": "LinkedField",
        "name": "node",
        "plural": false,
        "selections": [
          (v6/*:: as any*/),
          (v7/*:: as any*/),
          {
            "kind": "InlineFragment",
            "selections": [
              (v2/*:: as any*/),
              (v3/*:: as any*/),
              (v4/*:: as any*/),
              (v5/*:: as any*/),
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
                      (v7/*:: as any*/)
                    ],
                    "storageKey": null
                  },
                  (v7/*:: as any*/),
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
                        "selections": (v29/*:: as any*/),
                        "storageKey": null
                      },
                      {
                        "alias": null,
                        "args": null,
                        "concreteType": null,
                        "kind": "LinkedField",
                        "name": "current",
                        "plural": false,
                        "selections": (v29/*:: as any*/),
                        "storageKey": null
                      }
                    ],
                    "storageKey": null
                  },
                  {
                    "alias": null,
                    "args": null,
                    "kind": "ScalarField",
                    "name": "changedFields",
                    "storageKey": null
                  },
                  {
                    "alias": null,
                    "args": null,
                    "concreteType": "AuditEventDetailField",
                    "kind": "LinkedField",
                    "name": "fields",
                    "plural": true,
                    "selections": [
                      (v8/*:: as any*/),
                      {
                        "alias": null,
                        "args": null,
                        "concreteType": null,
                        "kind": "LinkedField",
                        "name": "value",
                        "plural": false,
                        "selections": [
                          (v6/*:: as any*/),
                          (v9/*:: as any*/),
                          (v10/*:: as any*/),
                          (v11/*:: as any*/),
                          (v12/*:: as any*/),
                          (v13/*:: as any*/),
                          (v14/*:: as any*/),
                          (v26/*:: as any*/),
                          {
                            "kind": "InlineFragment",
                            "selections": [
                              {
                                "alias": null,
                                "args": null,
                                "concreteType": null,
                                "kind": "LinkedField",
                                "name": "items",
                                "plural": true,
                                "selections": [
                                  (v6/*:: as any*/),
                                  (v9/*:: as any*/),
                                  (v10/*:: as any*/),
                                  (v11/*:: as any*/),
                                  (v12/*:: as any*/),
                                  (v13/*:: as any*/),
                                  (v14/*:: as any*/),
                                  (v26/*:: as any*/),
                                  {
                                    "kind": "InlineFragment",
                                    "selections": [
                                      {
                                        "alias": null,
                                        "args": null,
                                        "concreteType": "AuditEventDetailField",
                                        "kind": "LinkedField",
                                        "name": "fields",
                                        "plural": true,
                                        "selections": [
                                          (v8/*:: as any*/),
                                          {
                                            "alias": null,
                                            "args": null,
                                            "concreteType": null,
                                            "kind": "LinkedField",
                                            "name": "value",
                                            "plural": false,
                                            "selections": (v29/*:: as any*/),
                                            "storageKey": null
                                          }
                                        ],
                                        "storageKey": null
                                      }
                                    ],
                                    "type": "AuditEventObjectValue",
                                    "abstractKey": null
                                  }
                                ],
                                "storageKey": null
                              }
                            ],
                            "type": "AuditEventListValue",
                            "abstractKey": null
                          },
                          {
                            "kind": "InlineFragment",
                            "selections": [
                              {
                                "alias": null,
                                "args": null,
                                "concreteType": "AuditEventDetailField",
                                "kind": "LinkedField",
                                "name": "fields",
                                "plural": true,
                                "selections": [
                                  (v8/*:: as any*/),
                                  {
                                    "alias": null,
                                    "args": null,
                                    "concreteType": null,
                                    "kind": "LinkedField",
                                    "name": "value",
                                    "plural": false,
                                    "selections": [
                                      (v6/*:: as any*/),
                                      (v9/*:: as any*/),
                                      (v10/*:: as any*/),
                                      (v11/*:: as any*/),
                                      (v12/*:: as any*/),
                                      (v13/*:: as any*/),
                                      (v14/*:: as any*/),
                                      (v26/*:: as any*/),
                                      (v28/*:: as any*/),
                                      {
                                        "kind": "InlineFragment",
                                        "selections": [
                                          {
                                            "alias": null,
                                            "args": null,
                                            "concreteType": "AuditEventDetailField",
                                            "kind": "LinkedField",
                                            "name": "fields",
                                            "plural": true,
                                            "selections": [
                                              (v8/*:: as any*/),
                                              {
                                                "alias": null,
                                                "args": null,
                                                "concreteType": null,
                                                "kind": "LinkedField",
                                                "name": "value",
                                                "plural": false,
                                                "selections": (v27/*:: as any*/),
                                                "storageKey": null
                                              }
                                            ],
                                            "storageKey": null
                                          }
                                        ],
                                        "type": "AuditEventObjectValue",
                                        "abstractKey": null
                                      }
                                    ],
                                    "storageKey": null
                                  }
                                ],
                                "storageKey": null
                              }
                            ],
                            "type": "AuditEventObjectValue",
                            "abstractKey": null
                          }
                        ],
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
                  (v6/*:: as any*/),
                  (v30/*:: as any*/),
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
                          (v7/*:: as any*/)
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
                      (v31/*:: as any*/),
                      {
                        "alias": null,
                        "args": null,
                        "concreteType": "ServiceAccount",
                        "kind": "LinkedField",
                        "name": "serviceAccount",
                        "plural": false,
                        "selections": (v32/*:: as any*/),
                        "storageKey": null
                      }
                    ],
                    "type": "ServiceAccountActor",
                    "abstractKey": null
                  },
                  {
                    "kind": "InlineFragment",
                    "selections": [
                      (v31/*:: as any*/),
                      {
                        "alias": null,
                        "args": null,
                        "concreteType": "VCSProvider",
                        "kind": "LinkedField",
                        "name": "vcsProvider",
                        "plural": false,
                        "selections": (v32/*:: as any*/),
                        "storageKey": null
                      }
                    ],
                    "type": "VCSProviderActor",
                    "abstractKey": null
                  },
                  {
                    "kind": "InlineFragment",
                    "selections": [
                      (v31/*:: as any*/),
                      {
                        "alias": null,
                        "args": null,
                        "concreteType": "Job",
                        "kind": "LinkedField",
                        "name": "job",
                        "plural": false,
                        "selections": (v32/*:: as any*/),
                        "storageKey": null
                      }
                    ],
                    "type": "JobActor",
                    "abstractKey": null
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
                "name": "authMethod",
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
                "concreteType": "AuditEventTarget",
                "kind": "LinkedField",
                "name": "targets",
                "plural": true,
                "selections": [
                  (v30/*:: as any*/),
                  (v15/*:: as any*/),
                  (v8/*:: as any*/),
                  (v33/*:: as any*/),
                  {
                    "alias": null,
                    "args": null,
                    "concreteType": null,
                    "kind": "LinkedField",
                    "name": "resource",
                    "plural": false,
                    "selections": [
                      (v6/*:: as any*/),
                      (v7/*:: as any*/),
                      (v16/*:: as any*/),
                      {
                        "kind": "InlineFragment",
                        "selections": (v34/*:: as any*/),
                        "type": "ServiceAccount",
                        "abstractKey": null
                      },
                      (v20/*:: as any*/),
                      (v23/*:: as any*/),
                      {
                        "kind": "InlineFragment",
                        "selections": (v22/*:: as any*/),
                        "type": "Workspace",
                        "abstractKey": null
                      },
                      (v24/*:: as any*/),
                      {
                        "kind": "InlineFragment",
                        "selections": (v35/*:: as any*/),
                        "type": "Policy",
                        "abstractKey": null
                      },
                      {
                        "kind": "InlineFragment",
                        "selections": [
                          (v25/*:: as any*/),
                          {
                            "alias": null,
                            "args": null,
                            "concreteType": "Group",
                            "kind": "LinkedField",
                            "name": "group",
                            "plural": false,
                            "selections": [
                              (v21/*:: as any*/),
                              (v7/*:: as any*/)
                            ],
                            "storageKey": null
                          }
                        ],
                        "type": "FederatedRegistry",
                        "abstractKey": null
                      },
                      {
                        "kind": "InlineFragment",
                        "selections": (v34/*:: as any*/),
                        "type": "ManagedIdentity",
                        "abstractKey": null
                      },
                      {
                        "kind": "InlineFragment",
                        "selections": (v35/*:: as any*/),
                        "type": "VCSProvider",
                        "abstractKey": null
                      },
                      {
                        "kind": "InlineFragment",
                        "selections": [
                          (v8/*:: as any*/),
                          (v33/*:: as any*/),
                          (v30/*:: as any*/)
                        ],
                        "type": "Runner",
                        "abstractKey": null
                      },
                      {
                        "kind": "InlineFragment",
                        "selections": (v35/*:: as any*/),
                        "type": "Package",
                        "abstractKey": null
                      },
                      {
                        "kind": "InlineFragment",
                        "selections": [
                          (v8/*:: as any*/),
                          (v36/*:: as any*/),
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
                          (v8/*:: as any*/),
                          (v36/*:: as any*/)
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
                            "selections": [
                              (v6/*:: as any*/),
                              (v21/*:: as any*/),
                              (v7/*:: as any*/)
                            ],
                            "storageKey": null
                          }
                        ],
                        "type": "NamespaceMembership",
                        "abstractKey": null
                      },
                      {
                        "kind": "InlineFragment",
                        "selections": (v37/*:: as any*/),
                        "type": "NamespaceVariable",
                        "abstractKey": null
                      },
                      {
                        "kind": "InlineFragment",
                        "selections": (v37/*:: as any*/),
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
                  (v7/*:: as any*/),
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
              }
            ],
            "type": "AuditEvent",
            "abstractKey": null
          }
        ],
        "storageKey": null
      }
    ]
  },
  "params": {
    "cacheID": "917d8cdf868898bc4f5b28f078dec458",
    "id": null,
    "metadata": {},
    "name": "AuditEventPageQuery",
    "operationKind": "query",
    "text": "query AuditEventPageQuery(\n  $id: String!\n) {\n  node(id: $id) {\n    __typename\n    ... on AuditEvent {\n      metadata {\n        trn\n      }\n      occurredAt\n      namespacePathSnapshot\n      currentNamespacePath\n      ...AuditEventListItemFragment_event\n      ...AuditEventCardFragment_event\n    }\n    id\n  }\n}\n\nfragment AuditEventActorFragment_actor on Actor {\n  __isActor: __typename\n  type\n  principalId\n  ... on UserActor {\n    user {\n      email\n      id\n    }\n  }\n  ... on ServiceAccountActor {\n    trnSnapshot\n    serviceAccount {\n      metadata {\n        trn\n      }\n      id\n    }\n  }\n  ... on VCSProviderActor {\n    trnSnapshot\n    vcsProvider {\n      metadata {\n        trn\n      }\n      id\n    }\n  }\n  ... on JobActor {\n    trnSnapshot\n    job {\n      metadata {\n        trn\n      }\n      id\n    }\n  }\n}\n\nfragment AuditEventCardFragment_event on AuditEvent {\n  id\n  auditLog {\n    id\n    systemLog\n    publishedSize\n    publishedAt\n    rootGroup {\n      name\n      id\n    }\n  }\n  logIndex\n  occurredAt\n  sequencedAt\n  authMethod\n  adminMode\n  namespacePathSnapshot\n  currentNamespacePath\n  namespaceType\n  canonicalJson\n  eventHash\n  outcome {\n    result\n    reason\n  }\n  details {\n    ...AuditEventDetailsFragment_details\n  }\n  targets {\n    type\n    resourceId\n    name\n    groupPath\n    resource {\n      __typename\n      id\n      ... on User {\n        username\n      }\n      ... on ServiceAccount {\n        resourcePath\n        groupPath\n      }\n      ... on Team {\n        name\n      }\n      ... on Group {\n        fullPath\n      }\n      ... on Workspace {\n        fullPath\n      }\n      ... on Role {\n        name\n      }\n      ... on Policy {\n        name\n        groupPath\n      }\n      ... on FederatedRegistry {\n        hostname\n        group {\n          fullPath\n          id\n        }\n      }\n      ... on ManagedIdentity {\n        resourcePath\n        groupPath\n      }\n      ... on VCSProvider {\n        name\n        groupPath\n      }\n      ... on Runner {\n        name\n        groupPath\n        type\n      }\n      ... on Package {\n        name\n        groupPath\n      }\n      ... on TerraformModule {\n        name\n        registryNamespace\n        system\n      }\n      ... on TerraformProvider {\n        name\n        registryNamespace\n      }\n      ... on NamespaceMembership {\n        namespace {\n          __typename\n          fullPath\n          id\n        }\n      }\n      ... on NamespaceVariable {\n        namespacePath\n      }\n      ... on CleanupPolicy {\n        namespacePath\n      }\n    }\n  }\n  request {\n    id\n    ip\n    userAgent\n  }\n  actor {\n    __typename\n    type\n    principalId\n    ...AuditEventActorFragment_actor\n  }\n}\n\nfragment AuditEventDetailsFragment_details on AuditEventDetails {\n  changedFields\n  changes {\n    name\n    summary\n    previous {\n      __typename\n      __isAuditEventDetailValue: __typename\n      ... on AuditEventStringValue {\n        string\n      }\n      ... on AuditEventBooleanValue {\n        boolean\n      }\n      ... on AuditEventIntegerValue {\n        integer\n      }\n      ... on AuditEventTimeValue {\n        time\n      }\n      ... on AuditEventEnumValue {\n        enum\n      }\n      ... on AuditEventReferenceValue {\n        resourceType\n        resourceId\n        resource {\n          __typename\n          ... on User {\n            username\n          }\n          ... on ServiceAccount {\n            resourcePath\n          }\n          ... on Team {\n            name\n          }\n          ... on Group {\n            fullPath\n          }\n          ... on Role {\n            name\n          }\n          ... on Policy {\n            name\n          }\n          ... on FederatedRegistry {\n            hostname\n          }\n          ... on ManagedIdentity {\n            resourcePath\n          }\n          id\n        }\n      }\n      ... on AuditEventListValue {\n        items {\n          __typename\n          __isAuditEventDetailValue: __typename\n          ... on AuditEventStringValue {\n            string\n          }\n          ... on AuditEventBooleanValue {\n            boolean\n          }\n          ... on AuditEventIntegerValue {\n            integer\n          }\n          ... on AuditEventTimeValue {\n            time\n          }\n          ... on AuditEventEnumValue {\n            enum\n          }\n          ... on AuditEventReferenceValue {\n            resourceType\n            resourceId\n            resource {\n              __typename\n              ... on User {\n                username\n              }\n              ... on ServiceAccount {\n                resourcePath\n              }\n              ... on Team {\n                name\n              }\n              ... on Group {\n                fullPath\n              }\n              ... on Role {\n                name\n              }\n              ... on Policy {\n                name\n              }\n              ... on FederatedRegistry {\n                hostname\n              }\n              ... on ManagedIdentity {\n                resourcePath\n              }\n              id\n            }\n          }\n        }\n      }\n    }\n    current {\n      __typename\n      __isAuditEventDetailValue: __typename\n      ... on AuditEventStringValue {\n        string\n      }\n      ... on AuditEventBooleanValue {\n        boolean\n      }\n      ... on AuditEventIntegerValue {\n        integer\n      }\n      ... on AuditEventTimeValue {\n        time\n      }\n      ... on AuditEventEnumValue {\n        enum\n      }\n      ... on AuditEventReferenceValue {\n        resourceType\n        resourceId\n        resource {\n          __typename\n          ... on User {\n            username\n          }\n          ... on ServiceAccount {\n            resourcePath\n          }\n          ... on Team {\n            name\n          }\n          ... on Group {\n            fullPath\n          }\n          ... on Role {\n            name\n          }\n          ... on Policy {\n            name\n          }\n          ... on FederatedRegistry {\n            hostname\n          }\n          ... on ManagedIdentity {\n            resourcePath\n          }\n          id\n        }\n      }\n      ... on AuditEventListValue {\n        items {\n          __typename\n          __isAuditEventDetailValue: __typename\n          ... on AuditEventStringValue {\n            string\n          }\n          ... on AuditEventBooleanValue {\n            boolean\n          }\n          ... on AuditEventIntegerValue {\n            integer\n          }\n          ... on AuditEventTimeValue {\n            time\n          }\n          ... on AuditEventEnumValue {\n            enum\n          }\n          ... on AuditEventReferenceValue {\n            resourceType\n            resourceId\n            resource {\n              __typename\n              ... on User {\n                username\n              }\n              ... on ServiceAccount {\n                resourcePath\n              }\n              ... on Team {\n                name\n              }\n              ... on Group {\n                fullPath\n              }\n              ... on Role {\n                name\n              }\n              ... on Policy {\n                name\n              }\n              ... on FederatedRegistry {\n                hostname\n              }\n              ... on ManagedIdentity {\n                resourcePath\n              }\n              id\n            }\n          }\n        }\n      }\n    }\n  }\n  fields {\n    name\n    value {\n      __typename\n      __isAuditEventDetailValue: __typename\n      ... on AuditEventStringValue {\n        string\n      }\n      ... on AuditEventBooleanValue {\n        boolean\n      }\n      ... on AuditEventIntegerValue {\n        integer\n      }\n      ... on AuditEventTimeValue {\n        time\n      }\n      ... on AuditEventEnumValue {\n        enum\n      }\n      ... on AuditEventReferenceValue {\n        resourceType\n        resourceId\n        resource {\n          __typename\n          ... on User {\n            username\n          }\n          ... on ServiceAccount {\n            resourcePath\n          }\n          ... on Team {\n            name\n          }\n          ... on Group {\n            fullPath\n          }\n          ... on Role {\n            name\n          }\n          ... on Policy {\n            name\n          }\n          ... on FederatedRegistry {\n            hostname\n          }\n          ... on ManagedIdentity {\n            resourcePath\n          }\n          id\n        }\n      }\n      ... on AuditEventListValue {\n        items {\n          __typename\n          __isAuditEventDetailValue: __typename\n          ... on AuditEventStringValue {\n            string\n          }\n          ... on AuditEventBooleanValue {\n            boolean\n          }\n          ... on AuditEventIntegerValue {\n            integer\n          }\n          ... on AuditEventTimeValue {\n            time\n          }\n          ... on AuditEventEnumValue {\n            enum\n          }\n          ... on AuditEventReferenceValue {\n            resourceType\n            resourceId\n            resource {\n              __typename\n              ... on User {\n                username\n              }\n              ... on ServiceAccount {\n                resourcePath\n              }\n              ... on Team {\n                name\n              }\n              ... on Group {\n                fullPath\n              }\n              ... on Role {\n                name\n              }\n              ... on Policy {\n                name\n              }\n              ... on FederatedRegistry {\n                hostname\n              }\n              ... on ManagedIdentity {\n                resourcePath\n              }\n              id\n            }\n          }\n          ... on AuditEventObjectValue {\n            fields {\n              name\n              value {\n                __typename\n                __isAuditEventDetailValue: __typename\n                ... on AuditEventStringValue {\n                  string\n                }\n                ... on AuditEventBooleanValue {\n                  boolean\n                }\n                ... on AuditEventIntegerValue {\n                  integer\n                }\n                ... on AuditEventTimeValue {\n                  time\n                }\n                ... on AuditEventEnumValue {\n                  enum\n                }\n                ... on AuditEventReferenceValue {\n                  resourceType\n                  resourceId\n                  resource {\n                    __typename\n                    ... on User {\n                      username\n                    }\n                    ... on ServiceAccount {\n                      resourcePath\n                    }\n                    ... on Team {\n                      name\n                    }\n                    ... on Group {\n                      fullPath\n                    }\n                    ... on Role {\n                      name\n                    }\n                    ... on Policy {\n                      name\n                    }\n                    ... on FederatedRegistry {\n                      hostname\n                    }\n                    ... on ManagedIdentity {\n                      resourcePath\n                    }\n                    id\n                  }\n                }\n                ... on AuditEventListValue {\n                  items {\n                    __typename\n                    __isAuditEventDetailValue: __typename\n                    ... on AuditEventStringValue {\n                      string\n                    }\n                    ... on AuditEventBooleanValue {\n                      boolean\n                    }\n                    ... on AuditEventIntegerValue {\n                      integer\n                    }\n                    ... on AuditEventTimeValue {\n                      time\n                    }\n                    ... on AuditEventEnumValue {\n                      enum\n                    }\n                    ... on AuditEventReferenceValue {\n                      resourceType\n                      resourceId\n                      resource {\n                        __typename\n                        ... on User {\n                          username\n                        }\n                        ... on ServiceAccount {\n                          resourcePath\n                        }\n                        ... on Team {\n                          name\n                        }\n                        ... on Group {\n                          fullPath\n                        }\n                        ... on Role {\n                          name\n                        }\n                        ... on Policy {\n                          name\n                        }\n                        ... on FederatedRegistry {\n                          hostname\n                        }\n                        ... on ManagedIdentity {\n                          resourcePath\n                        }\n                        id\n                      }\n                    }\n                  }\n                }\n              }\n            }\n          }\n        }\n      }\n      ... on AuditEventObjectValue {\n        fields {\n          name\n          value {\n            __typename\n            __isAuditEventDetailValue: __typename\n            ... on AuditEventStringValue {\n              string\n            }\n            ... on AuditEventBooleanValue {\n              boolean\n            }\n            ... on AuditEventIntegerValue {\n              integer\n            }\n            ... on AuditEventTimeValue {\n              time\n            }\n            ... on AuditEventEnumValue {\n              enum\n            }\n            ... on AuditEventReferenceValue {\n              resourceType\n              resourceId\n              resource {\n                __typename\n                ... on User {\n                  username\n                }\n                ... on ServiceAccount {\n                  resourcePath\n                }\n                ... on Team {\n                  name\n                }\n                ... on Group {\n                  fullPath\n                }\n                ... on Role {\n                  name\n                }\n                ... on Policy {\n                  name\n                }\n                ... on FederatedRegistry {\n                  hostname\n                }\n                ... on ManagedIdentity {\n                  resourcePath\n                }\n                id\n              }\n            }\n            ... on AuditEventListValue {\n              items {\n                __typename\n                __isAuditEventDetailValue: __typename\n                ... on AuditEventStringValue {\n                  string\n                }\n                ... on AuditEventBooleanValue {\n                  boolean\n                }\n                ... on AuditEventIntegerValue {\n                  integer\n                }\n                ... on AuditEventTimeValue {\n                  time\n                }\n                ... on AuditEventEnumValue {\n                  enum\n                }\n                ... on AuditEventReferenceValue {\n                  resourceType\n                  resourceId\n                  resource {\n                    __typename\n                    ... on User {\n                      username\n                    }\n                    ... on ServiceAccount {\n                      resourcePath\n                    }\n                    ... on Team {\n                      name\n                    }\n                    ... on Group {\n                      fullPath\n                    }\n                    ... on Role {\n                      name\n                    }\n                    ... on Policy {\n                      name\n                    }\n                    ... on FederatedRegistry {\n                      hostname\n                    }\n                    ... on ManagedIdentity {\n                      resourcePath\n                    }\n                    id\n                  }\n                }\n              }\n            }\n            ... on AuditEventObjectValue {\n              fields {\n                name\n                value {\n                  __typename\n                  __isAuditEventDetailValue: __typename\n                  ... on AuditEventStringValue {\n                    string\n                  }\n                  ... on AuditEventBooleanValue {\n                    boolean\n                  }\n                  ... on AuditEventIntegerValue {\n                    integer\n                  }\n                  ... on AuditEventTimeValue {\n                    time\n                  }\n                  ... on AuditEventEnumValue {\n                    enum\n                  }\n                  ... on AuditEventReferenceValue {\n                    resourceType\n                    resourceId\n                    resource {\n                      __typename\n                      ... on User {\n                        username\n                      }\n                      ... on ServiceAccount {\n                        resourcePath\n                      }\n                      ... on Team {\n                        name\n                      }\n                      ... on Group {\n                        fullPath\n                      }\n                      ... on Role {\n                        name\n                      }\n                      ... on Policy {\n                        name\n                      }\n                      ... on FederatedRegistry {\n                        hostname\n                      }\n                      ... on ManagedIdentity {\n                        resourcePath\n                      }\n                      id\n                    }\n                  }\n                }\n              }\n            }\n          }\n        }\n      }\n    }\n  }\n}\n\nfragment AuditEventDetailsFragment_summary on AuditEventDetails {\n  changes {\n    name\n    summary\n    previous {\n      __typename\n      __isAuditEventDetailValue: __typename\n      ... on AuditEventStringValue {\n        string\n      }\n      ... on AuditEventBooleanValue {\n        boolean\n      }\n      ... on AuditEventIntegerValue {\n        integer\n      }\n      ... on AuditEventTimeValue {\n        time\n      }\n      ... on AuditEventEnumValue {\n        enum\n      }\n      ... on AuditEventReferenceValue {\n        resourceType\n        resourceId\n        resource {\n          __typename\n          ... on User {\n            username\n          }\n          ... on ServiceAccount {\n            resourcePath\n          }\n          ... on Team {\n            name\n          }\n          ... on Group {\n            fullPath\n          }\n          ... on Role {\n            name\n          }\n          ... on Policy {\n            name\n          }\n          ... on FederatedRegistry {\n            hostname\n          }\n          ... on ManagedIdentity {\n            resourcePath\n          }\n          id\n        }\n      }\n    }\n    current {\n      __typename\n      __isAuditEventDetailValue: __typename\n      ... on AuditEventStringValue {\n        string\n      }\n      ... on AuditEventBooleanValue {\n        boolean\n      }\n      ... on AuditEventIntegerValue {\n        integer\n      }\n      ... on AuditEventTimeValue {\n        time\n      }\n      ... on AuditEventEnumValue {\n        enum\n      }\n      ... on AuditEventReferenceValue {\n        resourceType\n        resourceId\n        resource {\n          __typename\n          ... on User {\n            username\n          }\n          ... on ServiceAccount {\n            resourcePath\n          }\n          ... on Team {\n            name\n          }\n          ... on Group {\n            fullPath\n          }\n          ... on Role {\n            name\n          }\n          ... on Policy {\n            name\n          }\n          ... on FederatedRegistry {\n            hostname\n          }\n          ... on ManagedIdentity {\n            resourcePath\n          }\n          id\n        }\n      }\n    }\n  }\n}\n\nfragment AuditEventListItemFragment_event on AuditEvent {\n  id\n  occurredAt\n  action\n  adminMode\n  namespacePathSnapshot\n  currentNamespacePath\n  namespaceType\n  auditLog {\n    systemLog\n    rootGroup {\n      name\n      id\n    }\n    id\n  }\n  outcome {\n    result\n  }\n  details {\n    ...AuditEventDetailsFragment_summary\n  }\n  actor {\n    __typename\n    type\n    ...AuditEventActorFragment_actor\n  }\n}\n"
  }
};
})();

(node as any).hash = "b3a99e92ab3cf5a8877bce83aaddf7c3";

export default node;
