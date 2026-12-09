/**
 * @generated SignedSource<<cb2bdd0627989fac4f80ca39ac0c3833>>
 * @lightSyntaxTransform
 */

/* tslint:disable */
/* eslint-disable */
// @ts-nocheck

import { ConcreteRequest } from 'relay-runtime';
export type ProblemType = "BAD_REQUEST" | "CONFLICT" | "FORBIDDEN" | "NOT_FOUND" | "SERVICE_UNAVAILABLE" | "%future added value";
export type CreateConfigurationVersionInput = {
  clientMutationId?: string | null | undefined;
  speculative?: boolean | null | undefined;
  workspaceId?: string | null | undefined;
  workspacePath?: string | null | undefined;
};
export type useCreateRun_ConfigVersionMutation$variables = {
  input: CreateConfigurationVersionInput;
};
export type useCreateRun_ConfigVersionMutation$data = {
  readonly createConfigurationVersion: {
    readonly configurationVersion: {
      readonly id: string;
    } | null | undefined;
    readonly problems: ReadonlyArray<{
      readonly field: ReadonlyArray<string> | null | undefined;
      readonly message: string;
      readonly type: ProblemType;
    }>;
  };
};
export type useCreateRun_ConfigVersionMutation = {
  response: useCreateRun_ConfigVersionMutation$data;
  variables: useCreateRun_ConfigVersionMutation$variables;
};

const node: ConcreteRequest = (function(){
var v0 = [
  {
    "defaultValue": null,
    "kind": "LocalArgument",
    "name": "input"
  }
],
v1 = [
  {
    "alias": null,
    "args": [
      {
        "kind": "Variable",
        "name": "input",
        "variableName": "input"
      }
    ],
    "concreteType": "ConfigurationVersionMutationPayload",
    "kind": "LinkedField",
    "name": "createConfigurationVersion",
    "plural": false,
    "selections": [
      {
        "alias": null,
        "args": null,
        "concreteType": "ConfigurationVersion",
        "kind": "LinkedField",
        "name": "configurationVersion",
        "plural": false,
        "selections": [
          {
            "alias": null,
            "args": null,
            "kind": "ScalarField",
            "name": "id",
            "storageKey": null
          }
        ],
        "storageKey": null
      },
      {
        "alias": null,
        "args": null,
        "concreteType": "Problem",
        "kind": "LinkedField",
        "name": "problems",
        "plural": true,
        "selections": [
          {
            "alias": null,
            "args": null,
            "kind": "ScalarField",
            "name": "message",
            "storageKey": null
          },
          {
            "alias": null,
            "args": null,
            "kind": "ScalarField",
            "name": "field",
            "storageKey": null
          },
          {
            "alias": null,
            "args": null,
            "kind": "ScalarField",
            "name": "type",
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
    "name": "useCreateRun_ConfigVersionMutation",
    "selections": (v1/*:: as any*/),
    "type": "Mutation",
    "abstractKey": null
  },
  "kind": "Request",
  "operation": {
    "argumentDefinitions": (v0/*:: as any*/),
    "kind": "Operation",
    "name": "useCreateRun_ConfigVersionMutation",
    "selections": (v1/*:: as any*/)
  },
  "params": {
    "cacheID": "002af9e89d7db4d930bdbf454e245185",
    "id": null,
    "metadata": {},
    "name": "useCreateRun_ConfigVersionMutation",
    "operationKind": "mutation",
    "text": "mutation useCreateRun_ConfigVersionMutation(\n  $input: CreateConfigurationVersionInput!\n) {\n  createConfigurationVersion(input: $input) {\n    configurationVersion {\n      id\n    }\n    problems {\n      message\n      field\n      type\n    }\n  }\n}\n"
  }
};
})();

(node as any).hash = "d1df2959b410c67e51c9246c00697682";

export default node;
