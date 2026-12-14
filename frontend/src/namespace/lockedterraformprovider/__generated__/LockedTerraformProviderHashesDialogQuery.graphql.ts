/**
 * @generated SignedSource<<fee6eed36f99f0ef6893439f4ab669bf>>
 * @lightSyntaxTransform
 */

/* tslint:disable */
/* eslint-disable */
// @ts-nocheck

import { ConcreteRequest } from 'relay-runtime';
export type LockedTerraformProviderHashesDialogQuery$variables = {
  id: string;
};
export type LockedTerraformProviderHashesDialogQuery$data = {
  readonly node: {
    readonly hashes?: ReadonlyArray<string>;
  } | null | undefined;
};
export type LockedTerraformProviderHashesDialogQuery = {
  response: LockedTerraformProviderHashesDialogQuery$data;
  variables: LockedTerraformProviderHashesDialogQuery$variables;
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
      "name": "hashes",
      "storageKey": null
    }
  ],
  "type": "LockedTerraformProvider",
  "abstractKey": null
};
return {
  "fragment": {
    "argumentDefinitions": (v0/*:: as any*/),
    "kind": "Fragment",
    "metadata": null,
    "name": "LockedTerraformProviderHashesDialogQuery",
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
    "name": "LockedTerraformProviderHashesDialogQuery",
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
    "cacheID": "65740bced5db27613cce06d06df28678",
    "id": null,
    "metadata": {},
    "name": "LockedTerraformProviderHashesDialogQuery",
    "operationKind": "query",
    "text": "query LockedTerraformProviderHashesDialogQuery(\n  $id: String!\n) {\n  node(id: $id) {\n    __typename\n    ... on LockedTerraformProvider {\n      hashes\n    }\n    id\n  }\n}\n"
  }
};
})();

(node as any).hash = "5c8c848b5525e76d518f854d26b45ade";

export default node;
