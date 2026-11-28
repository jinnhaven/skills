# jinn public deployment API

<!-- Generated from packages/api-schema/openapi.yaml; sha256: 59fb9e037d6c6a24995a34a0eccbdc893a95eb9f54ffd5e4b4ded4a4e6b8fdd8 -->

Regenerate with `bun run packages/api-schema/src/public-reference.ts`. Do not edit by hand.

Base URL: `https://a.jinn.sh`. Send JSON bodies with `Content-Type: application/json` and authenticated requests with `Authorization: Bearer <accessToken>`. Agent authorize is a browser navigation using its session cookie; see its contract. Logs return plain text.

The operation contracts below retain OpenAPI parameter, body, response and security semantics. Local `$ref` targets are included in Referenced contracts; only dependencies of the allowlisted operations are included.

## GET /api/auth/v1/agent/authorize

```json
{
  "summary": "Authorize a loopback agent helper from a signed-in browser",
  "description": "Browser navigation uses the existing login/Google and refresh flow. A valid j_access session cookie is required; machine credentials cannot mint sessions. Codes expire after 120 seconds.",
  "security": [
    {
      "bearerAuth": []
    }
  ],
  "parameters": [
    {
      "name": "redirect_uri",
      "in": "query",
      "required": true,
      "schema": {
        "type": "string",
        "maxLength": 2048
      },
      "description": "HTTP callback with literal localhost or 127.0.0.1, any port, a path, no query or fragment."
    },
    {
      "name": "state",
      "in": "query",
      "required": true,
      "schema": {
        "type": "string",
        "pattern": "^[A-Za-z0-9._~-]{16,256}$"
      }
    },
    {
      "name": "code_challenge",
      "in": "query",
      "required": true,
      "schema": {
        "type": "string",
        "pattern": "^[A-Za-z0-9_-]{43}$"
      }
    },
    {
      "name": "code_challenge_method",
      "in": "query",
      "required": true,
      "schema": {
        "type": "string",
        "enum": [
          "S256"
        ]
      }
    }
  ],
  "responses": {
    "302": {
      "description": "Gateway redirects an unsigned browser navigation to session refresh and login, preserving this URL as next_url."
    },
    "303": {
      "description": "Loopback callback with code and the unchanged state; Cache-Control no-store and Referrer-Policy no-referrer.",
      "headers": {
        "Location": {
          "required": true,
          "schema": {
            "type": "string"
          }
        }
      }
    },
    "400": {
      "$ref": "#/components/responses/BadRequest"
    },
    "401": {
      "$ref": "#/components/responses/Unauthorized"
    }
  }
}
```

## POST /api/auth/v1/agent/token

```json
{
  "summary": "Exchange an authorization code and PKCE verifier for a user session",
  "requestBody": {
    "required": true,
    "content": {
      "application/json": {
        "schema": {
          "$ref": "#/components/schemas/AgentTokenBody"
        }
      }
    }
  },
  "responses": {
    "200": {
      "description": "Existing session tokens in a new refresh family; Cache-Control no-store. No browser cookies are set.",
      "content": {
        "application/json": {
          "schema": {
            "allOf": [
              {
                "$ref": "#/components/schemas/TokenPair"
              },
              {
                "type": "object",
                "required": [
                  "expiresIn"
                ],
                "properties": {
                  "expiresIn": {
                    "type": "integer",
                    "description": "Access token lifetime in seconds.",
                    "const": 86400
                  }
                }
              }
            ]
          }
        }
      }
    },
    "400": {
      "$ref": "#/components/responses/BadRequest"
    }
  }
}
```

## POST /api/auth/v1/token/refresh

```json
{
  "summary": "Exchange a refresh token for a new token pair",
  "requestBody": {
    "required": true,
    "content": {
      "application/json": {
        "schema": {
          "$ref": "#/components/schemas/TokenRefreshBody"
        }
      }
    }
  },
  "responses": {
    "200": {
      "description": "New token pair issued",
      "content": {
        "application/json": {
          "schema": {
            "$ref": "#/components/schemas/TokenPair"
          }
        }
      }
    },
    "400": {
      "$ref": "#/components/responses/BadRequest"
    },
    "401": {
      "$ref": "#/components/responses/Unauthorized"
    }
  }
}
```

