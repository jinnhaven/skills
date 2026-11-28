# JINN public API

Base URL: `https://a.jinn.sh`. Use the shared Bun helper in
`jinn-login/scripts/jinn.ts`; it keeps bearer tokens out of shell arguments and
refreshes the saved session. Requests and responses below are JSON unless noted.
This file is the single endpoint reference. The helper reads the operation map
below, so retain the fenced `json` map if replacing this with a generated reference.

```json
{
  "authorize": { "method": "GET", "path": "/api/auth/v1/agent/authorize" },
  "token": { "method": "POST", "path": "/api/auth/v1/agent/token" },
  "refresh": { "method": "POST", "path": "/api/auth/v1/token/refresh" },
  "me": { "method": "GET", "path": "/api/auth/v1/me" },
  "githubConnect": { "method": "GET", "path": "/api/deploy/v1/integrations/github/connect" },
  "githubAccounts": { "method": "GET", "path": "/api/deploy/v1/integrations/github/accounts" },
  "repositories": { "method": "GET", "path": "/api/deploy/v1/integrations/github/repositories" },
  "connectRepository": { "method": "PUT", "path": "/api/deploy/v1/repo-connections" },
  "createService": { "method": "POST", "path": "/api/deploy/v1/service" },
  "services": { "method": "GET", "path": "/api/deploy/v1/services" },
  "createRoute": { "method": "POST", "path": "/api/deploy/v1/route" },
  "routes": { "method": "GET", "path": "/api/deploy/v1/routes" },
  "configWrite": { "method": "GET", "path": "/api/deploy/v1/config-writes/{id}" },
  "deploy": { "method": "POST", "path": "/api/deploy/v1/deploy" },
  "jobRun": { "method": "GET", "path": "/api/jobs/v1/job-runs/by-run-id/{runId}" },
  "jobLogs": { "method": "GET", "path": "/api/jobs/v1/job-runs/by-run-id/{runId}/logs" }
}
```

## Calling operations

Resolve `JINN_HELPER` to the **installed** `jinn-login/scripts/jinn.ts`, not a
path in the customer's repository. Examples (substitute actual IDs):

```sh
bun "$JINN_HELPER" request me
bun "$JINN_HELPER" request repositories '{"orgId":"ORG"}'
printf '%s' '{"orgId":"ORG","repository":"owner/repo","branch":"main"}' | bun "$JINN_HELPER" request connectRepository '{}' -
bun "$JINN_HELPER" request configWrite '{"id":"WRITE_ID"}'
bun "$JINN_HELPER" request jobLogs '{"runId":"RUN_ID"}'
```

`request <operation> [parameters-json] [body-json | -]` substitutes path
parameters, URL-encodes remaining parameters as query values, and reads `-` bodies
from stdin. JSON bodies may contain app configuration but never put secrets on
argv: use stdin for sensitive values. `api <METHOD> </api/path> [body-json | -]`
is available for paths from this reference. A non-2xx response prints its body and
exits nonzero. A 409 logs response is expected until placement: retry with a short
bounded delay. Never use `request` or `api` for token exchange, refresh, or browser
redirect operations; use `login` and browser links instead.

## Read-only workflow helpers

The same executable also provides:

- `inspect-preparation <orgId>`: identity, connections, services and routes for
  an organization present in the identity response. It does not create resources.
- `watch-write <id>` and `watch-run <runId>`: poll every 3 seconds, at most 100
  observations, printing the terminal outcome or `pending` with the ID. Pending,
  failed and canceled outcomes exit nonzero; do not mistake them for success.
- `inspect-push <orgId> <repository> <branch> <full-sha>`: one exact-commit
  report observation and the statuses of its push/build/deploy jobs. States are
  `awaiting-report`, `pending`, `failed`, `manual-ready` and `success`. Pending
  observations need another bounded poll; `success` still needs an HTTPS check.
- `diagnose-push` with the same arguments: the observation plus available job
  logs and placement-pending indicators. It never redeploys or rolls back.

These commands only read APIs. Mutations remain explicit `request` calls after
selecting the intended resources. Inspect/diagnose commands exit nonzero on
`failed`; other states are reported in JSON and must be interpreted by the skill.
Network/API failures exit nonzero. Stop on such errors and inspect them before
repeating a mutation; a lost response does not establish that a write failed.

## Authentication and organizations

