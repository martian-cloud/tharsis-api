/**
 * @generated SignedSource<<e38ff751819181928993d4ee667b3c35>>
 * @lightSyntaxTransform
 */

/* tslint:disable */
/* eslint-disable */
// @ts-nocheck

import { ConcreteRequest } from 'relay-runtime';
export type TerraformVersionSelectQuery$variables = Record<PropertyKey, never>;
export type TerraformVersionSelectQuery$data = {
  readonly terraformCLIVersions: {
    readonly versions: ReadonlyArray<string>;
  } | null | undefined;
};
export type TerraformVersionSelectQuery = {
  response: TerraformVersionSelectQuery$data;
  variables: TerraformVersionSelectQuery$variables;
};

const node: ConcreteRequest = (function(){
var v0 = [
  {
    "alias": null,
    "args": null,
    "concreteType": "TerraformCLIVersions",
    "kind": "LinkedField",
    "name": "terraformCLIVersions",
    "plural": false,
    "selections": [
      {
        "alias": null,
        "args": null,
        "kind": "ScalarField",
        "name": "versions",
        "storageKey": null
      }
    ],
    "storageKey": null
  }
];
return {
  "fragment": {
    "argumentDefinitions": [],
    "kind": "Fragment",
    "metadata": null,
    "name": "TerraformVersionSelectQuery",
    "selections": (v0/*:: as any*/),
    "type": "Query",
    "abstractKey": null
  },
  "kind": "Request",
  "operation": {
    "argumentDefinitions": [],
    "kind": "Operation",
    "name": "TerraformVersionSelectQuery",
    "selections": (v0/*:: as any*/)
  },
  "params": {
    "cacheID": "e9af35958ba2a50cb2afc14eb8672534",
    "id": null,
    "metadata": {},
    "name": "TerraformVersionSelectQuery",
    "operationKind": "query",
    "text": "query TerraformVersionSelectQuery {\n  terraformCLIVersions {\n    versions\n  }\n}\n"
  }
};
})();

(node as any).hash = "6de9244cd197481426cd7f5cab493c85";

export default node;