## GET /api/auth/v1/me

```json
{
  "summary": "Return identity for the current access token",
  "security": [
    {
      "bearerAuth": []
    }
  ],
  "responses": {
    "200": {
      "description": "Current user identity",
      "content": {
        "application/json": {
          "schema": {
            "type": "object",
            "required": [
              "userId",
              "email",
              "orgs"
            ],
            "properties": {
              "userId": {
                "type": "string"
              },
              "email": {
                "type": "string",
                "format": "email"
              },
              "verifiedHuman": {
                "type": "boolean",
                "description": "Current verified email/Google identity; does not establish credential type"
              },
              "orgs": {
                "type": "array",
                "items": {
                  "type": "object",
                  "required": [
                    "id",
                    "role"
                  ],
                  "properties": {
                    "id": {
                      "type": "string"
                    },
                    "role": {
                      "type": "string"
                    }
                  }
                }
              }
            }
          }
        }
      }
    },
    "401": {
      "$ref": "#/components/responses/Unauthorized"
    }
  }
}
```

## GET /api/deploy/v1/integrations/github/accounts

```json
{
  "summary": "List the signed-in user's linked GitHub account and visible installations",
  "security": [
    {
      "bearerAuth": []
    }
  ],
  "responses": {
    "200": {
      "description": "Linked account; installations removed from GitHub are omitted",
      "content": {
        "application/json": {
          "schema": {
            "$ref": "#/components/schemas/GithubAccounts"
          }
        }
      }
    },
    "401": {
      "$ref": "#/components/responses/Unauthorized"
    }
  }
}
```

## GET /api/deploy/v1/integrations/github/repositories

```json
{
  "summary": "List an org's connected repositories and repositories available to the caller",
  "description": "connected[].lastReport is null before the first completed push report. Match its commit to the intended push; started deploy steps still need polling by run ID.",
  "security": [
    {
      "bearerAuth": []
    }
  ],
  "parameters": [
    {
      "name": "orgId",
      "in": "query",
      "required": true,
      "schema": {
        "type": "string",
        "minLength": 1
      }
    }
  ],
  "responses": {
    "200": {
      "description": "Connections with latest push reports, and available repositories",
      "content": {
        "application/json": {
          "schema": {
            "$ref": "#/components/schemas/OrgRepositories"
          }
        }
      }
    },
    "400": {
      "$ref": "#/components/responses/BadRequest"
    },
    "403": {
      "$ref": "#/components/responses/Forbidden"
    }
  }
}
```

## PUT /api/deploy/v1/repo-connections

```json
{
  "summary": "Connect a GitHub repository to an org and production branch",
  "description": "The signed-in user's linked GitHub account must see the jinn GitHub App installation. Connecting does not create a service or trigger a build.",
  "security": [
    {
      "bearerAuth": []
    }
  ],
  "requestBody": {
    "required": true,
    "content": {
      "application/json": {
        "schema": {
          "$ref": "#/components/schemas/RepoConnection"
        }
      }
    }
  },
  "responses": {
    "200": {
      "description": "Connected repository",
      "content": {
        "application/json": {
          "schema": {
            "$ref": "#/components/schemas/RepoConnection"
          }
        }
      }
    },
    "400": {
      "$ref": "#/components/responses/BadRequest"
    },
    "403": {
      "$ref": "#/components/responses/Forbidden"
    },
    "409": {
      "description": "Repository is connected to another org"
    }
  }
}
```

## POST /api/deploy/v1/service

```json
{
  "summary": "Create a service with the dashboard operation",
  "description": "Poll the returned write ID before creating a route or relying on the service.",
  "security": [
    {
      "bearerAuth": []
    }
  ],
  "requestBody": {
    "required": true,
    "content": {
      "application/json": {
        "schema": {
          "$ref": "#/components/schemas/DeployServiceBody"
        }
      }
    }
  },
  "responses": {
    "200": {
      "description": "Config write staged; poll config-writes/{writeId} until success or failed",
      "content": {
        "application/json": {
          "schema": {
            "$ref": "#/components/schemas/ConfigWriteAccepted"
          }
        }
      }
    },
    "400": {
      "$ref": "#/components/responses/BadRequest"
    },
    "403": {
      "description": "Caller cannot act on this org or use platform-only settings"
    },
    "409": {
      "description": "Service name already exists in this org"
    }
  }
}
```

