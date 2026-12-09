/**
 * @generated SignedSource<<507d8e5b7d268b61d95a5fb953071763>>
 * @lightSyntaxTransform
 */

/* tslint:disable */
/* eslint-disable */
// @ts-nocheck

import { ReaderFragment } from 'relay-runtime';
import { FragmentRefs } from "relay-runtime";
export type CreateRunFormFragment_workspace$data = {
  readonly fullPath: string;
  readonly id: string;
  readonly preventDestroyPlan: boolean;
  readonly workspaceVcsProviderLink: {
    readonly id: string;
  } | null | undefined;
  readonly " $fragmentSpreads": FragmentRefs<"AdvancedRunOptionsFragment_workspace" | "InheritedVariablesFragment_workspace" | "ModuleSourceFragment_workspace" | "VCSWorkspaceLinkSourceFragment_workspace">;
  readonly " $fragmentType": "CreateRunFormFragment_workspace";
};
export type CreateRunFormFragment_workspace$key = {
  readonly " $data"?: CreateRunFormFragment_workspace$data;
  readonly " $fragmentSpreads": FragmentRefs<"CreateRunFormFragment_workspace">;
};

const node: ReaderFragment = (function(){
var v0 = {
  "alias": null,
  "args": null,
  "kind": "ScalarField",
  "name": "id",
  "storageKey": null
};
return {
  "argumentDefinitions": [],
  "kind": "Fragment",
  "metadata": null,
  "name": "CreateRunFormFragment_workspace",
  "selections": [
    (v0/*:: as any*/),
    {
      "alias": null,
      "args": null,
      "kind": "ScalarField",
      "name": "fullPath",
      "storageKey": null
    },
    {
      "alias": null,
      "args": null,
      "kind": "ScalarField",
      "name": "preventDestroyPlan",
      "storageKey": null
    },
    {
      "alias": null,
      "args": null,
      "concreteType": "WorkspaceVCSProviderLink",
      "kind": "LinkedField",
      "name": "workspaceVcsProviderLink",
      "plural": false,
      "selections": [
        (v0/*:: as any*/)
      ],
      "storageKey": null
    },
    {
      "args": null,
      "kind": "FragmentSpread",
      "name": "ModuleSourceFragment_workspace"
    },
    {
      "args": null,
      "kind": "FragmentSpread",
      "name": "VCSWorkspaceLinkSourceFragment_workspace"
    },
    {
      "args": null,
      "kind": "FragmentSpread",
      "name": "InheritedVariablesFragment_workspace"
    },
    {
      "args": null,
      "kind": "FragmentSpread",
      "name": "AdvancedRunOptionsFragment_workspace"
    }
  ],
  "type": "Workspace",
  "abstractKey": null
};
})();

(node as any).hash = "1f6c544339636450f3d372271c4a9bd9";

export default node;
