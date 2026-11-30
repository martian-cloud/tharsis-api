/**
 * @generated SignedSource<<91c62f37fd323c3139df767a4f2a2723>>
 * @lightSyntaxTransform
 */

/* tslint:disable */
/* eslint-disable */
// @ts-nocheck

import { ConcreteRequest } from 'relay-runtime';
export type DecryptAuditEventActorPIIInput = {
  clientMutationId?: string | null | undefined;
  id: string;
};
export type AuditEventActorPIIDecryptMutation$variables = {
  input: DecryptAuditEventActorPIIInput;
};
export type AuditEventActorPIIDecryptMutation$data = {
  readonly decryptAuditEventActorPii: {
    readonly actorPii: {
      readonly email: string | null | undefined;
      readonly ip: string | null | undefined;
      readonly userAgent: string | null | undefined;
      readonly username: string | null | undefined;
    } | null | undefined;
    readonly problems: ReadonlyArray<{
      readonly message: string;
    }>;
  };
};
export type AuditEventActorPIIDecryptMutation = {
  response: AuditEventActorPIIDecryptMutation$data;
  variables: AuditEventActorPIIDecryptMutation$variables;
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
    "concreteType": "DecryptAuditEventActorPIIPayload",
    "kind": "LinkedField",
    "name": "decryptAuditEventActorPii",
    "plural": false,
    "selections": [
      {
        "alias": null,
        "args": null,
        "concreteType": "AuditEventActorPII",
        "kind": "LinkedField",
        "name": "actorPii",
        "plural": false,
        "selections": [
          {
            "alias": null,
            "args": null,
            "kind": "ScalarField",
            "name": "username",
            "storageKey": null
          },
          {
            "alias": null,
            "args": null,
            "kind": "ScalarField",
            "name": "email",
            "storageKey": null
          },
          {
            "alias": null,
            "args": null,
            "kind": "ScalarField",
            "name": "ip",
            "storageKey": null
          },
          {
            "alias": null,
            "args": null,
            "kind": "ScalarField",
            "name": "userAgent",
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
    "name": "AuditEventActorPIIDecryptMutation",
    "selections": (v1/*:: as any*/),
    "type": "Mutation",
    "abstractKey": null
  },
  "kind": "Request",
  "operation": {
    "argumentDefinitions": (v0/*:: as any*/),
    "kind": "Operation",
    "name": "AuditEventActorPIIDecryptMutation",
    "selections": (v1/*:: as any*/)
  },
  "params": {
    "cacheID": "ba73d830d6799cb570b58ac787eecdfd",
    "id": null,
    "metadata": {},
    "name": "AuditEventActorPIIDecryptMutation",
    "operationKind": "mutation",
    "text": "mutation AuditEventActorPIIDecryptMutation(\n  $input: DecryptAuditEventActorPIIInput!\n) {\n  decryptAuditEventActorPii(input: $input) {\n    actorPii {\n      username\n      email\n      ip\n      userAgent\n    }\n    problems {\n      message\n    }\n  }\n}\n"
  }
};
})();

(node as any).hash = "053efb54efbc9e407d13295c6fa58aaf";

export default node;