## GET /api/deploy/v1/services

```json
{
  "summary": "List safe services settings for an org",
  "security": [
    {
      "bearerAuth": []
    }
  ],
  "parameters": [
    {
      "name": "orgId",
      "in": "query",
      "required": true,
      "schema": {
        "type": "string",
        "minLength": 1
      }
    }
  ],
  "responses": {
    "200": {
      "description": "Org-scoped settings; secrets and internal configuration are omitted",
      "content": {
        "application/json": {
          "schema": {
            "type": "object",
            "required": [
              "services"
            ],
            "properties": {
              "services": {
                "type": "array",
                "items": {
                  "$ref": "#/components/schemas/PublicService"
                }
              }
            }
          }
        }
      }
    },
    "400": {
      "$ref": "#/components/responses/BadRequest"
    },
    "403": {
      "description": "Caller cannot act on this org"
    }
  }
}
```

## POST /api/deploy/v1/route

```json
{
  "summary": "Create a hostname route without moving an existing claim",
  "description": "Poll the returned write ID for completion. Existing hostnames return 409, including another service in the same org. Custom-domain DNS and Cloudflare Origin Certificates remain manual; -preview.jinn.sh needs neither.",
  "security": [
    {
      "bearerAuth": []
    }
  ],
  "requestBody": {
    "required": true,
    "content": {
      "application/json": {
        "schema": {
          "$ref": "#/components/schemas/DeployRouteBody"
        }
      }
    }
  },
  "responses": {
    "200": {
      "description": "Config write staged; poll config-writes/{writeId} until success or failed",
      "content": {
        "application/json": {
          "schema": {
            "$ref": "#/components/schemas/ConfigWriteAccepted"
          }
        }
      }
    },
    "400": {
      "$ref": "#/components/responses/BadRequest"
    },
    "403": {
      "description": "Caller cannot act on this org or use platform-only settings"
    },
    "409": {
      "description": "Hostname is already routed; no existing route was moved"
    }
  }
}
```

## GET /api/deploy/v1/routes

```json
{
  "summary": "List safe routes settings for an org",
  "security": [
    {
      "bearerAuth": []
    }
  ],
  "parameters": [
    {
      "name": "orgId",
      "in": "query",
      "required": true,
      "schema": {
        "type": "string",
        "minLength": 1
      }
    }
  ],
  "responses": {
    "200": {
      "description": "Org-scoped settings; secrets and internal configuration are omitted",
      "content": {
        "application/json": {
          "schema": {
            "type": "object",
            "required": [
              "routes"
            ],
            "properties": {
              "routes": {
                "type": "array",
                "items": {
                  "$ref": "#/components/schemas/PublicRoute"
                }
              }
            }
          }
        }
      }
    },
    "400": {
      "$ref": "#/components/responses/BadRequest"
    },
    "403": {
      "description": "Caller cannot act on this org"
    }
  }
}
```

## GET /api/deploy/v1/config-writes/{writeId}

```json
{
  "summary": "Get the status of a staged config write",
  "description": "Service and route creation are asynchronous: they stage a config write and return its ID. Poll this until `status` is `success` or `failed` before relying on the change.",
  "security": [
    {
      "bearerAuth": []
    }
  ],
  "parameters": [
    {
      "name": "writeId",
      "in": "path",
      "required": true,
      "schema": {
        "type": "string",
        "pattern": "^[0-9a-f]{7}$"
      }
    }
  ],
  "responses": {
    "200": {
      "description": "Config write status"
    }
  }
}
```

## POST /api/deploy/v1/deploy

```json
{
  "summary": "Start a service deployment job",
  "security": [
    {
      "bearerAuth": []
    }
  ],
  "requestBody": {
    "required": true,
    "content": {
      "application/json": {
        "schema": {
          "$ref": "#/components/schemas/DeployServiceRunBody"
        }
      }
    }
  },
  "responses": {
    "201": {
      "description": "Deployment job started",
      "content": {
        "application/json": {
          "schema": {
            "$ref": "#/components/schemas/PublicJobRunResponse"
          }
        }
      }
    }
  }
}
```

