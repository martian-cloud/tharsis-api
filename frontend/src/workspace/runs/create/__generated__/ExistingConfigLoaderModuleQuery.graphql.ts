/**
 * @generated SignedSource<<46c72c0a115313966f038e5553ca2978>>
 * @lightSyntaxTransform
 */

/* tslint:disable */
/* eslint-disable */
// @ts-nocheck

import { ConcreteRequest } from 'relay-runtime';
export type ExistingConfigLoaderModuleQuery$variables = {
  moduleName: string;
  registryNamespace: string;
  system: string;
};
export type ExistingConfigLoaderModuleQuery$data = {
  readonly terraformModule: {
    readonly groupPath: string;
    readonly id: string;
    readonly name: string;
    readonly private: boolean;
    readonly registryNamespace: string;
    readonly resourcePath: string;
    readonly source: string;
    readonly system: string;
  } | null | undefined;
};
export type ExistingConfigLoaderModuleQuery = {
  response: ExistingConfigLoaderModuleQuery$data;
  variables: ExistingConfigLoaderModuleQuery$variables;
};

const node: ConcreteRequest = (function(){
var v0 = {
  "defaultValue": null,
  "kind": "LocalArgument",
  "name": "moduleName"
},
v1 = {
  "defaultValue": null,
  "kind": "LocalArgument",
  "name": "registryNamespace"
},
v2 = {
  "defaultValue": null,
  "kind": "LocalArgument",
  "name": "system"
},
v3 = [
  {
    "alias": null,
    "args": [
      {
        "kind": "Variable",
        "name": "moduleName",
        "variableName": "moduleName"
      },
      {
        "kind": "Variable",
        "name": "registryNamespace",
        "variableName": "registryNamespace"
      },
      {
        "kind": "Variable",
        "name": "system",
        "variableName": "system"
      }
    ],
    "concreteType": "TerraformModule",
    "kind": "LinkedField",
    "name": "terraformModule",
    "plural": false,
    "selections": [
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
        "name": "name",
        "storageKey": null
      },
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
        "name": "private",
        "storageKey": null
      },
      {
        "alias": null,
        "args": null,
        "kind": "ScalarField",
        "name": "resourcePath",
        "storageKey": null
      },
      {
        "alias": null,
        "args": null,
        "kind": "ScalarField",
        "name": "groupPath",
        "storageKey": null
      },
      {
        "alias": null,
        "args": null,
        "kind": "ScalarField",
        "name": "registryNamespace",
        "storageKey": null
      },
      {
        "alias": null,
        "args": null,
        "kind": "ScalarField",
        "name": "system",
        "storageKey": null
      }
    ],
    "storageKey": null
  }
];
return {
  "fragment": {
    "argumentDefinitions": [
      (v0/*:: as any*/),
      (v1/*:: as any*/),
      (v2/*:: as any*/)
    ],
    "kind": "Fragment",
    "metadata": null,
    "name": "ExistingConfigLoaderModuleQuery",
    "selections": (v3/*:: as any*/),
    "type": "Query",
    "abstractKey": null
  },
  "kind": "Request",
  "operation": {
    "argumentDefinitions": [
      (v1/*:: as any*/),
      (v0/*:: as any*/),
      (v2/*:: as any*/)
    ],
    "kind": "Operation",
    "name": "ExistingConfigLoaderModuleQuery",
    "selections": (v3/*:: as any*/)
  },
  "params": {
    "cacheID": "dcb7ef7b67848c420077eab663a28464",
    "id": null,
    "metadata": {},
    "name": "ExistingConfigLoaderModuleQuery",
    "operationKind": "query",
    "text": "query ExistingConfigLoaderModuleQuery(\n  $registryNamespace: String!\n  $moduleName: String!\n  $system: String!\n) {\n  terraformModule(registryNamespace: $registryNamespace, moduleName: $moduleName, system: $system) {\n    id\n    name\n    source\n    private\n    resourcePath\n    groupPath\n    registryNamespace\n    system\n  }\n}\n"
  }
};
})();

(node as any).hash = "dc38cfdd9c8370a7b63b0991deb192a5";

export default node;
