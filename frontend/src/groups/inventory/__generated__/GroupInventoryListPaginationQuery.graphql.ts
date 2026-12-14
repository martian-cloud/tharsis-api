/**
 * @generated SignedSource<<6258d7c67709fdc8adf07ad582a5f3f6>>
 * @lightSyntaxTransform
 */

/* tslint:disable */
/* eslint-disable */
// @ts-nocheck

import { ConcreteRequest } from 'relay-runtime';
import { FragmentRefs } from "relay-runtime";
export type LockedTerraformProviderVersionOperator = "EQUAL" | "GREATER_THAN" | "GREATER_THAN_OR_EQUAL" | "LESS_THAN" | "LESS_THAN_OR_EQUAL" | "%future added value";
export type GroupInventoryListPaginationQuery$variables = {
  after?: string | null | undefined;
  first?: number | null | undefined;
  id: string;
  providerHostname?: string | null | undefined;
  providerNamespace?: string | null | undefined;
  providerType?: string | null | undefined;
  version?: string | null | undefined;
  versionOperator?: LockedTerraformProviderVersionOperator | null | undefined;
};
export type GroupInventoryListPaginationQuery$data = {
  readonly node: {
    readonly " $fragmentSpreads": FragmentRefs<"GroupInventoryListFragment_group">;
  } | null | undefined;
};
export type GroupInventoryListPaginationQuery = {
  response: GroupInventoryListPaginationQuery$data;
  variables: GroupInventoryListPaginationQuery$variables;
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
  "name": "first"
},
v2 = {
  "defaultValue": null,
  "kind": "LocalArgument",
  "name": "id"
},
v3 = {
  "defaultValue": null,
  "kind": "LocalArgument",
  "name": "providerHostname"
},
v4 = {
  "defaultValue": null,
  "kind": "LocalArgument",
  "name": "providerNamespace"
},
v5 = {
  "defaultValue": null,
  "kind": "LocalArgument",
  "name": "providerType"
},
v6 = {
  "defaultValue": null,
  "kind": "LocalArgument",
  "name": "version"
},
v7 = {
  "defaultValue": null,
  "kind": "LocalArgument",
  "name": "versionOperator"
},
v8 = [
  {
    "kind": "Variable",
    "name": "id",
    "variableName": "id"
  }
],
v9 = {
  "alias": null,
  "args": null,
  "kind": "ScalarField",
  "name": "__typename",
  "storageKey": null
},
v10 = {
  "alias": null,
  "args": null,
  "kind": "ScalarField",
  "name": "id",
  "storageKey": null
},
v11 = [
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
    "name": "providerHostname",
    "variableName": "providerHostname"
  },
  {
    "kind": "Variable",
    "name": "providerNamespace",
    "variableName": "providerNamespace"
  },
  {
    "kind": "Variable",
    "name": "providerType",
    "variableName": "providerType"
  },
  {
    "kind": "Literal",
    "name": "sort",
    "value": "WORKSPACE_PATH_ASC"
  },
  {
    "kind": "Variable",
    "name": "version",
    "variableName": "version"
  },
  {
    "kind": "Variable",
    "name": "versionOperator",
    "variableName": "versionOperator"
  }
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
      (v7/*:: as any*/)
    ],
    "kind": "Fragment",
    "metadata": null,
    "name": "GroupInventoryListPaginationQuery",
    "selections": [
      {
        "alias": null,
        "args": (v8/*:: as any*/),
        "concreteType": null,
        "kind": "LinkedField",
        "name": "node",
        "plural": false,
        "selections": [
          {
            "args": null,
            "kind": "FragmentSpread",
            "name": "GroupInventoryListFragment_group"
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
      (v0/*:: as any*/),
      (v1/*:: as any*/),
      (v3/*:: as any*/),
      (v4/*:: as any*/),
      (v5/*:: as any*/),
      (v6/*:: as any*/),
      (v7/*:: as any*/),
      (v2/*:: as any*/)
    ],
    "kind": "Operation",
    "name": "GroupInventoryListPaginationQuery",
    "selections": [
      {
        "alias": null,
        "args": (v8/*:: as any*/),
        "concreteType": null,
        "kind": "LinkedField",
        "name": "node",
        "plural": false,
        "selections": [
          (v9/*:: as any*/),
          (v10/*:: as any*/),
          {
            "kind": "InlineFragment",
            "selections": [
              {
                "alias": null,
                "args": (v11/*:: as any*/),
                "concreteType": "LockedTerraformProviderConnection",
                "kind": "LinkedField",
                "name": "lockedTerraformProviders",
                "plural": false,
                "selections": [
                  {
                    "alias": null,
                    "args": null,
                    "concreteType": "LockedTerraformProviderEdge",
                    "kind": "LinkedField",
                    "name": "edges",
                    "plural": true,
                    "selections": [
                      {
                        "alias": null,
                        "args": null,
                        "concreteType": "LockedTerraformProvider",
                        "kind": "LinkedField",
                        "name": "node",
                        "plural": false,
                        "selections": [
                          (v10/*:: as any*/),
                          {
                            "alias": null,
                            "args": null,
                            "kind": "ScalarField",
                            "name": "source",
                            "storageKey": null
                          },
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
                            "kind": "ScalarField",
                            "name": "namespace",
                            "storageKey": null
                          },
                          {
                            "alias": null,
                            "args": null,
                            "kind": "ScalarField",
                            "name": "type",
                            "storageKey": null
                          },
                          {
                            "alias": null,
                            "args": null,
                            "kind": "ScalarField",
                            "name": "version",
                            "storageKey": null
                          },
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
                                "name": "createdAt",
                                "storageKey": null
                              }
                            ],
                            "storageKey": null
                          },
                          {
                            "alias": null,
                            "args": null,
                            "concreteType": "Workspace",
                            "kind": "LinkedField",
                            "name": "workspace",
                            "plural": false,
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
                                "name": "fullPath",
                                "storageKey": null
                              },
                              (v10/*:: as any*/)
                            ],
                            "storageKey": null
                          },
                          (v9/*:: as any*/)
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
                "args": (v11/*:: as any*/),
                "filters": [
                  "providerHostname",
                  "providerNamespace",
                  "providerType",
                  "version",
                  "versionOperator",
                  "sort"
                ],
                "handle": "connection",
                "key": "GroupInventoryList_lockedTerraformProviders",
                "kind": "LinkedHandle",
                "name": "lockedTerraformProviders"
              }
            ],
            "type": "Group",
            "abstractKey": null
          }
        ],
        "storageKey": null
      }
    ]
  },
  "params": {
    "cacheID": "ee3e74c769b60a6c855d0b202625a959",
    "id": null,
    "metadata": {},
    "name": "GroupInventoryListPaginationQuery",
    "operationKind": "query",
    "text": "query GroupInventoryListPaginationQuery(\n  $after: String\n  $first: Int\n  $providerHostname: String\n  $providerNamespace: String\n  $providerType: String\n  $version: String\n  $versionOperator: LockedTerraformProviderVersionOperator\n  $id: String!\n) {\n  node(id: $id) {\n    __typename\n    ...GroupInventoryListFragment_group\n    id\n  }\n}\n\nfragment GroupInventoryListFragment_group on Group {\n  lockedTerraformProviders(first: $first, after: $after, providerHostname: $providerHostname, providerNamespace: $providerNamespace, providerType: $providerType, version: $version, versionOperator: $versionOperator, sort: WORKSPACE_PATH_ASC) {\n    edges {\n      node {\n        id\n        source\n        hostname\n        namespace\n        type\n        version\n        metadata {\n          createdAt\n        }\n        workspace {\n          name\n          fullPath\n          id\n        }\n        __typename\n      }\n      cursor\n    }\n    pageInfo {\n      endCursor\n      hasNextPage\n    }\n  }\n  id\n}\n"
  }
};
})();

(node as any).hash = "0a643010a58cdff548e9503b8a3fe8aa";

export default node;
