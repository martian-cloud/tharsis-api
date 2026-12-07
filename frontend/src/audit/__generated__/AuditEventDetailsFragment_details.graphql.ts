/**
 * @generated SignedSource<<82dd1d47049255add1ecc4ce442e3046>>
 * @lightSyntaxTransform
 */

/* tslint:disable */
/* eslint-disable */
// @ts-nocheck

import { ReaderFragment } from 'relay-runtime';
import { FragmentRefs } from "relay-runtime";
export type AuditEventDetailsFragment_details$data = {
  readonly changedFields: ReadonlyArray<string>;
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
      readonly __typename: "AuditEventListValue";
      readonly items: ReadonlyArray<{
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
      }>;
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
      readonly __typename: "AuditEventListValue";
      readonly items: ReadonlyArray<{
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
      }>;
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
  readonly fields: ReadonlyArray<{
    readonly name: string;
    readonly value: {
      readonly __typename: "AuditEventBooleanValue";
      readonly boolean: boolean;
    } | {
      readonly __typename: "AuditEventEnumValue";
      readonly enum: string;
    } | {
      readonly __typename: "AuditEventIntegerValue";
      readonly integer: number;
    } | {
      readonly __typename: "AuditEventListValue";
      readonly items: ReadonlyArray<{
        readonly __typename: "AuditEventBooleanValue";
        readonly boolean: boolean;
      } | {
        readonly __typename: "AuditEventEnumValue";
        readonly enum: string;
      } | {
        readonly __typename: "AuditEventIntegerValue";
        readonly integer: number;
      } | {
        readonly __typename: "AuditEventObjectValue";
        readonly fields: ReadonlyArray<{
          readonly name: string;
          readonly value: {
            readonly __typename: "AuditEventBooleanValue";
            readonly boolean: boolean;
          } | {
            readonly __typename: "AuditEventEnumValue";
            readonly enum: string;
          } | {
            readonly __typename: "AuditEventIntegerValue";
            readonly integer: number;
          } | {
            readonly __typename: "AuditEventListValue";
            readonly items: ReadonlyArray<{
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
            }>;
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
        }>;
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
      }>;
    } | {
      readonly __typename: "AuditEventObjectValue";
      readonly fields: ReadonlyArray<{
        readonly name: string;
        readonly value: {
          readonly __typename: "AuditEventBooleanValue";
          readonly boolean: boolean;
        } | {
          readonly __typename: "AuditEventEnumValue";
          readonly enum: string;
        } | {
          readonly __typename: "AuditEventIntegerValue";
          readonly integer: number;
        } | {
          readonly __typename: "AuditEventListValue";
          readonly items: ReadonlyArray<{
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
          }>;
        } | {
          readonly __typename: "AuditEventObjectValue";
          readonly fields: ReadonlyArray<{
            readonly name: string;
            readonly value: {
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
          }>;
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
      }>;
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
  }>;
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
v2 = {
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
v3 = {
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
v4 = {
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
v5 = {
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
v6 = {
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
v7 = [
  {
    "alias": null,
    "args": null,
    "kind": "ScalarField",
    "name": "resourcePath",
    "storageKey": null
  }
],
v8 = [
  (v0/*:: as any*/)
],
v9 = {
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
          "selections": (v7/*:: as any*/),
          "type": "ServiceAccount",
          "abstractKey": null
        },
        {
          "kind": "InlineFragment",
          "selections": (v8/*:: as any*/),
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
          "selections": (v8/*:: as any*/),
          "type": "Role",
          "abstractKey": null
        },
        {
          "kind": "InlineFragment",
          "selections": (v8/*:: as any*/),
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
          "selections": (v7/*:: as any*/),
          "type": "ManagedIdentity",
          "abstractKey": null
        }
      ],
      "storageKey": null
    }
  ],
  "type": "AuditEventReferenceValue",
  "abstractKey": null
},
v10 = [
  (v1/*:: as any*/),
  (v2/*:: as any*/),
  (v3/*:: as any*/),
  (v4/*:: as any*/),
  (v5/*:: as any*/),
  (v6/*:: as any*/),
  (v9/*:: as any*/)
],
v11 = {
  "kind": "InlineFragment",
  "selections": [
    {
      "alias": null,
      "args": null,
      "concreteType": null,
      "kind": "LinkedField",
      "name": "items",
      "plural": true,
      "selections": (v10/*:: as any*/),
      "storageKey": null
    }
  ],
  "type": "AuditEventListValue",
  "abstractKey": null
},
v12 = [
  (v1/*:: as any*/),
  (v2/*:: as any*/),
  (v3/*:: as any*/),
  (v4/*:: as any*/),
  (v5/*:: as any*/),
  (v6/*:: as any*/),
  (v9/*:: as any*/),
  (v11/*:: as any*/)
];
return {
  "argumentDefinitions": [],
  "kind": "Fragment",
  "metadata": null,
  "name": "AuditEventDetailsFragment_details",
  "selections": [
    {
      "alias": null,
      "args": null,
      "kind": "ScalarField",
      "name": "changedFields",
      "storageKey": null
    },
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
          "selections": (v12/*:: as any*/),
          "storageKey": null
        },
        {
          "alias": null,
          "args": null,
          "concreteType": null,
          "kind": "LinkedField",
          "name": "current",
          "plural": false,
          "selections": (v12/*:: as any*/),
          "storageKey": null
        }
      ],
      "storageKey": null
    },
    {
      "alias": null,
      "args": null,
      "concreteType": "AuditEventDetailField",
      "kind": "LinkedField",
      "name": "fields",
      "plural": true,
      "selections": [
        (v0/*:: as any*/),
        {
          "alias": null,
          "args": null,
          "concreteType": null,
          "kind": "LinkedField",
          "name": "value",
          "plural": false,
          "selections": [
            (v1/*:: as any*/),
            (v2/*:: as any*/),
            (v3/*:: as any*/),
            (v4/*:: as any*/),
            (v5/*:: as any*/),
            (v6/*:: as any*/),
            (v9/*:: as any*/),
            {
              "kind": "InlineFragment",
              "selections": [
                {
                  "alias": null,
                  "args": null,
                  "concreteType": null,
                  "kind": "LinkedField",
                  "name": "items",
                  "plural": true,
                  "selections": [
                    (v1/*:: as any*/),
                    (v2/*:: as any*/),
                    (v3/*:: as any*/),
                    (v4/*:: as any*/),
                    (v5/*:: as any*/),
                    (v6/*:: as any*/),
                    (v9/*:: as any*/),
                    {
                      "kind": "InlineFragment",
                      "selections": [
                        {
                          "alias": null,
                          "args": null,
                          "concreteType": "AuditEventDetailField",
                          "kind": "LinkedField",
                          "name": "fields",
                          "plural": true,
                          "selections": [
                            (v0/*:: as any*/),
                            {
                              "alias": null,
                              "args": null,
                              "concreteType": null,
                              "kind": "LinkedField",
                              "name": "value",
                              "plural": false,
                              "selections": (v12/*:: as any*/),
                              "storageKey": null
                            }
                          ],
                          "storageKey": null
                        }
                      ],
                      "type": "AuditEventObjectValue",
                      "abstractKey": null
                    }
                  ],
                  "storageKey": null
                }
              ],
              "type": "AuditEventListValue",
              "abstractKey": null
            },
            {
              "kind": "InlineFragment",
              "selections": [
                {
                  "alias": null,
                  "args": null,
                  "concreteType": "AuditEventDetailField",
                  "kind": "LinkedField",
                  "name": "fields",
                  "plural": true,
                  "selections": [
                    (v0/*:: as any*/),
                    {
                      "alias": null,
                      "args": null,
                      "concreteType": null,
                      "kind": "LinkedField",
                      "name": "value",
                      "plural": false,
                      "selections": [
                        (v1/*:: as any*/),
                        (v2/*:: as any*/),
                        (v3/*:: as any*/),
                        (v4/*:: as any*/),
                        (v5/*:: as any*/),
                        (v6/*:: as any*/),
                        (v9/*:: as any*/),
                        (v11/*:: as any*/),
                        {
                          "kind": "InlineFragment",
                          "selections": [
                            {
                              "alias": null,
                              "args": null,
                              "concreteType": "AuditEventDetailField",
                              "kind": "LinkedField",
                              "name": "fields",
                              "plural": true,
                              "selections": [
                                (v0/*:: as any*/),
                                {
                                  "alias": null,
                                  "args": null,
                                  "concreteType": null,
                                  "kind": "LinkedField",
                                  "name": "value",
                                  "plural": false,
                                  "selections": (v10/*:: as any*/),
                                  "storageKey": null
                                }
                              ],
                              "storageKey": null
                            }
                          ],
                          "type": "AuditEventObjectValue",
                          "abstractKey": null
                        }
                      ],
                      "storageKey": null
                    }
                  ],
                  "storageKey": null
                }
              ],
              "type": "AuditEventObjectValue",
              "abstractKey": null
            }
          ],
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

(node as any).hash = "4c028bbfd9fc549b9365079796f6d571";

export default node;
