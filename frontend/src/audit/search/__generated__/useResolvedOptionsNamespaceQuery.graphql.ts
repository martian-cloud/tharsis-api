/**
 * @generated SignedSource<<a1a4adb778920664ee8a1fb4a9d4be5f>>
 * @lightSyntaxTransform
 */

/* tslint:disable */
/* eslint-disable */
// @ts-nocheck

import { ConcreteRequest } from 'relay-runtime';
export type useResolvedOptionsNamespaceQuery$variables = {
  fullPath: string;
};
export type useResolvedOptionsNamespaceQuery$data = {
  readonly namespace: {
    readonly __typename: string;
  } | null | undefined;
};
export type useResolvedOptionsNamespaceQuery = {
  response: useResolvedOptionsNamespaceQuery$data;
  variables: useResolvedOptionsNamespaceQuery$variables;
};

const node: ConcreteRequest = (function(){
var v0 = [
  {
    "defaultValue": null,
    "kind": "LocalArgument",
    "name": "fullPath"
  }
],
v1 = [
  {
    "kind": "Variable",
    "name": "fullPath",
    "variableName": "fullPath"
  }
],
v2 = {
  "alias": null,
  "args": null,
  "kind": "ScalarField",
  "name": "__typename",
  "storageKey": null
};
return {
  "fragment": {
    "argumentDefinitions": (v0/*:: as any*/),
    "kind": "Fragment",
    "metadata": null,
    "name": "useResolvedOptionsNamespaceQuery",
    "selections": [
      {
        "alias": null,
        "args": (v1/*:: as any*/),
        "concreteType": null,
        "kind": "LinkedField",
        "name": "namespace",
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
    "name": "useResolvedOptionsNamespaceQuery",
    "selections": [
      {
        "alias": null,
        "args": (v1/*:: as any*/),
        "concreteType": null,
        "kind": "LinkedField",
        "name": "namespace",
        "plural": false,
        "selections": [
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
    "cacheID": "131e3960be00b0e04bc3dc45ba36fe22",
    "id": null,
    "metadata": {},
    "name": "useResolvedOptionsNamespaceQuery",
    "operationKind": "query",
    "text": "query useResolvedOptionsNamespaceQuery(\n  $fullPath: String!\n) {\n  namespace(fullPath: $fullPath) {\n    __typename\n    id\n  }\n}\n"
  }
};
})();

(node as any).hash = "929f25037fee33439977db51002c0964";

export default node;
