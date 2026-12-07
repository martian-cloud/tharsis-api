/**
 * @generated SignedSource<<d6a9a50b18973551e9c57b50b10bdb02>>
 * @lightSyntaxTransform
 */

/* tslint:disable */
/* eslint-disable */
// @ts-nocheck

import { ConcreteRequest } from 'relay-runtime';
export type useResolvedOptionsActorQuery$variables = {
  id: string;
};
export type useResolvedOptionsActorQuery$data = {
  readonly node: {
    readonly resourcePath?: string;
    readonly username?: string;
  } | null | undefined;
};
export type useResolvedOptionsActorQuery = {
  response: useResolvedOptionsActorQuery$data;
  variables: useResolvedOptionsActorQuery$variables;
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
      "name": "username",
      "storageKey": null
    }
  ],
  "type": "User",
  "abstractKey": null
},
v3 = {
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
};
return {
  "fragment": {
    "argumentDefinitions": (v0/*:: as any*/),
    "kind": "Fragment",
    "metadata": null,
    "name": "useResolvedOptionsActorQuery",
    "selections": [
      {
        "alias": null,
        "args": (v1/*:: as any*/),
        "concreteType": null,
        "kind": "LinkedField",
        "name": "node",
        "plural": false,
        "selections": [
          (v2/*:: as any*/),
          (v3/*:: as any*/)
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
    "name": "useResolvedOptionsActorQuery",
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
    ]
  },
  "params": {
    "cacheID": "bcac9b33766e72fce15dcafc333d0f2c",
    "id": null,
    "metadata": {},
    "name": "useResolvedOptionsActorQuery",
    "operationKind": "query",
    "text": "query useResolvedOptionsActorQuery(\n  $id: String!\n) {\n  node(id: $id) {\n    __typename\n    ... on User {\n      username\n    }\n    ... on ServiceAccount {\n      resourcePath\n    }\n    id\n  }\n}\n"
  }
};
})();

(node as any).hash = "781c3c33e0299d5845f860efba44aa38";

export default node;