## GET /api/jobs/v1/job-runs/by-run-id/{runId}

```json
{
  "summary": "Get job run status by public run ID",
  "security": [
    {
      "bearerAuth": []
    }
  ],
  "parameters": [
    {
      "name": "runId",
      "in": "path",
      "required": true,
      "schema": {
        "type": "string",
        "pattern": "^[0-9a-f]{7}$"
      }
    }
  ],
  "responses": {
    "200": {
      "description": "Job run status",
      "content": {
        "application/json": {
          "schema": {
            "$ref": "#/components/schemas/PublicJobRunResponse"
          }
        }
      }
    }
  }
}
```

## GET /api/jobs/v1/job-runs/by-run-id/{runId}/logs

```json
{
  "summary": "Read the log output of a job run",
  "description": "Returns the run's combined stdout/stderr as `text/plain`. Builds and deploys are job runs, so this is how their logs are read. Responds `409` while the run has not been placed on an instance yet — retry once `status` is `running` or terminal.",
  "security": [
    {
      "bearerAuth": []
    }
  ],
  "parameters": [
    {
      "name": "runId",
      "in": "path",
      "required": true,
      "schema": {
        "type": "string",
        "pattern": "^[0-9a-f]{7}$"
      }
    }
  ],
  "responses": {
    "200": {
      "description": "Log text",
      "content": {
        "text/plain": {
          "schema": {
            "type": "string"
          }
        }
      }
    },
    "409": {
      "description": "The run has no log path yet"
    }
  }
}
```

## Referenced contracts

### #/components/responses/BadRequest

```json
{
  "description": "Invalid request body",
  "content": {
    "application/json": {
      "schema": {
        "$ref": "#/components/schemas/Error"
      }
    }
  }
}
```

### #/components/responses/Forbidden

```json
{
  "description": "Authenticated but not permitted (e.g. email not verified)",
  "content": {
    "application/json": {
      "schema": {
        "$ref": "#/components/schemas/Error"
      }
    }
  }
}
```

### #/components/responses/Unauthorized

```json
{
  "description": "Invalid or missing credentials",
  "content": {
    "application/json": {
      "schema": {
        "$ref": "#/components/schemas/Error"
      }
    }
  }
}
```

### #/components/schemas/AgentTokenBody

```json
{
  "type": "object",
  "additionalProperties": false,
  "required": [
    "code",
    "code_verifier",
    "redirect_uri",
    "state"
  ],
  "properties": {
    "code": {
      "type": "string",
      "pattern": "^[0-9a-f]{64}$"
    },
    "code_verifier": {
      "type": "string",
      "pattern": "^[A-Za-z0-9._~-]{43,128}$"
    },
    "redirect_uri": {
      "type": "string",
      "maxLength": 2048,
      "description": "Exact callback URI used at authorization; HTTP, literal localhost or 127.0.0.1, any port, a path, no query or fragment."
    },
    "state": {
      "type": "string",
      "pattern": "^[A-Za-z0-9._~-]{16,256}$"
    }
  }
}
```

### #/components/schemas/ConfigWriteAccepted

```json
{
  "type": "object",
  "required": [
    "ok",
    "write"
  ],
  "properties": {
    "ok": {
      "const": true
    },
    "write": {
      "type": "object",
      "required": [
        "id",
        "status"
      ],
      "properties": {
        "id": {
          "type": "string",
          "pattern": "^[0-9a-f]{7}$"
        },
        "status": {
          "type": "string",
          "enum": [
            "queued",
            "running",
            "success",
            "failed"
          ]
        }
      }
    }
  }
}
```

### #/components/schemas/DeployRouteBody

```json
{
  "type": "object",
  "required": [
    "orgId",
    "hostname",
    "serviceName"
  ],
  "properties": {
    "orgId": {
      "type": "string",
      "minLength": 1
    },
    "hostname": {
      "type": "string",
      "minLength": 1,
      "example": "weightloss.casadesally.com"
    },
    "serviceName": {
      "type": "string",
      "minLength": 1
    },
    "protocol": {
      "type": "string",
      "enum": [
        "http",
        "tcp"
      ]
    },
    "listenPort": {
      "type": "integer",
      "minimum": 1,
      "maximum": 65535
    }
  }
}
```

