/**
 * @generated SignedSource<<a4b005cbd9e4e46c345204373826ccc9>>
 * @lightSyntaxTransform
 */

/* tslint:disable */
/* eslint-disable */
// @ts-nocheck

import { ConcreteRequest } from 'relay-runtime';
export type AdminAreaConfigurationSettingsQuery$variables = Record<PropertyKey, never>;
export type AdminAreaConfigurationSettingsQuery$data = {
  readonly config: {
    readonly adminLogTailStorePluginData: ReadonlyArray<{
      readonly key: string;
      readonly value: string;
    }>;
    readonly adminLogTailStorePluginType: string;
    readonly adminUserEmail: string;
    readonly aiEnabled: boolean;
    readonly asyncTaskTimeout: number;
    readonly cliLoginOIDCClientID: string | null | undefined;
    readonly corsAllowedOrigins: string;
    readonly dbAutoMigrateEnabled: boolean;
    readonly dbHost: string;
    readonly dbMaxConnections: number;
    readonly dbName: string;
    readonly dbPort: number;
    readonly dbSslMode: string;
    readonly disableSensitiveVariableFeature: boolean;
    readonly emailClientPluginData: ReadonlyArray<{
      readonly key: string;
      readonly value: string;
    }>;
    readonly emailClientPluginType: string;
    readonly emailEphemeralRetentionDays: number;
    readonly emailFooter: string | null | undefined;
    readonly federatedRegistryTrustPolicies: ReadonlyArray<{
      readonly audience: string | null | undefined;
      readonly groupGlobPatterns: ReadonlyArray<string>;
      readonly issuerUrl: string;
      readonly subject: string | null | undefined;
    }>;
    readonly internalRunners: ReadonlyArray<{
      readonly jobDispatcherData: ReadonlyArray<{
        readonly key: string;
        readonly value: string;
      }>;
      readonly jobDispatcherType: string;
      readonly name: string;
    }>;
    readonly jwtIssuerUrl: string;
    readonly jwtSigningKeyDecommissionPeriodDays: number;
    readonly jwtSigningKeyRotationPeriodDays: number;
    readonly mcpServerConfig: {
      readonly enabledTools: ReadonlyArray<string>;
      readonly enabledToolsets: ReadonlyArray<string>;
      readonly readOnly: boolean;
    };
    readonly moduleRegistryMaxUploadSize: number;
    readonly oauthProviders: ReadonlyArray<{
      readonly allowAdminBootstrap: boolean;
      readonly clientId: string;
      readonly emailLinking: boolean;
      readonly externalIdClaim: string;
      readonly issuerUrl: string;
      readonly scope: string;
      readonly usernameClaim: string;
    }>;
    readonly objectStorePluginData: ReadonlyArray<{
      readonly key: string;
      readonly value: string;
    }>;
    readonly objectStorePluginType: string;
    readonly oidcInternalIdentityProviderClientID: string;
    readonly otelTraceCollectorHost: string | null | undefined;
    readonly otelTraceCollectorPort: number;
    readonly otelTraceEnabled: boolean;
    readonly otelTraceType: string | null | undefined;
    readonly rateLimitStorePluginData: ReadonlyArray<{
      readonly key: string;
      readonly value: string;
    }>;
    readonly rateLimitStorePluginType: string;
    readonly rateLimits: {
      readonly failedLoginCredentials: {
        readonly capacity: number;
        readonly refillRate: number;
      };
      readonly failedLoginIp: {
        readonly capacity: number;
        readonly refillRate: number;
      };
      readonly failedLoginOidc: {
        readonly capacity: number;
        readonly refillRate: number;
      };
      readonly graphql: {
        readonly capacity: number;
        readonly refillRate: number;
      };
      readonly http: {
        readonly capacity: number;
        readonly refillRate: number;
      };
    };
    readonly secretManagerPluginData: ReadonlyArray<{
      readonly key: string;
      readonly value: string;
    }>;
    readonly secretManagerPluginType: string;
    readonly sensitiveFields: ReadonlyArray<string>;
    readonly serverPort: string;
    readonly serviceAccountClientSecretMaxExpirationDays: number;
    readonly serviceDiscoveryHost: string;
    readonly signingKeyProviderPluginData: ReadonlyArray<{
      readonly key: string;
      readonly value: string;
    }>;
    readonly signingKeyProviderPluginType: string;
    readonly terraformCliVersionConstraint: string;
    readonly tharsisApiUrl: string;
    readonly tharsisSupportUrl: string;
    readonly tharsisUiUrl: string;
    readonly tlsCertFile: string;
    readonly tlsEnabled: boolean;
    readonly tlsKeyFile: string;
    readonly userCredentialLoginEnabled: boolean;
    readonly userSessionAccessTokenExpirationMinutes: number;
    readonly userSessionMaxSessionsPerUser: number;
    readonly userSessionRefreshTokenExpirationMinutes: number;
    readonly vcsRepositorySizeLimit: number;
    readonly workspaceAssessmentIntervalHours: number;
    readonly workspaceAssessmentRunLimit: number;
  };
};
export type AdminAreaConfigurationSettingsQuery = {
  response: AdminAreaConfigurationSettingsQuery$data;
  variables: AdminAreaConfigurationSettingsQuery$variables;
};

