/**
 * @generated SignedSource<<45e94760fef61ab947bff96bf719b1d0>>
 * @lightSyntaxTransform
 */

/* tslint:disable */
/* eslint-disable */
// @ts-nocheck

import { ConcreteRequest } from 'relay-runtime';
export type auditEventSearchFieldsNamespacesQuery$variables = {
  search: string;
};
export type auditEventSearchFieldsNamespacesQuery$data = {
  readonly namespaces: {
    readonly edges: ReadonlyArray<{
      readonly node: {
        readonly __typename: string;
        readonly fullPath: string;
        readonly id: string;
      } | null | undefined;
    } | null | undefined> | null | undefined;
  };
};
export type auditEventSearchFieldsNamespacesQuery = {
  response: auditEventSearchFieldsNamespacesQuery$data;
  variables: auditEventSearchFieldsNamespacesQuery$variables;
};

const node: ConcreteRequest = (function(){
var v0 = [
  {
    "defaultValue": null,
    "kind": "LocalArgument",
    "name": "search"
  }
],
v1 = [
  {
    "alias": null,
    "args": [
      {
        "kind": "Literal",
        "name": "first",
        "value": 50
      },
      {
        "kind": "Variable",
        "name": "search",
        "variableName": "search"
      },
      {
        "kind": "Literal",
        "name": "sort",
        "value": "FULL_PATH_ASC"
      }
    ],
    "concreteType": "NamespaceConnection",
    "kind": "LinkedField",
    "name": "namespaces",
    "plural": false,
    "selections": [
      {
        "alias": null,
        "args": null,
        "concreteType": "NamespaceEdge",
        "kind": "LinkedField",
        "name": "edges",
        "plural": true,
        "selections": [
          {
            "alias": null,
            "args": null,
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
              {
                "alias": null,
                "args": null,
                "kind": "ScalarField",
                "name": "id",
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
          }
        ],
        "storageKey": null
      }
    ],
    "storageKey": null
  }
];
return {
  "fragment": {
    "argumentDefinitions": (v0/*:: as any*/),
    "kind": "Fragment",
    "metadata": null,
    "name": "auditEventSearchFieldsNamespacesQuery",
    "selections": (v1/*:: as any*/),
    "type": "Query",
    "abstractKey": null
  },
  "kind": "Request",
  "operation": {
    "argumentDefinitions": (v0/*:: as any*/),
    "kind": "Operation",
    "name": "auditEventSearchFieldsNamespacesQuery",
    "selections": (v1/*:: as any*/)
  },
  "params": {
    "cacheID": "ec837e008a3bec98609a4acde7a34d6c",
    "id": null,
    "metadata": {},
    "name": "auditEventSearchFieldsNamespacesQuery",
    "operationKind": "query",
    "text": "query auditEventSearchFieldsNamespacesQuery(\n  $search: String!\n) {\n  namespaces(first: 50, search: $search, sort: FULL_PATH_ASC) {\n    edges {\n      node {\n        __typename\n        id\n        fullPath\n      }\n    }\n  }\n}\n"
  }
};
})();

(node as any).hash = "0ecd96f120e243140221354b0f04e307";

export default node;
