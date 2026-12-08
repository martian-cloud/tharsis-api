/**
 * @generated SignedSource<<6fdc87ba9bf98ea58cc128d9c2f43872>>
 * @lightSyntaxTransform
 */

/* tslint:disable */
/* eslint-disable */
// @ts-nocheck

import { ReaderFragment } from 'relay-runtime';
import { FragmentRefs } from "relay-runtime";
export type AuditEventDetailsFragment_summary$data = {
  readonly changes: ReadonlyArray<{
    readonly current: {
      readonly __typename: "AuditEventBooleanValue";
      readonly boolean: boolean;
    } | {
      readonly __typename: "AuditEventEnumValue";
      readonly enum: string;
    } | {
      readonly __typename: "AuditEventIntegerValue";
      readonly integer: number;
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
    } | {
      readonly __typename: "AuditEventStringValue";
      readonly string: string;
    } | {
      readonly __typename: "AuditEventTimeValue";
      readonly time: any;
    } | {
      // This will never be '%other', but we need some
      // value in case none of the concrete values match.
      readonly __typename: "%other";
    } | null | undefined;
    readonly name: string;
    readonly previous: {
      readonly __typename: "AuditEventBooleanValue";
      readonly boolean: boolean;
    } | {
      readonly __typename: "AuditEventEnumValue";
      readonly enum: string;
    } | {
      readonly __typename: "AuditEventIntegerValue";
      readonly integer: number;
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
    } | {
      readonly __typename: "AuditEventStringValue";
      readonly string: string;
    } | {
      readonly __typename: "AuditEventTimeValue";
      readonly time: any;
    } | {
      // This will never be '%other', but we need some
      // value in case none of the concrete values match.
      readonly __typename: "%other";
    } | null | undefined;
    readonly summary: boolean;
  }>;
  readonly " $fragmentType": "AuditEventDetailsFragment_summary";
};
export type AuditEventDetailsFragment_summary$key = {
  readonly " $data"?: AuditEventDetailsFragment_summary$data;
  readonly " $fragmentSpreads": FragmentRefs<"AuditEventDetailsFragment_summary">;
};

const node: ReaderFragment = (function(){
var v0 = {
  "alias": null,
  "args": null,
  "kind": "ScalarField",
  "name": "name",
  "storageKey": null
},
v1 = {
  "alias": null,
  "args": null,
  "kind": "ScalarField",
  "name": "__typename",
  "storageKey": null
},
v2 = [
  {
    "alias": null,
    "args": null,
    "kind": "ScalarField",
    "name": "resourcePath",
    "storageKey": null
  }
],
v3 = [
  (v0/*:: as any*/)
],
v4 = [
  (v1/*:: as any*/),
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
          (v1/*:: as any*/),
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
            "selections": (v2/*:: as any*/),
            "type": "ServiceAccount",
            "abstractKey": null
          },
          {
            "kind": "InlineFragment",
            "selections": (v3/*:: as any*/),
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
            "selections": (v3/*:: as any*/),
            "type": "Role",
            "abstractKey": null
          },
          {
            "kind": "InlineFragment",
            "selections": (v3/*:: as any*/),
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
            "selections": (v2/*:: as any*/),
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
];
return {
  "argumentDefinitions": [],
  "kind": "Fragment",
  "metadata": null,
  "name": "AuditEventDetailsFragment_summary",
  "selections": [
    {
      "alias": null,
      "args": null,
      "concreteType": "AuditEventDetailChange",
      "kind": "LinkedField",
      "name": "changes",
      "plural": true,
      "selections": [
        (v0/*:: as any*/),
        {
          "alias": null,
          "args": null,
          "kind": "ScalarField",
          "name": "summary",
          "storageKey": null
        },
        {
          "alias": null,
          "args": null,
          "concreteType": null,
          "kind": "LinkedField",
          "name": "previous",
          "plural": false,
          "selections": (v4/*:: as any*/),
          "storageKey": null
        },
        {
          "alias": null,
          "args": null,
          "concreteType": null,
          "kind": "LinkedField",
          "name": "current",
          "plural": false,
          "selections": (v4/*:: as any*/),
          "storageKey": null
        }
      ],
      "storageKey": null
    }
  ],
  "type": "AuditEventDetails",
  "abstractKey": null
};
})();

(node as any).hash = "4742517c8af0a93cdeef644b1f003585";

export default node;