`authorize` is opened in the human's browser using its existing JINN session.
Query: `redirect_uri`, `state`, `code_challenge`, `code_challenge_method=S256`.
Redirect URI must be `http://127.0.0.1:<port>/<path>` (or localhost), without a
query. Callback query: `code` (64 hex characters, single-use, lasts 120 seconds)
and the matching `state`. The helper uses `/callback` on a random loopback port,
a 24-byte state and a 48-byte verifier, all base64url; the challenge is SHA-256.

`token` body: `{code, code_verifier, redirect_uri, state}` with the identical
redirect URI. Success: `200 {accessToken, refreshToken, expiresIn}`; failure:
`400 {error}`. `refresh` body: `{refreshToken}`; response:
`{accessToken, refreshToken}`. Replace both tokens and derive expiry from the
access JWT's `exp`; refresh has no `expiresIn`. A failed refresh requires login.
`me` returns `{userId, email, orgs: [{id, role}]}`. Select an organization from
this response; never assume the first organization is the intended one.

## GitHub and repository connection

`githubConnect` is a **browser link**, not a bearer API call. Have the human
complete the JINN GitHub App authorization and grant the intended repository.
`githubAccounts` lists available accounts. `repositories` query: `orgId`;
response: `{connected: [{repository, orgId, branch, lastReport}], available: [...]}`.

`connectRepository` body: `{orgId, repository, branch}`; response:
`{repository, orgId, branch}`. Use the repository identifier returned by the
integration (typically `owner/repo`). This is PUT, not POST. There is no public
GET for connections: read them and push reports through `repositories`.

`lastReport`: `{commit, runId, finishedAt, ok, services: [{name, build: Step,
deploy?: Step}]}`. `Step`: `{status: success|failed|manual|started, runId?, error?}`.
`manual` means deployment is by hand; `started` means a deploy run exists but has
no result yet. Match `commit` to the full pushed SHA, and the connection's branch
to the intended branch. A different commit is stale, even if `ok` is true.

## Services, routes, and config writes

`services` and `routes` query: `orgId`; responses: `{services: [...]}` and
`{routes: [...]}`. Inspect existing resources before creating them.

`createService` body: `{orgId, name, repository, repoBranch?, deploy?, ...}`.
Here `repository` is a **GitHub URL**. Optional service configuration depends on
the app; do not invent fields or a `deploy` representation. If manual mode or
advanced configuration cannot be selected with known public fields, use the
dashboard. `createRoute` body: `{orgId, hostname, serviceName}`. A hostname already
routed returns 409: list routes and reconcile ownership/target; do not blindly
retry or replace it.

Both create operations return `200 {ok: true, write: {id, status}}`.
Poll `configWrite` using `id`: `{write: {id, status:
queued|running|success|failed, errorMessage, ...}}`. Only the user who staged the
write may read it. Wait for `success` before relying on the resource. On `failed`,
report `errorMessage`; on access failure, have the staging user check it.
Use bounded polling (for example every 3 seconds for 5 minutes), then report a
pending write with its ID instead of recreating the resource.

A `*-preview.jinn.sh` hostname needs no customer DNS or certificate steps.
For a custom hostname, the human must configure Cloudflare DNS for the route and
complete its certificate setup in the dashboard before HTTPS can succeed. Get
the exact DNS target and certificate instructions from the dashboard; do not
invent records or assume a wildcard certificate covers custom hostnames.
Public database provisioning is unavailable; provision/configure databases in
the dashboard and supply the app's required configuration there.

## Deployment and diagnosis

Normal pushes use the repository's automatic build/deploy path; do not call
`deploy` for an ordinary push. Manual deployment or rollback uses `deploy` body:
`{orgId, serviceName, commitHash}`; response: `201 {run}`. A successful build of
that exact commit must exist, or the request returns 400. Rollback still requires
the user to choose the previously built commit and authorize that action.

`jobRun` path parameter: `runId`; response: `{run: {runId, status:
queued|dispatching|dispatched|running|success|failed|canceled, exitCode,
errorMessage}}`. Poll through nonterminal states; `success`, `failed`, and
`canceled` are terminal. `jobLogs` returns `text/plain`, or 409 until placed on an
instance. Logs can contain customer secrets: summarize failures and redact
sensitive values before displaying or sharing excerpts.

Check the chosen hostname over HTTPS after successful deployment, including
`/health`. Record HTTP status, TLS/DNS errors and the exact commit/run being
checked. Runtime app logs are available only in the dashboard. Build/deploy job
logs do not substitute for runtime logs.
