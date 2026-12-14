/**
 * @generated SignedSource<<a195ae6a253d4fa950981516a4a4191e>>
 * @lightSyntaxTransform
 */

/* tslint:disable */
/* eslint-disable */
// @ts-nocheck

import { ReaderFragment } from 'relay-runtime';
import { FragmentRefs } from "relay-runtime";
export type GroupInventoryListFragment_group$data = {
  readonly id: string;
  readonly lockedTerraformProviders: {
    readonly edges: ReadonlyArray<{
      readonly node: {
        readonly hostname: string;
        readonly id: string;
        readonly metadata: {
          readonly createdAt: any;
        };
        readonly namespace: string;
        readonly source: string;
        readonly type: string;
        readonly version: string;
        readonly workspace: {
          readonly fullPath: string;
          readonly name: string;
        };
      } | null | undefined;
    } | null | undefined> | null | undefined;
  };
  readonly " $fragmentType": "GroupInventoryListFragment_group";
};
export type GroupInventoryListFragment_group$key = {
  readonly " $data"?: GroupInventoryListFragment_group$data;
  readonly " $fragmentSpreads": FragmentRefs<"GroupInventoryListFragment_group">;
};

import GroupInventoryListPaginationQuery_graphql from './GroupInventoryListPaginationQuery.graphql';

const node: ReaderFragment = (function(){
var v0 = [
  "lockedTerraformProviders"
],
v1 = {
  "alias": null,
  "args": null,
  "kind": "ScalarField",
  "name": "id",
  "storageKey": null
};
return {
  "argumentDefinitions": [
    {
      "kind": "RootArgument",
      "name": "after"
    },
    {
      "kind": "RootArgument",
      "name": "first"
    },
    {
      "kind": "RootArgument",
      "name": "providerHostname"
    },
    {
      "kind": "RootArgument",
      "name": "providerNamespace"
    },
    {
      "kind": "RootArgument",
      "name": "providerType"
    },
    {
      "kind": "RootArgument",
      "name": "version"
    },
    {
      "kind": "RootArgument",
      "name": "versionOperator"
    }
  ],
  "kind": "Fragment",
  "metadata": {
    "connection": [
      {
        "count": "first",
        "cursor": "after",
        "direction": "forward",
        "path": (v0/*:: as any*/)
      }
    ],
    "refetch": {
      "connection": {
        "forward": {
          "count": "first",
          "cursor": "after"
        },
        "backward": null,
        "path": (v0/*:: as any*/)
      },
      "fragmentPathInResult": [
        "node"
      ],
      "operation": GroupInventoryListPaginationQuery_graphql,
      "identifierInfo": {
        "identifierField": "id",
        "identifierQueryVariableName": "id"
      }
    }
  },
  "name": "GroupInventoryListFragment_group",
  "selections": [
    {
      "alias": "lockedTerraformProviders",
      "args": [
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
      ],
      "concreteType": "LockedTerraformProviderConnection",
      "kind": "LinkedField",
      "name": "__GroupInventoryList_lockedTerraformProviders_connection",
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
                (v1/*:: as any*/),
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
                    }
                  ],
                  "storageKey": null
                },
                {
                  "alias": null,
                  "args": null,
                  "kind": "ScalarField",
                  "name": "__typename",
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
    (v1/*:: as any*/)
  ],
  "type": "Group",
  "abstractKey": null
};
})();

(node as any).hash = "0a643010a58cdff548e9503b8a3fe8aa";

export default node;