const node: ConcreteRequest = (function(){
var v0 = {
  "alias": null,
  "args": null,
  "kind": "ScalarField",
  "name": "issuerUrl",
  "storageKey": null
},
v1 = [
  {
    "alias": null,
    "args": null,
    "kind": "ScalarField",
    "name": "capacity",
    "storageKey": null
  },
  {
    "alias": null,
    "args": null,
    "kind": "ScalarField",
    "name": "refillRate",
    "storageKey": null
  }
],
v2 = [
  {
    "alias": null,
    "args": null,
    "kind": "ScalarField",
    "name": "key",
    "storageKey": null
  },
  {
    "alias": null,
    "args": null,
    "kind": "ScalarField",
    "name": "value",
    "storageKey": null
  }
],
v3 = [
  {
    "alias": null,
    "args": null,
    "concreteType": "Config",
    "kind": "LinkedField",
    "name": "config",
    "plural": false,
    "selections": [
      {
        "alias": null,
        "args": null,
        "kind": "ScalarField",
        "name": "serverPort",
        "storageKey": null
      },
      {
        "alias": null,
        "args": null,
        "kind": "ScalarField",
        "name": "tharsisApiUrl",
        "storageKey": null
      },
      {
        "alias": null,
        "args": null,
        "kind": "ScalarField",
        "name": "tharsisUiUrl",
        "storageKey": null
      },
      {
        "alias": null,
        "args": null,
        "kind": "ScalarField",
        "name": "tharsisSupportUrl",
        "storageKey": null
      },
      {
        "alias": null,
        "args": null,
        "kind": "ScalarField",
        "name": "serviceDiscoveryHost",
        "storageKey": null
      },
      {
        "alias": null,
        "args": null,
        "kind": "ScalarField",
        "name": "corsAllowedOrigins",
        "storageKey": null
      },
      {
        "alias": null,
        "args": null,
        "kind": "ScalarField",
        "name": "tlsEnabled",
        "storageKey": null
      },
      {
        "alias": null,
        "args": null,
        "kind": "ScalarField",
        "name": "jwtIssuerUrl",
        "storageKey": null
      },
      {
        "alias": null,
        "args": null,
        "kind": "ScalarField",
        "name": "oidcInternalIdentityProviderClientID",
        "storageKey": null
      },
      {
        "alias": null,
        "args": null,
        "kind": "ScalarField",
        "name": "cliLoginOIDCClientID",
        "storageKey": null
      },
      {
        "alias": null,
        "args": null,
        "concreteType": "IdpConfig",
        "kind": "LinkedField",
        "name": "oauthProviders",
        "plural": true,
        "selections": [
          (v0/*:: as any*/),
          {
            "alias": null,
            "args": null,
            "kind": "ScalarField",
            "name": "clientId",
            "storageKey": null
          },
          {
            "alias": null,
            "args": null,
            "kind": "ScalarField",
            "name": "usernameClaim",
            "storageKey": null
          },
          {
            "alias": null,
            "args": null,
            "kind": "ScalarField",
            "name": "scope",
            "storageKey": null
          },
          {
            "alias": null,
            "args": null,
            "kind": "ScalarField",
            "name": "externalIdClaim",
            "storageKey": null
          },
          {
            "alias": null,
            "args": null,
            "kind": "ScalarField",
            "name": "emailLinking",
            "storageKey": null
          },
          {
            "alias": null,
            "args": null,
            "kind": "ScalarField",
            "name": "allowAdminBootstrap",
            "storageKey": null
          }
        ],
        "storageKey": null
      },
      {
        "alias": null,
        "args": null,
        "kind": "ScalarField",
        "name": "userSessionAccessTokenExpirationMinutes",
        "storageKey": null
      },
      {
        "alias": null,
        "args": null,
        "kind": "ScalarField",
        "name": "userSessionRefreshTokenExpirationMinutes",
        "storageKey": null
      },
      {
        "alias": null,
        "args": null,
        "kind": "ScalarField",
        "name": "userSessionMaxSessionsPerUser",
        "storageKey": null
      },
      {
        "alias": null,
        "args": null,
        "concreteType": "RateLimitsConfig",
        "kind": "LinkedField",
        "name": "rateLimits",
        "plural": false,
        "selections": [
          {
            "alias": null,
            "args": null,
            "concreteType": "RateLimitConfig",
            "kind": "LinkedField",
            "name": "http",
            "plural": false,
            "selections": (v1/*:: as any*/),
            "storageKey": null
          },
          {
            "alias": null,
            "args": null,
            "concreteType": "RateLimitConfig",
            "kind": "LinkedField",
            "name": "graphql",
            "plural": false,
            "selections": (v1/*:: as any*/),
            "storageKey": null
          },
          {
            "alias": null,
            "args": null,
            "concreteType": "RateLimitConfig",
            "kind": "LinkedField",
            "name": "failedLoginCredentials",
            "plural": false,
            "selections": (v1/*:: as any*/),
            "storageKey": null
          },
          {
            "alias": null,
            "args": null,
            "concreteType": "RateLimitConfig",
            "kind": "LinkedField",
            "name": "failedLoginOidc",
            "plural": false,
            "selections": (v1/*:: as any*/),
            "storageKey": null
          },
          {
            "alias": null,
            "args": null,
            "concreteType": "RateLimitConfig",
            "kind": "LinkedField",
            "name": "failedLoginIp",
            "plural": false,
            "selections": (v1/*:: as any*/),
            "storageKey": null
          }
        ],
        "storageKey": null
      },
      {
        "alias": null,
        "args": null,
        "kind": "ScalarField",
        "name": "moduleRegistryMaxUploadSize",
        "storageKey": null
      },
      {
        "alias": null,
        "args": null,
        "kind": "ScalarField",
        "name": "asyncTaskTimeout",
        "storageKey": null
      },
      {
        "alias": null,
        "args": null,
        "kind": "ScalarField",
        "name": "vcsRepositorySizeLimit",
        "storageKey": null
      },
      {
        "alias": null,
        "args": null,
        "kind": "ScalarField",
        "name": "serviceAccountClientSecretMaxExpirationDays",
        "storageKey": null
      },
      {
        "alias": null,
        "args": null,
        "kind": "ScalarField",
        "name": "terraformCliVersionConstraint",
        "storageKey": null
      },
      {
        "alias": null,
        "args": null,
        "kind": "ScalarField",
        "name": "workspaceAssessmentIntervalHours",
        "storageKey": null
      },
      {
        "alias": null,
        "args": null,
        "kind": "ScalarField",
        "name": "workspaceAssessmentRunLimit",
        "storageKey": null
      },
      {
        "alias": null,
        "args": null,
        "kind": "ScalarField",
        "name": "jwtSigningKeyRotationPeriodDays",
        "storageKey": null
      },
      {
        "alias": null,
        "args": null,
        "kind": "ScalarField",
        "name": "jwtSigningKeyDecommissionPeriodDays",
        "storageKey": null
      },
      {
        "alias": null,
        "args": null,
        "kind": "ScalarField",
        "name": "aiEnabled",
        "storageKey": null
      },
      {
        "alias": null,
        "args": null,
        "kind": "ScalarField",
        "name": "disableSensitiveVariableFeature",
        "storageKey": null
      },
      {
        "alias": null,
        "args": null,
        "kind": "ScalarField",
        "name": "emailFooter",
        "storageKey": null
      },
      {
        "alias": null,
        "args": null,
        "kind": "ScalarField",
        "name": "emailEphemeralRetentionDays",
        "storageKey": null
      },
      {
        "alias": null,
        "args": null,
        "kind": "ScalarField",
        "name": "objectStorePluginType",
        "storageKey": null
      },
      {
        "alias": null,
        "args": null,
        "kind": "ScalarField",
        "name": "rateLimitStorePluginType",
        "storageKey": null
      },
      {
        "alias": null,
        "args": null,
        "kind": "ScalarField",
        "name": "signingKeyProviderPluginType",
        "storageKey": null
      },
      {
        "alias": null,
        "args": null,
        "kind": "ScalarField",
        "name": "secretManagerPluginType",
        "storageKey": null
      },
      {
        "alias": null,
        "args": null,
        "kind": "ScalarField",
        "name": "emailClientPluginType",
        "storageKey": null
      },
      {
        "alias": null,
        "args": null,
        "kind": "ScalarField",
        "name": "adminLogTailStorePluginType",
        "storageKey": null
      },
      {
        "alias": null,
        "args": null,
        "concreteType": "KeyValueEntry",
        "kind": "LinkedField",
        "name": "objectStorePluginData",
        "plural": true,
        "selections": (v2/*:: as any*/),
        "storageKey": null
      },
      {
        "alias": null,
        "args": null,
        "concreteType": "KeyValueEntry",
        "kind": "LinkedField",
        "name": "rateLimitStorePluginData",
        "plural": true,
        "selections": (v2/*:: as any*/),
        "storageKey": null
      },
      {
        "alias": null,
        "args": null,
        "concreteType": "KeyValueEntry",
        "kind": "LinkedField",
        "name": "signingKeyProviderPluginData",
        "plural": true,
        "selections": (v2/*:: as any*/),
        "storageKey": null
      },
      {
        "alias": null,
        "args": null,
        "concreteType": "KeyValueEntry",
        "kind": "LinkedField",
        "name": "secretManagerPluginData",
        "plural": true,
        "selections": (v2/*:: as any*/),
        "storageKey": null
      },
      {
        "alias": null,
        "args": null,
        "concreteType": "KeyValueEntry",
        "kind": "LinkedField",
        "name": "emailClientPluginData",
        "plural": true,
        "selections": (v2/*:: as any*/),
        "storageKey": null
      },
      {
        "alias": null,
        "args": null,
        "concreteType": "KeyValueEntry",
        "kind": "LinkedField",
        "name": "adminLogTailStorePluginData",
        "plural": true,
        "selections": (v2/*:: as any*/),
        "storageKey": null
      },
      {
        "alias": null,
        "args": null,
        "kind": "ScalarField",
        "name": "dbHost",
        "storageKey": null
      },
      {
        "alias": null,
        "args": null,
        "kind": "ScalarField",
        "name": "dbName",
        "storageKey": null
      },
      {
        "alias": null,
        "args": null,
        "kind": "ScalarField",
        "name": "dbSslMode",
        "storageKey": null
      },
      {
        "alias": null,
        "args": null,
        "kind": "ScalarField",
        "name": "dbPort",
        "storageKey": null
      },
      {
        "alias": null,
        "args": null,
        "kind": "ScalarField",
        "name": "dbMaxConnections",
        "storageKey": null
      },
      {
        "alias": null,
        "args": null,
        "kind": "ScalarField",
        "name": "dbAutoMigrateEnabled",
        "storageKey": null
      },
      {
        "alias": null,
        "args": null,
        "kind": "ScalarField",
        "name": "tlsCertFile",
        "storageKey": null
      },
      {
        "alias": null,
        "args": null,
        "kind": "ScalarField",
        "name": "tlsKeyFile",
        "storageKey": null
      },
      {
        "alias": null,
        "args": null,
        "kind": "ScalarField",
        "name": "adminUserEmail",
        "storageKey": null
      },
      {
        "alias": null,
        "args": null,
        "kind": "ScalarField",
        "name": "userCredentialLoginEnabled",
        "storageKey": null
      },
      {
        "alias": null,
        "args": null,
        "kind": "ScalarField",
        "name": "otelTraceEnabled",
        "storageKey": null
      },
      {
        "alias": null,
        "args": null,
        "kind": "ScalarField",
        "name": "otelTraceType",
        "storageKey": null
      },
      {
        "alias": null,
        "args": null,
        "kind": "ScalarField",
        "name": "otelTraceCollectorHost",
        "storageKey": null
      },
      {
        "alias": null,
        "args": null,
        "kind": "ScalarField",
        "name": "otelTraceCollectorPort",
        "storageKey": null
      },
      {
        "alias": null,
        "args": null,
        "concreteType": "FederatedRegistryTrustPolicy",
        "kind": "LinkedField",
        "name": "federatedRegistryTrustPolicies",
        "plural": true,
        "selections": [
          (v0/*:: as any*/),
          {
            "alias": null,
            "args": null,
            "kind": "ScalarField",
            "name": "subject",
            "storageKey": null
          },
          {
            "alias": null,
            "args": null,
            "kind": "ScalarField",
            "name": "audience",
            "storageKey": null
          },
          {
            "alias": null,
            "args": null,
            "kind": "ScalarField",
            "name": "groupGlobPatterns",
            "storageKey": null
          }
        ],
        "storageKey": null
      },
      {
        "alias": null,
        "args": null,
        "concreteType": "RunnerConfig",
        "kind": "LinkedField",
        "name": "internalRunners",
        "plural": true,
        "selections": [
          {
            "alias": null,
            "args": null,
            "kind": "ScalarField",
            "name": "name",
            "storageKey": null
          },
          {
            "alias": null,
            "args": null,
            "kind": "ScalarField",
            "name": "jobDispatcherType",
            "storageKey": null
          },
          {
            "alias": null,
            "args": null,
            "concreteType": "KeyValueEntry",
            "kind": "LinkedField",
            "name": "jobDispatcherData",
            "plural": true,
            "selections": (v2/*:: as any*/),
            "storageKey": null
          }
        ],
        "storageKey": null
      },
      {
        "alias": null,
        "args": null,
        "concreteType": "MCPServerConfig",
        "kind": "LinkedField",
        "name": "mcpServerConfig",
        "plural": false,
        "selections": [
          {
            "alias": null,
            "args": null,
            "kind": "ScalarField",
            "name": "enabledToolsets",
            "storageKey": null
          },
          {
            "alias": null,
            "args": null,
            "kind": "ScalarField",
            "name": "enabledTools",
            "storageKey": null
          },
          {
            "alias": null,
            "args": null,
            "kind": "ScalarField",
            "name": "readOnly",
            "storageKey": null
          }
        ],
        "storageKey": null
      },
      {
        "alias": null,
        "args": null,
        "kind": "ScalarField",
        "name": "sensitiveFields",
        "storageKey": null
      }
    ],
    "storageKey": null
  }
];
return {
  "fragment": {
    "argumentDefinitions": [],
    "kind": "Fragment",
    "metadata": null,
    "name": "AdminAreaConfigurationSettingsQuery",
    "selections": (v3/*:: as any*/),
    "type": "Query",
    "abstractKey": null
  },
  "kind": "Request",
  "operation": {
    "argumentDefinitions": [],
    "kind": "Operation",
    "name": "AdminAreaConfigurationSettingsQuery",
    "selections": (v3/*:: as any*/)
  },
  "params": {
    "cacheID": "ee36dbd474c31dfe70eba9ea38626099",
    "id": null,
    "metadata": {},
    "name": "AdminAreaConfigurationSettingsQuery",
    "operationKind": "query",
    "text": "query AdminAreaConfigurationSettingsQuery {\n  config {\n    serverPort\n    tharsisApiUrl\n    tharsisUiUrl\n    tharsisSupportUrl\n    serviceDiscoveryHost\n    corsAllowedOrigins\n    tlsEnabled\n    jwtIssuerUrl\n    oidcInternalIdentityProviderClientID\n    cliLoginOIDCClientID\n    oauthProviders {\n      issuerUrl\n      clientId\n      usernameClaim\n      scope\n      externalIdClaim\n      emailLinking\n      allowAdminBootstrap\n    }\n    userSessionAccessTokenExpirationMinutes\n    userSessionRefreshTokenExpirationMinutes\n    userSessionMaxSessionsPerUser\n    rateLimits {\n      http {\n        capacity\n        refillRate\n      }\n      graphql {\n        capacity\n        refillRate\n      }\n      failedLoginCredentials {\n        capacity\n        refillRate\n      }\n      failedLoginOidc {\n        capacity\n        refillRate\n      }\n      failedLoginIp {\n        capacity\n        refillRate\n      }\n    }\n    moduleRegistryMaxUploadSize\n    asyncTaskTimeout\n    vcsRepositorySizeLimit\n    serviceAccountClientSecretMaxExpirationDays\n    terraformCliVersionConstraint\n    workspaceAssessmentIntervalHours\n    workspaceAssessmentRunLimit\n    jwtSigningKeyRotationPeriodDays\n    jwtSigningKeyDecommissionPeriodDays\n    aiEnabled\n    disableSensitiveVariableFeature\n    emailFooter\n    emailEphemeralRetentionDays\n    objectStorePluginType\n    rateLimitStorePluginType\n    signingKeyProviderPluginType\n    secretManagerPluginType\n    emailClientPluginType\n    adminLogTailStorePluginType\n    objectStorePluginData {\n      key\n      value\n    }\n    rateLimitStorePluginData {\n      key\n      value\n    }\n    signingKeyProviderPluginData {\n      key\n      value\n    }\n    secretManagerPluginData {\n      key\n      value\n    }\n    emailClientPluginData {\n      key\n      value\n    }\n    adminLogTailStorePluginData {\n      key\n      value\n    }\n    dbHost\n    dbName\n    dbSslMode\n    dbPort\n    dbMaxConnections\n    dbAutoMigrateEnabled\n    tlsCertFile\n    tlsKeyFile\n    adminUserEmail\n    userCredentialLoginEnabled\n    otelTraceEnabled\n    otelTraceType\n    otelTraceCollectorHost\n    otelTraceCollectorPort\n    federatedRegistryTrustPolicies {\n      issuerUrl\n      subject\n      audience\n      groupGlobPatterns\n    }\n    internalRunners {\n      name\n      jobDispatcherType\n      jobDispatcherData {\n        key\n        value\n      }\n    }\n    mcpServerConfig {\n      enabledToolsets\n      enabledTools\n      readOnly\n    }\n    sensitiveFields\n  }\n}\n"
  }
};
})();

(node as any).hash = "44684198f3e52b2da5124383abe26ef4";

export default node;
