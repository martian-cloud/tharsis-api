/**
 * @generated SignedSource<<69cb420d6829e209e857c8df4517a507>>
 * @lightSyntaxTransform
 */

/* tslint:disable */
/* eslint-disable */
// @ts-nocheck

import { ConcreteRequest } from 'relay-runtime';
export type ProblemType = "BAD_REQUEST" | "CONFLICT" | "FORBIDDEN" | "NOT_FOUND" | "SERVICE_UNAVAILABLE" | "%future added value";
export type DeleteWorkspaceDependencyLockFileInput = {
  clientMutationId?: string | null | undefined;
  workspaceId: string;
};
export type WorkspaceLockedTerraformProvidersDeleteMutation$variables = {
  input: DeleteWorkspaceDependencyLockFileInput;
};
export type WorkspaceLockedTerraformProvidersDeleteMutation$data = {
  readonly deleteWorkspaceDependencyLockFile: {
    readonly problems: ReadonlyArray<{
      readonly field: ReadonlyArray<string> | null | undefined;
      readonly message: string;
      readonly type: ProblemType;
    }>;
    readonly workspace: {
      readonly dependencyLockFile: string | null | undefined;
      readonly hasDependencyLockFile: boolean;
      readonly id: string;
    } | null | undefined;
  };
};
export type WorkspaceLockedTerraformProvidersDeleteMutation = {
  response: WorkspaceLockedTerraformProvidersDeleteMutation$data;
  variables: WorkspaceLockedTerraformProvidersDeleteMutation$variables;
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
    "concreteType": "DeleteWorkspaceDependencyLockFilePayload",
    "kind": "LinkedField",
    "name": "deleteWorkspaceDependencyLockFile",
    "plural": false,
    "selections": [
      {
        "alias": null,
        "args": null,
        "concreteType": "Workspace",
        "kind": "LinkedField",
        "name": "workspace",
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
            "name": "dependencyLockFile",
            "storageKey": null
          },
          {
            "alias": null,
            "args": null,
            "kind": "ScalarField",
            "name": "hasDependencyLockFile",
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
    "name": "WorkspaceLockedTerraformProvidersDeleteMutation",
    "selections": (v1/*:: as any*/),
    "type": "Mutation",
    "abstractKey": null
  },
  "kind": "Request",
  "operation": {
    "argumentDefinitions": (v0/*:: as any*/),
    "kind": "Operation",
    "name": "WorkspaceLockedTerraformProvidersDeleteMutation",
    "selections": (v1/*:: as any*/)
  },
  "params": {
    "cacheID": "7d67276e459a643172f881abc8c1fcde",
    "id": null,
    "metadata": {},
    "name": "WorkspaceLockedTerraformProvidersDeleteMutation",
    "operationKind": "mutation",
    "text": "mutation WorkspaceLockedTerraformProvidersDeleteMutation(\n  $input: DeleteWorkspaceDependencyLockFileInput!\n) {\n  deleteWorkspaceDependencyLockFile(input: $input) {\n    workspace {\n      id\n      dependencyLockFile\n      hasDependencyLockFile\n    }\n    problems {\n      message\n      field\n      type\n    }\n  }\n}\n"
  }
};
})();

(node as any).hash = "3022e96dea67cb2738ad41e3d777bb11";

export default node;
