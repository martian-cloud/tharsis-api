/**
 * @generated SignedSource<<1ea359ec0fabbd77424ca91416f82bbc>>
 * @lightSyntaxTransform
 */

/* tslint:disable */
/* eslint-disable */
// @ts-nocheck

import { ConcreteRequest } from 'relay-runtime';
export type ProblemType = "BAD_REQUEST" | "CONFLICT" | "FORBIDDEN" | "NOT_FOUND" | "SERVICE_UNAVAILABLE" | "%future added value";
export type VariableCategory = "environment" | "terraform" | "%future added value";
export type CreateVCSRunInput = {
  annotations?: ReadonlyArray<RunAnnotationInput> | null | undefined;
  autoApply?: boolean | null | undefined;
  clientMutationId?: string | null | undefined;
  isDestroy?: boolean | null | undefined;
  referenceName?: string | null | undefined;
  refresh?: boolean | null | undefined;
  refreshOnly?: boolean | null | undefined;
  speculative?: boolean | null | undefined;
  targetAddresses?: ReadonlyArray<string> | null | undefined;
  terraformVersion?: string | null | undefined;
  variables?: ReadonlyArray<RunVariableInput> | null | undefined;
  workspaceId?: string | null | undefined;
  workspacePath?: string | null | undefined;
};
export type RunAnnotationInput = {
  key: string;
  link?: string | null | undefined;
  value: string;
};
export type RunVariableInput = {
  category: VariableCategory;
  key: string;
  value: string;
};
export type useCreateRun_VCSRunMutation$variables = {
  input: CreateVCSRunInput;
};
export type useCreateRun_VCSRunMutation$data = {
  readonly createVCSRun: {
    readonly problems: ReadonlyArray<{
      readonly field: ReadonlyArray<string> | null | undefined;
      readonly message: string;
      readonly type: ProblemType;
    }>;
  };
};
export type useCreateRun_VCSRunMutation = {
  response: useCreateRun_VCSRunMutation$data;
  variables: useCreateRun_VCSRunMutation$variables;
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
    "concreteType": "CreateVCSRunPayload",
    "kind": "LinkedField",
    "name": "createVCSRun",
    "plural": false,
    "selections": [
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
    "name": "useCreateRun_VCSRunMutation",
    "selections": (v1/*:: as any*/),
    "type": "Mutation",
    "abstractKey": null
  },
  "kind": "Request",
  "operation": {
    "argumentDefinitions": (v0/*:: as any*/),
    "kind": "Operation",
    "name": "useCreateRun_VCSRunMutation",
    "selections": (v1/*:: as any*/)
  },
  "params": {
    "cacheID": "9a95b82b80d940a86a33925e83ccabc6",
    "id": null,
    "metadata": {},
    "name": "useCreateRun_VCSRunMutation",
    "operationKind": "mutation",
    "text": "mutation useCreateRun_VCSRunMutation(\n  $input: CreateVCSRunInput!\n) {\n  createVCSRun(input: $input) {\n    problems {\n      message\n      field\n      type\n    }\n  }\n}\n"
  }
};
})();

(node as any).hash = "445e6127b844e57b0a6a639b842de708";

export default node;
