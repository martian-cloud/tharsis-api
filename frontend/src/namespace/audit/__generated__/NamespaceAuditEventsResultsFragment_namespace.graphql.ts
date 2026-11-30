/**
 * @generated SignedSource<<35a0549d282448ee1c96fda3cd7f5150>>
 * @lightSyntaxTransform
 */

/* tslint:disable */
/* eslint-disable */
// @ts-nocheck

import { ReaderFragment } from 'relay-runtime';
import { FragmentRefs } from "relay-runtime";
export type NamespaceAuditEventsResultsFragment_namespace$data = {
  readonly auditEvents: {
    readonly edges: ReadonlyArray<{
      readonly node: {
        readonly id: string;
      } | null | undefined;
    } | null | undefined> | null | undefined;
    readonly " $fragmentSpreads": FragmentRefs<"AuditEventListFragment_connection">;
  };
  readonly id: string;
  readonly " $fragmentType": "NamespaceAuditEventsResultsFragment_namespace";
};
export type NamespaceAuditEventsResultsFragment_namespace$key = {
  readonly " $data"?: NamespaceAuditEventsResultsFragment_namespace$data;
  readonly " $fragmentSpreads": FragmentRefs<"NamespaceAuditEventsResultsFragment_namespace">;
};

import NamespaceAuditEventsPaginationQuery_graphql from './NamespaceAuditEventsPaginationQuery.graphql';

const node: ReaderFragment = (function(){
var v0 = [
  "auditEvents"
],
v1 = {
  "alias": null,
  "args": null,
  "kind": "ScalarField",
  "name": "id",
  "storageKey": null
};
return {
  "argumentDefinitions": [
    {
      "kind": "RootArgument",
      "name": "actions"
    },
    {
      "kind": "RootArgument",
      "name": "actorId"
    },
    {
      "kind": "RootArgument",
      "name": "actorIp"
    },
    {
      "kind": "RootArgument",
      "name": "actorTypes"
    },
    {
      "kind": "RootArgument",
      "name": "adminModeOnly"
    },
    {
      "kind": "RootArgument",
      "name": "after"
    },
    {
      "kind": "RootArgument",
      "name": "first"
    },
    {
      "kind": "RootArgument",
      "name": "includeDescendants"
    },
    {
      "kind": "RootArgument",
      "name": "requestId"
    },
    {
      "kind": "RootArgument",
      "name": "resourceTypes"
    },
    {
      "kind": "RootArgument",
      "name": "results"
    },
    {
      "kind": "RootArgument",
      "name": "targetId"
    },
    {
      "kind": "RootArgument",
      "name": "timeRangeEnd"
    },
    {
      "kind": "RootArgument",
      "name": "timeRangeStart"
    }
  ],
  "kind": "Fragment",
  "metadata": {
    "connection": [
      {
        "count": "first",
        "cursor": "after",
        "direction": "forward",
        "path": (v0/*:: as any*/)
      }
    ],
    "refetch": {
      "connection": {
        "forward": {
          "count": "first",
          "cursor": "after"
        },
        "backward": null,
        "path": (v0/*:: as any*/)
      },
      "fragmentPathInResult": [
        "node"
      ],
      "operation": NamespaceAuditEventsPaginationQuery_graphql,
      "identifierInfo": {
        "identifierField": "id",
        "identifierQueryVariableName": "id"
      }
    }
  },
  "name": "NamespaceAuditEventsResultsFragment_namespace",
  "selections": [
    {
      "alias": "auditEvents",
      "args": [
        {
          "kind": "Variable",
          "name": "actions",
          "variableName": "actions"
        },
        {
          "kind": "Variable",
          "name": "actorId",
          "variableName": "actorId"
        },
        {
          "kind": "Variable",
          "name": "actorIp",
          "variableName": "actorIp"
        },
        {
          "kind": "Variable",
          "name": "actorTypes",
          "variableName": "actorTypes"
        },
        {
          "kind": "Variable",
          "name": "adminModeOnly",
          "variableName": "adminModeOnly"
        },
        {
          "kind": "Variable",
          "name": "includeDescendants",
          "variableName": "includeDescendants"
        },
        {
          "kind": "Variable",
          "name": "requestId",
          "variableName": "requestId"
        },
        {
          "kind": "Variable",
          "name": "resourceTypes",
          "variableName": "resourceTypes"
        },
        {
          "kind": "Variable",
          "name": "results",
          "variableName": "results"
        },
        {
          "kind": "Variable",
          "name": "targetId",
          "variableName": "targetId"
        },
        {
          "kind": "Variable",
          "name": "timeRangeEnd",
          "variableName": "timeRangeEnd"
        },
        {
          "kind": "Variable",
          "name": "timeRangeStart",
          "variableName": "timeRangeStart"
        }
      ],
      "concreteType": "AuditEventConnection",
      "kind": "LinkedField",
      "name": "__NamespaceAuditEvents_auditEvents_connection",
      "plural": false,
      "selections": [
        {
          "alias": null,
          "args": null,
          "concreteType": "AuditEventEdge",
          "kind": "LinkedField",
          "name": "edges",
          "plural": true,
          "selections": [
            {
              "alias": null,
              "args": null,
              "concreteType": "AuditEvent",
              "kind": "LinkedField",
              "name": "node",
              "plural": false,
              "selections": [
                (v1/*:: as any*/),
                {
                  "alias": null,
                  "args": null,
                  "kind": "ScalarField",
                  "name": "__typename",
                  "storageKey": null
                }
              ],
              "storageKey": null
            },
            {
              "alias": null,
              "args": null,
              "kind": "ScalarField",
              "name": "cursor",
              "storageKey": null
            }
          ],
          "storageKey": null
        },
        {
          "args": null,
          "kind": "FragmentSpread",
          "name": "AuditEventListFragment_connection"
        },
        {
          "alias": null,
          "args": null,
          "concreteType": "PageInfo",
          "kind": "LinkedField",
          "name": "pageInfo",
          "plural": false,
          "selections": [
            {
              "alias": null,
              "args": null,
              "kind": "ScalarField",
              "name": "endCursor",
              "storageKey": null
            },
            {
              "alias": null,
              "args": null,
              "kind": "ScalarField",
              "name": "hasNextPage",
              "storageKey": null
            }
          ],
          "storageKey": null
        }
      ],
      "storageKey": null
    },
    (v1/*:: as any*/)
  ],
  "type": "Namespace",
  "abstractKey": "__isNamespace"
};
})();

(node as any).hash = "1af32313208a5233f876ac39ca2620ed";

export default node;
