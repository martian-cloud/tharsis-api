/**
 * @generated SignedSource<<82de5a2208bb077217b43591e2d2eaf2>>
 * @lightSyntaxTransform
 */

/* tslint:disable */
/* eslint-disable */
// @ts-nocheck

import { ReaderFragment } from 'relay-runtime';
import { FragmentRefs } from "relay-runtime";
export type WorkspaceLockedTerraformProvidersTableFragment_workspace$data = {
  readonly hasDependencyLockFile: boolean;
  readonly id: string;
  readonly lockedTerraformProviders: {
    readonly edges: ReadonlyArray<{
      readonly node: {
        readonly constraints: string | null | undefined;
        readonly hostname: string;
        readonly id: string;
        readonly metadata: {
          readonly createdAt: any;
        };
        readonly namespace: string;
        readonly source: string;
        readonly type: string;
        readonly version: string;
      } | null | undefined;
    } | null | undefined> | null | undefined;
    readonly totalCount: number;
  };
  readonly " $fragmentType": "WorkspaceLockedTerraformProvidersTableFragment_workspace";
};
export type WorkspaceLockedTerraformProvidersTableFragment_workspace$key = {
  readonly " $data"?: WorkspaceLockedTerraformProvidersTableFragment_workspace$data;
  readonly " $fragmentSpreads": FragmentRefs<"WorkspaceLockedTerraformProvidersTableFragment_workspace">;
};

import WorkspaceLockedTerraformProvidersTablePaginationQuery_graphql from './WorkspaceLockedTerraformProvidersTablePaginationQuery.graphql';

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
      "operation": WorkspaceLockedTerraformProvidersTablePaginationQuery_graphql,
      "identifierInfo": {
        "identifierField": "id",
        "identifierQueryVariableName": "id"
      }
    }
  },
  "name": "WorkspaceLockedTerraformProvidersTableFragment_workspace",
  "selections": [
    {
      "alias": null,
      "args": null,
      "kind": "ScalarField",
      "name": "hasDependencyLockFile",
      "storageKey": null
    },
    {
      "alias": "lockedTerraformProviders",
      "args": [
        {
          "kind": "Literal",
          "name": "sort",
          "value": "PROVIDER_TYPE_ASC"
        }
      ],
      "concreteType": "LockedTerraformProviderConnection",
      "kind": "LinkedField",
      "name": "__WorkspaceLockedTerraformProvidersTable_lockedTerraformProviders_connection",
      "plural": false,
      "selections": [
        {
          "alias": null,
          "args": null,
          "kind": "ScalarField",
          "name": "totalCount",
          "storageKey": null
        },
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
                  "kind": "ScalarField",
                  "name": "constraints",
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
      "storageKey": "__WorkspaceLockedTerraformProvidersTable_lockedTerraformProviders_connection(sort:\"PROVIDER_TYPE_ASC\")"
    },
    (v1/*:: as any*/)
  ],
  "type": "Workspace",
  "abstractKey": null
};
})();

(node as any).hash = "29850fecde6ce80701b77a97fa4e740c";

export default node;