### #/components/schemas/DeployServiceBody

```json
{
  "type": "object",
  "required": [
    "orgId"
  ],
  "anyOf": [
    {
      "required": [
        "name"
      ]
    },
    {
      "required": [
        "serviceName"
      ]
    }
  ],
  "allOf": [
    {
      "if": {
        "properties": {
          "kind": {
            "const": "database"
          }
        },
        "required": [
          "kind"
        ]
      },
      "then": {
        "required": [
          "database"
        ]
      },
      "else": {
        "anyOf": [
          {
            "required": [
              "repoUri"
            ]
          },
          {
            "required": [
              "repository"
            ]
          }
        ]
      }
    }
  ],
  "properties": {
    "orgId": {
      "type": "string",
      "minLength": 1
    },
    "name": {
      "type": "string",
      "pattern": "^[a-z][a-z0-9-]{0,62}$"
    },
    "serviceName": {
      "type": "string",
      "pattern": "^[a-z][a-z0-9-]{0,62}$"
    },
    "kind": {
      "type": "string",
      "enum": [
        "app",
        "database"
      ]
    },
    "repoUri": {
      "type": "string",
      "pattern": "^(?:https://github\\.com/|git@github\\.com:)[A-Za-z0-9][A-Za-z0-9_.-]*/[A-Za-z0-9_][A-Za-z0-9_.-]*$",
      "example": "https://github.com/acme/web.git"
    },
    "repository": {
      "type": "string",
      "pattern": "^(?:https://github\\.com/|git@github\\.com:)[A-Za-z0-9][A-Za-z0-9_.-]*/[A-Za-z0-9_][A-Za-z0-9_.-]*$",
      "example": "https://github.com/acme/web.git"
    },
    "repoBranch": {
      "type": "string",
      "minLength": 1,
      "maxLength": 100,
      "pattern": "^(?!-)(?!.*(?:\\.\\.|//|@\\{|[/.]$))(?!.*(?:^|/)\\.)(?!.*\\.lock(?:/|$))[A-Za-z0-9._/-]+$",
      "default": "main"
    },
    "repoBuildCwd": {
      "type": "string",
      "minLength": 1
    },
    "tier": {
      "type": "string",
      "minLength": 1
    },
    "build": {
      "type": "object",
      "additionalProperties": true
    },
    "runtime": {
      "type": "object",
      "additionalProperties": true
    },
    "database": {
      "type": "object",
      "additionalProperties": true
    },
    "deploy": {
      "type": "string",
      "enum": [
        "auto",
        "manual"
      ],
      "default": "auto"
    },
    "instanceCount": {
      "type": "integer",
      "minimum": 1,
      "description": "Allocate this many replicas in the same config write (as in the dashboard)."
    }
  }
}
```

### #/components/schemas/DeployServiceRunBody

```json
{
  "type": "object",
  "required": [
    "orgId",
    "serviceName"
  ],
  "properties": {
    "orgId": {
      "type": "string",
      "minLength": 1
    },
    "serviceName": {
      "type": "string",
      "minLength": 1
    },
    "commitHash": {
      "type": "string",
      "minLength": 1
    },
    "parallelism": {
      "type": "integer",
      "minimum": 1
    }
  }
}
```

### #/components/schemas/Error

```json
{
  "type": "object",
  "required": [
    "error"
  ],
  "properties": {
    "error": {
      "type": "string"
    }
  }
}
```

### #/components/schemas/GithubAccounts

```json
{
  "type": "object",
  "required": [
    "login",
    "installations"
  ],
  "properties": {
    "login": {
      "type": "string"
    },
    "installations": {
      "type": "array",
      "items": {
        "type": "object",
        "required": [
          "id",
          "account",
          "accountType",
          "repositorySelection",
          "suspended",
          "htmlUrl"
        ],
        "properties": {
          "id": {
            "type": "integer"
          },
          "account": {
            "type": "string"
          },
          "accountType": {
            "type": "string",
            "enum": [
              "User",
              "Organization"
            ]
          },
          "repositorySelection": {
            "type": "string",
            "enum": [
              "all",
              "selected"
            ]
          },
          "suspended": {
            "type": "boolean"
          },
          "htmlUrl": {
            "type": "string"
          }
        }
      }
    }
  }
}
```

