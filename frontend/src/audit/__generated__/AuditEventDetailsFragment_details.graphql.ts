/**
 * @generated SignedSource<<d7265687e9211df3049e23e15270c508>>
 * @lightSyntaxTransform
 */

/* tslint:disable */
/* eslint-disable */
// @ts-nocheck

import { ReaderFragment } from 'relay-runtime';
export type AuditEventMemberType = "SERVICE_ACCOUNT" | "TEAM" | "USER" | "%future added value";
import { FragmentRefs } from "relay-runtime";
export type AuditEventDetailsFragment_details$data = {
  readonly __typename: "AuditEventAdminModeDetails";
  readonly expiresAt: any | null | undefined;
  readonly " $fragmentType": "AuditEventDetailsFragment_details";
} | {
  readonly __typename: "AuditEventMembershipUpdateDetails";
  readonly member: {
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
  readonly memberId: string | null | undefined;
  readonly memberType: AuditEventMemberType | null | undefined;
  readonly previousRole: {
    readonly name: string;
  } | null | undefined;
  readonly previousRoleId: string | null | undefined;
  readonly role: {
    readonly name: string;
  } | null | undefined;
  readonly roleId: string | null | undefined;
  readonly " $fragmentType": "AuditEventDetailsFragment_details";
} | {
  // This will never be '%other', but we need some
  // value in case none of the concrete values match.
  readonly __typename: "%other";
  readonly " $fragmentType": "AuditEventDetailsFragment_details";
};
export type AuditEventDetailsFragment_details$key = {
  readonly " $data"?: AuditEventDetailsFragment_details$data;
  readonly " $fragmentSpreads": FragmentRefs<"AuditEventDetailsFragment_details">;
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
    "name": "name",
    "storageKey": null
  }
];
return {
  "argumentDefinitions": [],
  "kind": "Fragment",
  "metadata": null,
  "name": "AuditEventDetailsFragment_details",
  "selections": [
    (v0/*:: as any*/),
    {
      "kind": "InlineFragment",
      "selections": [
        {
          "alias": null,
          "args": null,
          "kind": "ScalarField",
          "name": "expiresAt",
          "storageKey": null
        }
      ],
      "type": "AuditEventAdminModeDetails",
      "abstractKey": null
    },
    {
      "kind": "InlineFragment",
      "selections": [
        {
          "alias": null,
          "args": null,
          "kind": "ScalarField",
          "name": "memberType",
          "storageKey": null
        },
        {
          "alias": null,
          "args": null,
          "kind": "ScalarField",
          "name": "memberId",
          "storageKey": null
        },
        {
          "alias": null,
          "args": null,
          "concreteType": null,
          "kind": "LinkedField",
          "name": "member",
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
              "selections": [
                {
                  "alias": null,
                  "args": null,
                  "kind": "ScalarField",
                  "name": "resourcePath",
                  "storageKey": null
                }
              ],
              "type": "ServiceAccount",
              "abstractKey": null
            },
            {
              "kind": "InlineFragment",
              "selections": (v1/*:: as any*/),
              "type": "Team",
              "abstractKey": null
            }
          ],
          "storageKey": null
        },
        {
          "alias": null,
          "args": null,
          "kind": "ScalarField",
          "name": "previousRoleId",
          "storageKey": null
        },
        {
          "alias": null,
          "args": null,
          "concreteType": "Role",
          "kind": "LinkedField",
          "name": "previousRole",
          "plural": false,
          "selections": (v1/*:: as any*/),
          "storageKey": null
        },
        {
          "alias": null,
          "args": null,
          "kind": "ScalarField",
          "name": "roleId",
          "storageKey": null
        },
        {
          "alias": null,
          "args": null,
          "concreteType": "Role",
          "kind": "LinkedField",
          "name": "role",
          "plural": false,
          "selections": (v1/*:: as any*/),
          "storageKey": null
        }
      ],
      "type": "AuditEventMembershipUpdateDetails",
      "abstractKey": null
    }
  ],
  "type": "AuditEventDetails",
  "abstractKey": "__isAuditEventDetails"
};
})();

(node as any).hash = "36b18d22c64884ab8141e8b93fb90420";

export default node;
