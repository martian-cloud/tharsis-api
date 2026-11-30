/**
 * @generated SignedSource<<6063f6b5c80d09f9b5b6afd8454d172f>>
 * @lightSyntaxTransform
 */

/* tslint:disable */
/* eslint-disable */
// @ts-nocheck

import { ConcreteRequest } from 'relay-runtime';
export type useAuditEventActionsQuery$variables = Record<PropertyKey, never>;
export type useAuditEventActionsQuery$data = {
  readonly auditEventActions: ReadonlyArray<string>;
};
export type useAuditEventActionsQuery = {
  response: useAuditEventActionsQuery$data;
  variables: useAuditEventActionsQuery$variables;
};

const node: ConcreteRequest = (function(){
var v0 = [
  {
    "alias": null,
    "args": null,
    "kind": "ScalarField",
    "name": "auditEventActions",
    "storageKey": null
  }
];
return {
  "fragment": {
    "argumentDefinitions": [],
    "kind": "Fragment",
    "metadata": null,
    "name": "useAuditEventActionsQuery",
    "selections": (v0/*:: as any*/),
    "type": "Query",
    "abstractKey": null
  },
  "kind": "Request",
  "operation": {
    "argumentDefinitions": [],
    "kind": "Operation",
    "name": "useAuditEventActionsQuery",
    "selections": (v0/*:: as any*/)
  },
  "params": {
    "cacheID": "20916e46f60b972ab31b4f855fbc3838",
    "id": null,
    "metadata": {},
    "name": "useAuditEventActionsQuery",
    "operationKind": "query",
    "text": "query useAuditEventActionsQuery {\n  auditEventActions\n}\n"
  }
};
})();

(node as any).hash = "a206e519d01b471a0fe6c2fc6ab58eff";

export default node;
