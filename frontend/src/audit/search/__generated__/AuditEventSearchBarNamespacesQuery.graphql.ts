/**
 * @generated SignedSource<<d69eb291e79238177295a383ab342a05>>
 * @lightSyntaxTransform
 */

/* tslint:disable */
/* eslint-disable */
// @ts-nocheck

import { ConcreteRequest } from 'relay-runtime';
export type AuditEventSearchBarNamespacesQuery$variables = {
  search: string;
};
export type AuditEventSearchBarNamespacesQuery$data = {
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
export type AuditEventSearchBarNamespacesQuery = {
  response: AuditEventSearchBarNamespacesQuery$data;
  variables: AuditEventSearchBarNamespacesQuery$variables;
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
    "name": "AuditEventSearchBarNamespacesQuery",
    "selections": (v1/*:: as any*/),
    "type": "Query",
    "abstractKey": null
  },
  "kind": "Request",
  "operation": {
    "argumentDefinitions": (v0/*:: as any*/),
    "kind": "Operation",
    "name": "AuditEventSearchBarNamespacesQuery",
    "selections": (v1/*:: as any*/)
  },
  "params": {
    "cacheID": "334f3c0cdc4f0ddec7805402d26afe1e",
    "id": null,
    "metadata": {},
    "name": "AuditEventSearchBarNamespacesQuery",
    "operationKind": "query",
    "text": "query AuditEventSearchBarNamespacesQuery(\n  $search: String!\n) {\n  namespaces(first: 50, search: $search, sort: FULL_PATH_ASC) {\n    edges {\n      node {\n        __typename\n        id\n        fullPath\n      }\n    }\n  }\n}\n"
  }
};
})();

(node as any).hash = "de1b8cf532cdffc63f8e8c8ad0c2ce4e";

export default node;
