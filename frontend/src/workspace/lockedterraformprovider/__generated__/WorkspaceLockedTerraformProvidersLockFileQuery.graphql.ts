/**
 * @generated SignedSource<<38a4fd6bf230b2da1a417806d7d3b156>>
 * @lightSyntaxTransform
 */

/* tslint:disable */
/* eslint-disable */
// @ts-nocheck

import { ConcreteRequest } from 'relay-runtime';
export type WorkspaceLockedTerraformProvidersLockFileQuery$variables = {
  id: string;
};
export type WorkspaceLockedTerraformProvidersLockFileQuery$data = {
  readonly node: {
    readonly dependencyLockFile?: string | null | undefined;
  } | null | undefined;
};
export type WorkspaceLockedTerraformProvidersLockFileQuery = {
  response: WorkspaceLockedTerraformProvidersLockFileQuery$data;
  variables: WorkspaceLockedTerraformProvidersLockFileQuery$variables;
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
  "kind": "InlineFragment",
  "selections": [
    {
      "alias": null,
      "args": null,
      "kind": "ScalarField",
      "name": "dependencyLockFile",
      "storageKey": null
    }
  ],
  "type": "Workspace",
  "abstractKey": null
};
return {
  "fragment": {
    "argumentDefinitions": (v0/*:: as any*/),
    "kind": "Fragment",
    "metadata": null,
    "name": "WorkspaceLockedTerraformProvidersLockFileQuery",
    "selections": [
      {
        "alias": null,
        "args": (v1/*:: as any*/),
        "concreteType": null,
        "kind": "LinkedField",
        "name": "node",
        "plural": false,
        "selections": [
          (v2/*:: as any*/)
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
    "name": "WorkspaceLockedTerraformProvidersLockFileQuery",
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
            "alias": null,
            "args": null,
            "kind": "ScalarField",
            "name": "__typename",
            "storageKey": null
          },
          (v2/*:: as any*/),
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
    ]
  },
  "params": {
    "cacheID": "21bd6cf75101ac0a79b82822ba335012",
    "id": null,
    "metadata": {},
    "name": "WorkspaceLockedTerraformProvidersLockFileQuery",
    "operationKind": "query",
    "text": "query WorkspaceLockedTerraformProvidersLockFileQuery(\n  $id: String!\n) {\n  node(id: $id) {\n    __typename\n    ... on Workspace {\n      dependencyLockFile\n    }\n    id\n  }\n}\n"
  }
};
})();

(node as any).hash = "867d1d700b6816dc6091cd39ca001c9c";

export default node;