### #/components/schemas/OrgRepositories

```json
{
  "type": "object",
  "required": [
    "connected",
    "available"
  ],
  "properties": {
    "connected": {
      "type": "array",
      "items": {
        "allOf": [
          {
            "$ref": "#/components/schemas/RepoConnection"
          },
          {
            "type": "object",
            "required": [
              "lastReport"
            ],
            "properties": {
              "lastReport": {
                "anyOf": [
                  {
                    "$ref": "#/components/schemas/RepoReport"
                  },
                  {
                    "type": "null"
                  }
                ]
              }
            }
          }
        ]
      }
    },
    "available": {
      "type": "array",
      "items": {
        "type": "object",
        "required": [
          "repository",
          "account",
          "defaultBranch",
          "connectedElsewhere"
        ],
        "properties": {
          "repository": {
            "type": "string"
          },
          "account": {
            "type": "string"
          },
          "defaultBranch": {
            "type": "string"
          },
          "connectedElsewhere": {
            "type": "boolean"
          }
        }
      }
    }
  }
}
```

### #/components/schemas/PublicJobRun

```json
{
  "type": "object",
  "required": [
    "orgId",
    "jobName",
    "runId",
    "status",
    "triggerKind",
    "triggeredBy",
    "createdAt",
    "startedAt",
    "finishedAt",
    "exitCode",
    "errorMessage",
    "admittedAt",
    "reservedMemoryMb",
    "usage",
    "apiRunUrl",
    "apiLogsUrl",
    "apiArtifactsUrl"
  ],
  "properties": {
    "orgId": {
      "type": "string"
    },
    "jobName": {
      "type": "string"
    },
    "runId": {
      "type": "string",
      "pattern": "^[0-9a-f]{7}$"
    },
    "status": {
      "type": "string",
      "enum": [
        "queued",
        "dispatching",
        "dispatched",
        "running",
        "success",
        "failed",
        "canceled"
      ]
    },
    "triggerKind": {
      "type": "string",
      "enum": [
        "manual",
        "schedule",
        "api",
        "rerun"
      ]
    },
    "triggeredBy": {
      "type": "string"
    },
    "createdAt": {
      "type": "string",
      "format": "date-time"
    },
    "startedAt": {
      "type": [
        "string",
        "null"
      ],
      "format": "date-time"
    },
    "finishedAt": {
      "type": [
        "string",
        "null"
      ],
      "format": "date-time"
    },
    "exitCode": {
      "type": [
        "integer",
        "null"
      ]
    },
    "errorMessage": {
      "type": [
        "string",
        "null"
      ]
    },
    "admittedAt": {
      "type": [
        "string",
        "null"
      ],
      "format": "date-time"
    },
    "reservedMemoryMb": {
      "type": [
        "integer",
        "null"
      ],
      "minimum": 0
    },
    "usage": {
      "$ref": "#/components/schemas/PublicJobRunUsage"
    },
    "apiRunUrl": {
      "type": "string",
      "format": "uri"
    },
    "apiLogsUrl": {
      "type": "string",
      "format": "uri"
    },
    "apiArtifactsUrl": {
      "type": "string",
      "format": "uri"
    }
  }
}
```

### #/components/schemas/PublicJobRunResponse

```json
{
  "type": "object",
  "required": [
    "run"
  ],
  "properties": {
    "run": {
      "$ref": "#/components/schemas/PublicJobRun"
    }
  }
}
```

### #/components/schemas/PublicJobRunUsage

