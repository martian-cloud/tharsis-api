/**
 * @generated SignedSource<<ca06d55c5d1825a822b912ac5ed4c533>>
 * @lightSyntaxTransform
 */

/* tslint:disable */
/* eslint-disable */
// @ts-nocheck

import { ReaderFragment } from 'relay-runtime';
import { FragmentRefs } from "relay-runtime";
export type AuditEventDetailsFragment_scalar$data = {
  readonly __typename: "AuditEventBooleanValue";
  readonly boolean: boolean;
  readonly " $fragmentType": "AuditEventDetailsFragment_scalar";
} | {
  readonly __typename: "AuditEventEnumValue";
  readonly enum: string;
  readonly " $fragmentType": "AuditEventDetailsFragment_scalar";
} | {
  readonly __typename: "AuditEventIntegerValue";
  readonly integer: number;
  readonly " $fragmentType": "AuditEventDetailsFragment_scalar";
} | {
  readonly __typename: "AuditEventReferenceValue";
  readonly resource: {
    readonly __typename: "FederatedRegistry";
    readonly hostname: string;
  } | {
    readonly __typename: "Group";
    readonly fullPath: string;
  } | {
    readonly __typename: "ManagedIdentity";
    readonly resourcePath: string;
  } | {
    readonly __typename: "Policy";
    readonly name: string;
  } | {
    readonly __typename: "Role";
    readonly name: string;
  } | {
    readonly __typename: "ServiceAccount";
    readonly resourcePath: string;
  } | {
    readonly __typename: "Team";
    readonly name: string;
  } | {
    readonly __typename: "User";
    readonly username: string;
  } | {
    // This will never be '%other', but we need some
    // value in case none of the concrete values match.
    readonly __typename: "%other";
  } | null | undefined;
  readonly resourceId: string;
  readonly resourceType: string;
  readonly " $fragmentType": "AuditEventDetailsFragment_scalar";
} | {
  readonly __typename: "AuditEventStringValue";
  readonly string: string;
  readonly " $fragmentType": "AuditEventDetailsFragment_scalar";
} | {
  readonly __typename: "AuditEventTimeValue";
  readonly time: any;
  readonly " $fragmentType": "AuditEventDetailsFragment_scalar";
} | {
  // This will never be '%other', but we need some
  // value in case none of the concrete values match.
  readonly __typename: "%other";
  readonly " $fragmentType": "AuditEventDetailsFragment_scalar";
};
export type AuditEventDetailsFragment_scalar$key = {
  readonly " $data"?: AuditEventDetailsFragment_scalar$data;
  readonly " $fragmentSpreads": FragmentRefs<"AuditEventDetailsFragment_scalar">;
};

const node: ReaderFragment = (function(){
var v0 = {
  "alias": null,
  "args": null,
  "kind": "ScalarField",
  "name": "__typename",
  "storageKey": null
},
v1 = [
  {
    "alias": null,
    "args": null,
    "kind": "ScalarField",
    "name": "resourcePath",
    "storageKey": null
  }
],
v2 = [
  {
    "alias": null,
    "args": null,
    "kind": "ScalarField",
    "name": "name",
    "storageKey": null
  }
];
return {
  "argumentDefinitions": [],
  "kind": "Fragment",
  "metadata": null,
  "name": "AuditEventDetailsFragment_scalar",
  "selections": [
    (v0/*:: as any*/),
    {
      "kind": "InlineFragment",
      "selections": [
        {
          "alias": null,
          "args": null,
          "kind": "ScalarField",
          "name": "string",
          "storageKey": null
        }
      ],
      "type": "AuditEventStringValue",
      "abstractKey": null
    },
    {
      "kind": "InlineFragment",
      "selections": [
        {
          "alias": null,
          "args": null,
          "kind": "ScalarField",
          "name": "boolean",
          "storageKey": null
        }
      ],
      "type": "AuditEventBooleanValue",
      "abstractKey": null
    },
    {
      "kind": "InlineFragment",
      "selections": [
        {
          "alias": null,
          "args": null,
          "kind": "ScalarField",
          "name": "integer",
          "storageKey": null
        }
      ],
      "type": "AuditEventIntegerValue",
      "abstractKey": null
    },
    {
      "kind": "InlineFragment",
      "selections": [
        {
          "alias": null,
          "args": null,
          "kind": "ScalarField",
          "name": "time",
          "storageKey": null
        }
      ],
      "type": "AuditEventTimeValue",
      "abstractKey": null
    },
    {
      "kind": "InlineFragment",
      "selections": [
        {
          "alias": null,
          "args": null,
          "kind": "ScalarField",
          "name": "enum",
          "storageKey": null
        }
      ],
      "type": "AuditEventEnumValue",
      "abstractKey": null
    },
    {
      "kind": "InlineFragment",
      "selections": [
        {
          "alias": null,
          "args": null,
          "kind": "ScalarField",
          "name": "resourceType",
          "storageKey": null
        },
        {
          "alias": null,
          "args": null,
          "kind": "ScalarField",
          "name": "resourceId",
          "storageKey": null
        },
        {
          "alias": null,
          "args": null,
          "concreteType": null,
          "kind": "LinkedField",
          "name": "resource",
          "plural": false,
          "selections": [
            (v0/*:: as any*/),
            {
              "kind": "InlineFragment",
              "selections": [
                {
                  "alias": null,
                  "args": null,
                  "kind": "ScalarField",
                  "name": "username",
                  "storageKey": null
                }
              ],
              "type": "User",
              "abstractKey": null
            },
            {
              "kind": "InlineFragment",
              "selections": (v1/*:: as any*/),
              "type": "ServiceAccount",
              "abstractKey": null
            },
            {
              "kind": "InlineFragment",
              "selections": (v2/*:: as any*/),
              "type": "Team",
              "abstractKey": null
            },
            {
              "kind": "InlineFragment",
              "selections": [
                {
                  "alias": null,
                  "args": null,
                  "kind": "ScalarField",
                  "name": "fullPath",
                  "storageKey": null
                }
              ],
              "type": "Group",
              "abstractKey": null
            },
            {
              "kind": "InlineFragment",
              "selections": (v2/*:: as any*/),
              "type": "Role",
              "abstractKey": null
            },
            {
              "kind": "InlineFragment",
              "selections": (v2/*:: as any*/),
              "type": "Policy",
              "abstractKey": null
            },
            {
              "kind": "InlineFragment",
              "selections": [
                {
                  "alias": null,
                  "args": null,
                  "kind": "ScalarField",
                  "name": "hostname",
                  "storageKey": null
                }
              ],
              "type": "FederatedRegistry",
              "abstractKey": null
            },
            {
              "kind": "InlineFragment",
              "selections": (v1/*:: as any*/),
              "type": "ManagedIdentity",
              "abstractKey": null
            }
          ],
          "storageKey": null
        }
      ],
      "type": "AuditEventReferenceValue",
      "abstractKey": null
    }
  ],
  "type": "AuditEventDetailValue",
  "abstractKey": "__isAuditEventDetailValue"
};
})();

(node as any).hash = "67c9facea30b7041b11bc0253d5090a1";

export default node;
