/**
 * @generated SignedSource<<6aa69967b669796601de34acb8992dc6>>
 * @lightSyntaxTransform
 */

/* tslint:disable */
/* eslint-disable */
// @ts-nocheck

import { ConcreteRequest } from 'relay-runtime';
export type VerifyAuditEventInput = {
  clientMutationId?: string | null | undefined;
  id: string;
};
export type AuditEventProofVerifyMutation$variables = {
  input: VerifyAuditEventInput;
};
export type AuditEventProofVerifyMutation$data = {
  readonly verifyAuditEvent: {
    readonly problems: ReadonlyArray<{
      readonly message: string;
    }>;
    readonly verification: {
      readonly failure: string | null | undefined;
      readonly signedAt: any | null | undefined;
      readonly treeSize: number;
      readonly verified: boolean;
    } | null | undefined;
  };
};
export type AuditEventProofVerifyMutation = {
  response: AuditEventProofVerifyMutation$data;
  variables: AuditEventProofVerifyMutation$variables;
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
    "concreteType": "VerifyAuditEventPayload",
    "kind": "LinkedField",
    "name": "verifyAuditEvent",
    "plural": false,
    "selections": [
      {
        "alias": null,
        "args": null,
        "concreteType": "AuditEventVerification",
        "kind": "LinkedField",
        "name": "verification",
        "plural": false,
        "selections": [
          {
            "alias": null,
            "args": null,
            "kind": "ScalarField",
            "name": "verified",
            "storageKey": null
          },
          {
            "alias": null,
            "args": null,
            "kind": "ScalarField",
            "name": "failure",
            "storageKey": null
          },
          {
            "alias": null,
            "args": null,
            "kind": "ScalarField",
            "name": "treeSize",
            "storageKey": null
          },
          {
            "alias": null,
            "args": null,
            "kind": "ScalarField",
            "name": "signedAt",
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
    "name": "AuditEventProofVerifyMutation",
    "selections": (v1/*:: as any*/),
    "type": "Mutation",
    "abstractKey": null
  },
  "kind": "Request",
  "operation": {
    "argumentDefinitions": (v0/*:: as any*/),
    "kind": "Operation",
    "name": "AuditEventProofVerifyMutation",
    "selections": (v1/*:: as any*/)
  },
  "params": {
    "cacheID": "2f7c7280c25cbb558a894e8c674c67f2",
    "id": null,
    "metadata": {},
    "name": "AuditEventProofVerifyMutation",
    "operationKind": "mutation",
    "text": "mutation AuditEventProofVerifyMutation(\n  $input: VerifyAuditEventInput!\n) {\n  verifyAuditEvent(input: $input) {\n    verification {\n      verified\n      failure\n      treeSize\n      signedAt\n    }\n    problems {\n      message\n    }\n  }\n}\n"
  }
};
})();

(node as any).hash = "f7b764f43d691bb8649c6e843b679135";

export default node;