```json
{
  "type": [
    "object",
    "null"
  ],
  "required": [
    "sampleCount",
    "memoryMeanBytes",
    "memoryPeakBytes",
    "cpuMeanPercent",
    "cpuPeakPercent",
    "storageMeanBytes",
    "storagePeakBytes"
  ],
  "properties": {
    "sampleCount": {
      "type": "integer",
      "minimum": 0
    },
    "memoryMeanBytes": {
      "type": "integer",
      "minimum": 0
    },
    "memoryPeakBytes": {
      "type": "integer",
      "minimum": 0
    },
    "cpuMeanPercent": {
      "type": "number",
      "minimum": 0
    },
    "cpuPeakPercent": {
      "type": "number",
      "minimum": 0
    },
    "storageMeanBytes": {
      "type": "integer",
      "minimum": 0
    },
    "storagePeakBytes": {
      "type": "integer",
      "minimum": 0
    }
  }
}
```

### #/components/schemas/PublicRoute

```json
{
  "type": "object",
  "additionalProperties": false,
  "required": [
    "orgId",
    "hostname",
    "serviceName",
    "protocol"
  ],
  "properties": {
    "orgId": {
      "type": "string"
    },
    "hostname": {
      "type": "string"
    },
    "serviceName": {
      "type": "string"
    },
    "protocol": {
      "type": "string",
      "enum": [
        "http",
        "tcp"
      ]
    },
    "listenPort": {
      "type": "integer"
    }
  }
}
```

### #/components/schemas/PublicService

```json
{
  "type": "object",
  "additionalProperties": false,
  "required": [
    "orgId",
    "serviceName",
    "kind",
    "deploy"
  ],
  "properties": {
    "orgId": {
      "type": "string"
    },
    "serviceName": {
      "type": "string"
    },
    "kind": {
      "type": "string",
      "enum": [
        "app",
        "database"
      ]
    },
    "repoUri": {
      "type": "string"
    },
    "repoBranch": {
      "type": "string"
    },
    "repoBuildCwd": {
      "type": "string"
    },
    "deploy": {
      "type": "string",
      "enum": [
        "auto",
        "manual"
      ]
    },
    "tier": {
      "type": "string"
    }
  }
}
```

### #/components/schemas/RepoConnection

```json
{
  "type": "object",
  "required": [
    "repository",
    "orgId",
    "branch"
  ],
  "properties": {
    "repository": {
      "type": "string",
      "description": "GitHub owner/name, normalized to lowercase in responses. Connecting also accepts an HTTPS GitHub URL."
    },
    "orgId": {
      "type": "string",
      "minLength": 1
    },
    "branch": {
      "type": "string",
      "description": "Production branch. Whitespace is trimmed; an empty value selects main."
    }
  }
}
```

### #/components/schemas/RepoReport

```json
{
  "type": "object",
  "required": [
    "commit",
    "runId",
    "finishedAt",
    "ok",
    "services"
  ],
  "properties": {
    "commit": {
      "type": "string"
    },
    "runId": {
      "type": "string",
      "description": "The repo-trigger run, distinct from each service's build and deploy runs."
    },
    "finishedAt": {
      "type": "string",
      "format": "date-time"
    },
    "ok": {
      "type": "boolean",
      "description": "Builds succeeded and automatic deploys started; poll deploy runs for their final outcome."
    },
    "services": {
      "type": "array",
      "items": {
        "type": "object",
        "required": [
          "name",
          "build"
        ],
        "properties": {
          "name": {
            "type": "string"
          },
          "build": {
            "$ref": "#/components/schemas/RepoStep"
          },
          "deploy": {
            "$ref": "#/components/schemas/RepoStep"
          }
        }
      }
    }
  }
}
```

### #/components/schemas/RepoStep

```json
{
  "type": "object",
  "required": [
    "status"
  ],
  "properties": {
    "status": {
      "type": "string",
      "enum": [
        "success",
        "failed",
        "manual",
        "started"
      ]
    },
    "runId": {
      "type": "string"
    },
    "error": {
      "type": "string"
    }
  }
}
```

### #/components/schemas/TokenPair

```json
{
  "type": "object",
  "required": [
    "accessToken",
    "refreshToken"
  ],
  "properties": {
    "accessToken": {
      "type": "string",
      "description": "Short-lived RS256 JWT, 24h TTL"
    },
    "refreshToken": {
      "type": "string",
      "description": "Opaque refresh token, 30d TTL"
    }
  }
}
```

### #/components/schemas/TokenRefreshBody

```json
{
  "type": "object",
  "properties": {
    "refreshToken": {
      "type": "string"
    }
  }
}
```
