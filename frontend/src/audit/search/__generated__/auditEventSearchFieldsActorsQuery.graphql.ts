/**
 * @generated SignedSource<<e3699e4940088e988383419b45eb97a9>>
 * @lightSyntaxTransform
 */

/* tslint:disable */
/* eslint-disable */
// @ts-nocheck

import { ConcreteRequest } from 'relay-runtime';
export type auditEventSearchFieldsActorsQuery$variables = {
  groupPath: string;
  hasGroup: boolean;
  search: string;
};
export type auditEventSearchFieldsActorsQuery$data = {
  readonly group?: {
    readonly serviceAccounts: {
      readonly edges: ReadonlyArray<{
        readonly node: {
          readonly id: string;
          readonly resourcePath: string;
        } | null | undefined;
      } | null | undefined> | null | undefined;
    };
  } | null | undefined;
  readonly users: {
    readonly edges: ReadonlyArray<{
      readonly node: {
        readonly id: string;
        readonly username: string;
      } | null | undefined;
    } | null | undefined> | null | undefined;
  };
};
export type auditEventSearchFieldsActorsQuery = {
  response: auditEventSearchFieldsActorsQuery$data;
  variables: auditEventSearchFieldsActorsQuery$variables;
};

const node: ConcreteRequest = (function(){
var v0 = {
  "defaultValue": null,
  "kind": "LocalArgument",
  "name": "groupPath"
},
v1 = {
  "defaultValue": null,
  "kind": "LocalArgument",
  "name": "hasGroup"
},
v2 = {
  "defaultValue": null,
  "kind": "LocalArgument",
  "name": "search"
},
v3 = {
  "kind": "Literal",
  "name": "first",
  "value": 50
},
v4 = {
  "kind": "Variable",
  "name": "search",
  "variableName": "search"
},
v5 = {
  "alias": null,
  "args": null,
  "kind": "ScalarField",
  "name": "id",
  "storageKey": null
},
v6 = {
  "alias": null,
  "args": [
    (v3/*:: as any*/),
    (v4/*:: as any*/)
  ],
  "concreteType": "UserConnection",
  "kind": "LinkedField",
  "name": "users",
  "plural": false,
  "selections": [
    {
      "alias": null,
      "args": null,
      "concreteType": "UserEdge",
      "kind": "LinkedField",
      "name": "edges",
      "plural": true,
      "selections": [
        {
          "alias": null,
          "args": null,
          "concreteType": "User",
          "kind": "LinkedField",
          "name": "node",
          "plural": false,
          "selections": [
            (v5/*:: as any*/),
            {
              "alias": null,
              "args": null,
              "kind": "ScalarField",
              "name": "username",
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
},
v7 = [
  {
    "kind": "Variable",
    "name": "fullPath",
    "variableName": "groupPath"
  }
],
v8 = {
  "alias": null,
  "args": [
    (v3/*:: as any*/),
    {
      "kind": "Literal",
      "name": "includeInherited",
      "value": true
    },
    (v4/*:: as any*/)
  ],
  "concreteType": "ServiceAccountConnection",
  "kind": "LinkedField",
  "name": "serviceAccounts",
  "plural": false,
  "selections": [
    {
      "alias": null,
      "args": null,
      "concreteType": "ServiceAccountEdge",
      "kind": "LinkedField",
      "name": "edges",
      "plural": true,
      "selections": [
        {
          "alias": null,
          "args": null,
          "concreteType": "ServiceAccount",
          "kind": "LinkedField",
          "name": "node",
          "plural": false,
          "selections": [
            (v5/*:: as any*/),
            {
              "alias": null,
              "args": null,
              "kind": "ScalarField",
              "name": "resourcePath",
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
};
return {
  "fragment": {
    "argumentDefinitions": [
      (v0/*:: as any*/),
      (v1/*:: as any*/),
      (v2/*:: as any*/)
    ],
    "kind": "Fragment",
    "metadata": null,
    "name": "auditEventSearchFieldsActorsQuery",
    "selections": [
      (v6/*:: as any*/),
      {
        "condition": "hasGroup",
        "kind": "Condition",
        "passingValue": true,
        "selections": [
          {
            "alias": null,
            "args": (v7/*:: as any*/),
            "concreteType": "Group",
            "kind": "LinkedField",
            "name": "group",
            "plural": false,
            "selections": [
              (v8/*:: as any*/)
            ],
            "storageKey": null
          }
        ]
      }
    ],
    "type": "Query",
    "abstractKey": null
  },
  "kind": "Request",
  "operation": {
    "argumentDefinitions": [
      (v2/*:: as any*/),
      (v0/*:: as any*/),
      (v1/*:: as any*/)
    ],
    "kind": "Operation",
    "name": "auditEventSearchFieldsActorsQuery",
    "selections": [
      (v6/*:: as any*/),
      {
        "condition": "hasGroup",
        "kind": "Condition",
        "passingValue": true,
        "selections": [
          {
            "alias": null,
            "args": (v7/*:: as any*/),
            "concreteType": "Group",
            "kind": "LinkedField",
            "name": "group",
            "plural": false,
            "selections": [
              (v8/*:: as any*/),
              (v5/*:: as any*/)
            ],
            "storageKey": null
          }
        ]
      }
    ]
  },
  "params": {
    "cacheID": "983b3f0dc0d95a18351ca7bf3ab3edf1",
    "id": null,
    "metadata": {},
    "name": "auditEventSearchFieldsActorsQuery",
    "operationKind": "query",
    "text": "query auditEventSearchFieldsActorsQuery(\n  $search: String!\n  $groupPath: String!\n  $hasGroup: Boolean!\n) {\n  users(first: 50, search: $search) {\n    edges {\n      node {\n        id\n        username\n      }\n    }\n  }\n  group(fullPath: $groupPath) @include(if: $hasGroup) {\n    serviceAccounts(first: 50, search: $search, includeInherited: true) {\n      edges {\n        node {\n          id\n          resourcePath\n        }\n      }\n    }\n    id\n  }\n}\n"
  }
};
})();

(node as any).hash = "24124b08c8088835e7dc448bb3d2ad69";

export default node;
