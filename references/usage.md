# JINN helper usage

Use the `jinn` binary for public JINN operations. It keeps bearer tokens out of
shell arguments and refreshes the saved session. The generated
[API reference](api.md) is authoritative for endpoint contracts; this file holds
helper instructions and workflow guidance. Base URL: `https://a.jinn.sh`.

## Install jinn

The helper is a standalone binary; no JavaScript runtime is needed. If `jinn`
is not on `PATH`, download the archive for this OS and architecture from
[this repository's latest release](https://github.com/jinnhaven/skills/releases/latest),
verify its SHA-256 against that release's `checksums.txt`, and install to
`~/.jinn/bin`. Each release publishes these steps as `install.sh`, so one
command does it:

```sh
curl -fsSL https://github.com/jinnhaven/skills/releases/latest/download/install.sh | sh
export PATH="$HOME/.jinn/bin:$PATH"
```

Releases before `v0.3.0` do not carry `install.sh`; there the one-liner
returns 404, so use the readable steps.

The same steps, readable, and skipped when `jinn` is already installed:

```sh
if ! command -v jinn >/dev/null 2>&1; then
  (
    set -eu
    case "$(uname -s)" in
      Linux) os=linux ;;
      Darwin) os=darwin ;;
      *) echo 'jinn supports Linux and macOS.' >&2; exit 1 ;;
    esac
    case "$(uname -m)" in
      x86_64|amd64) arch=amd64 ;;
      arm64|aarch64) arch=arm64 ;;
      *) echo 'jinn supports amd64 and arm64.' >&2; exit 1 ;;
    esac
    asset="jinn_${os}_${arch}.tar.gz"
    download_dir=$(mktemp -d) || exit 1
    trap 'rm -rf "$download_dir"' EXIT HUP INT TERM
    cd "$download_dir" || exit 1
    release=https://github.com/jinnhaven/skills/releases/latest/download
    curl --silent --show-error --fail --location --proto '=https' --proto-redir '=https' \
      "$release/$asset" --output "$asset" || exit 1
    curl --silent --show-error --fail --location --proto '=https' --proto-redir '=https' \
      "$release/checksums.txt" --output checksums.txt || exit 1
    awk -v asset="$asset" '$2 == asset { print; count++ } END { if (count != 1) exit 1 }' \
      checksums.txt > selected-checksum.txt || exit 1
    if command -v sha256sum >/dev/null 2>&1; then
      sha256sum --check selected-checksum.txt || exit 1
    else
      shasum -a 256 --check selected-checksum.txt || exit 1
    fi
    # Build-provenance verification, when gh is installed and authenticated:
    if command -v gh >/dev/null 2>&1 && gh auth status >/dev/null 2>&1; then
      gh attestation verify "$asset" --repo jinnhaven/skills || exit 1
    fi
    tar -xzf "$asset" jinn || exit 1
    install -d -m 700 "$HOME/.jinn" "$HOME/.jinn/bin" || exit 1
    install -m 755 jinn "$HOME/.jinn/bin/jinn" || exit 1
  ) || { echo 'jinn installation failed; do not continue.' >&2; exit 1; }
fi
export PATH="$HOME/.jinn/bin:$PATH"
```

In a sandbox with restricted network access, allow `a.jinn.sh`, plus
`github.com` and `objects.githubusercontent.com` (GitHub's release-asset host)
to install `jinn`: in Claude Code on the web, use a custom network setting; in
Codex cloud, use the agent internet-access allowlist.

Keep `~/.jinn/bin` on `PATH` in future shells. Stop if a download or checksum
verification fails. When `gh` is installed and
authenticated, the step also verifies the GitHub build-provenance attestation;
stop if that verification fails too. The archives are named `jinn_linux_amd64.tar.gz`,
`jinn_linux_arm64.tar.gz`, `jinn_darwin_amd64.tar.gz` and
`jinn_darwin_arm64.tar.gz`.

Until the first tagged release is published, developers can build from the
repository with Go 1.27: `CGO_ENABLED=0 go build -trimpath -o jinn ./cmd/jinn`.
Release installation requires a published release; source builds require Go only
at build time.

## Calling operations

Run the installed `jinn` from any customer repository. Examples (substitute
actual IDs):

```sh
jinn request me
jinn request repositories '{"orgId":"ORG"}'
printf '%s' '{"orgId":"ORG","repository":"owner/repo","branch":"main"}' | jinn request connectRepository '{}' -
jinn request configWrite '{"id":"WRITE_ID"}'
jinn request jobLogs '{"runId":"RUN_ID"}'
```

`request <operation> [parameters-json] [body-json | -]` substitutes path
parameters, URL-encodes remaining parameters as query values, and reads `-` bodies
from stdin. JSON bodies may contain app configuration but never put secrets on
argv: use stdin for sensitive values. `api <METHOD> </api/path> [body-json | -]`
is available for paths from this reference. A non-2xx response prints its body and
exits nonzero. A 409 logs response is expected until placement: retry with a short
bounded delay. Never use `request` or `api` for token exchange, refresh, device sign-in,
logout, or browser redirect operations; use `login`, `logout` and browser links
instead.

## Read-only workflow helpers

The same executable also provides:

- `inspect-preparation <orgId>`: identity, `githubAccounts`, connections,
  services and routes for an organization present in the identity response, as
  `{identity, githubAccounts, repositories, services, routes}`. It does not
  create resources.
- `watch-write <id>` and `watch-run <runId>`: poll every 3 seconds, printing the
  terminal outcome or `pending` with the ID as JSON on stdout. About every 30
  seconds they print a progress line to stderr, such as
  `watch-run RUN_ID: running, 1m30s elapsed`; `watch-run` appends
  `, monitoring window` once the run's log says the deploy is in its monitoring
  window. Progress lines are informational; only stdout is the result. `watch-write` gives up after 100
  observations (5 minutes); `watch-run` after 300 (15 minutes), because a
  healthy deploy includes a fixed 5-minute monitoring window after routing is
  verified and usually takes 5 to 10 minutes. Pending, failed and canceled
  outcomes exit nonzero; do not mistake them for success. On `pending`, run the
  same command again; it does not mean the run failed.
- `inspect-push <orgId> <repository> <branch> <full-sha>`: one exact-commit
  report observation and the statuses of its push/build/deploy jobs. States are
  `awaiting-report`, `pending`, `failed`, `manual-ready` and `success`. Pending
  observations need another bounded poll; `success` still needs an HTTPS check.
- `diagnose-push <orgId> <repository> <branch> <full-sha> [--full] [--run <runId>]`:
  the `inspect-push` observation plus job logs. It never redeploys or rolls
  back. Output:
  `{state, expectedCommit, report, runs, services, logs: [Log], runtimeLogs}`,
  where each `Log` is `{runId, status, text?, pending?, failing?,
  filteredLines?, omittedLines?}`. `status` is the logs request's HTTP status;
  `pending: true` (a 409) means the run is not placed yet and has no `text`.
  Runs of failing steps come first, marked `failing: true`, then the others in
  report order. By default each `text` is the log's last 80 lines after dropping
  `docker push` progress lines (`<layer>: Waiting`, `Preparing`, `Pushed`,
  `Layer already exists`); `filteredLines` counts the dropped progress lines
  and `omittedLines` the earlier lines cut. `--full` returns every log
  unshortened. `--run <runId>` fetches only that run's log, including a run
  the report does not list, such as a manual `deploy` run.
- `version` or `--version`: the release version of this `jinn` binary (`dev`
  for a source build).

These commands only read APIs. Mutations remain explicit `request` calls after
selecting the intended resources. Inspect/diagnose commands exit nonzero on
`failed`; other states are reported in JSON and must be interpreted by the skill.
Network/API failures exit nonzero. Stop on such errors and inspect them before
repeating a mutation; a lost response does not establish that a write failed.

## Authentication and organizations

Run `jinn login [origin]` to sign in through a browser on the same machine.
Alternative origins must use HTTPS and contain no credentials, path, query or
fragment. The helper opens the browser itself (`open` on macOS, `xdg-open` on Linux) and
always prints a fallback URL. Relay that URL only if the human says no tab
opened: opening it as well starts a second sign-in whose tab ends on a dead
`127.0.0.1` callback once the first one completes. JINN shows the human an Approve page, "A program on this
computer wants to sign in to JINN as you", even when the browser is already
signed in; nothing happens until they click Approve. After the callback, the
helper exchanges the code and saves credentials (bounded to 15 seconds), then
redirects the browser to `<origin>/cli/signed-in`, or
`<origin>/cli/signed-in?error=exchange_failed|timeout|invalid_code` when that
failed; the terminal reports the same outcome. Sign-in times out after five
minutes; a timeout does not create credentials.

Run `jinn login --device [origin]` when the human's browser is not on the
machine running `jinn` (a cloud sandbox or SSH session). It accepts the same
origins, then prints to stderr exactly one line,
`Open <verification_uri_complete> and approve code <user_code> (expires in 10 minutes)`.
Relay it as-is; the human approves the code in any browser signed in to JINN,
including a phone, and should approve only a code they just requested. The
helper polls `deviceToken` every `interval` seconds (five more after
`slow_down`) until approval, `expires_in`, or a terminal error: `access_denied`
(run it again if the human did not deny it), `expired_token` (run it again) or
`invalid_grant` (unknown or already used code; run it again). Each exits 1 and
writes no credentials. On approval it writes the same credentials file as
browser sign-in and prints only the signed-in email to stdout; run
`jinn request me` for organizations. The device code and tokens are never
printed. `deviceAuthorize` and `deviceToken` take form bodies with
`client_id=jinn-cli`; see the [API reference](api.md).

Run `jinn logout` to sign out. It posts the saved refresh token to
`POST /api/auth/v1/logout` (body `{refreshToken}`, no bearer token), which
revokes that token's whole refresh family, then deletes
`~/.jinn/credentials.json`. Without credentials it says so and exits 0. If the
revoke request fails, the file is still deleted and the helper reports that the
server revoke failed and exits 1.

When a request cannot reach the origin (DNS, connection or TLS failure, not an
HTTP status), every command prints
`Can't reach <host>. If this runs in a sandbox with restricted network access, add <host> to its allowlist.`
and exits 1.

Credentials live in `~/.jinn/credentials.json`, with directory mode `0700` and
file mode `0600`, replaced atomically. Never print, copy or commit them. The
helper refreshes when fewer than 60 seconds remain and retries once after a 401,
including after a proactive refresh. It redacts session tokens and token fields
from output; still review API data and logs for other customer secrets.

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

`githubAccounts` lists the GitHub accounts the JINN GitHub App is installed
on. `repositories` query: `orgId`; response:
`{connected: [{repository, orgId, branch, lastReport}], available:
[{repository, account, defaultBranch, connectedElsewhere}]}`. `available`
lists repositories the GitHub App can see that this organization has not
connected; `connectedElsewhere: true` means the repository is already
connected to JINN in another organization.
Check both first: if the intended repository is already in `connected` or
`available`, GitHub is connected and no browser step is needed.

Only when it is missing, use `githubConnect`, a **browser link**:
<https://a.jinn.sh/api/deploy/v1/integrations/github/connect>. Open it in the
human's browser, rather than making a bearer API call. Have the human
complete the JINN GitHub App authorization and grant the intended repository,
then read `repositories` again.

`connectRepository` body: `{orgId, repository, branch}`; response:
`{repository, orgId, branch}`. Use the repository identifier returned by the
integration, `owner/repo`. This is PUT, not POST. There is no public
GET for connections: read them and push reports through `repositories`.

The same repository has two formats. `connectRepository` takes `owner/repo`;
`createService` takes a GitHub URL, and `services` returns it only as
`repoUri`. For `github.com/acme/web` on branch `main`:

```sh
printf '%s' '{"orgId":"ORG","repository":"acme/web","branch":"main"}' |
  jinn request connectRepository '{}' -
printf '%s' '{"orgId":"ORG","name":"web","repository":"https://github.com/acme/web","repoBranch":"main"}' |
  jinn request createService '{}' -
# services then lists it as {"name":"web","repoUri":"https://github.com/acme/web",...}
```

The API may return `repoUri` with a `.git` suffix
(`https://github.com/acme/web.git`); strip a trailing `.git` from both sides
before comparing it with the intended repository URL.

`lastReport`: `{commit, runId, finishedAt, ok, services: [{name, build: Step,
deploy?: Step}]}`. `Step`: `{status: success|failed|manual|started, runId?, error?}`.
A build ends `success` or `failed`. An automatic deploy also ends `success` or
`failed`, with the run's error; `ok` is true when no build or automatic deploy
failed. `manual` means the service deploys by hand and the build awaits
`deploy`. `started` means a deploy run exists but had no result when the report
was written (JINN waits up to 20 minutes); such a report can still say
`started` and `ok: true` after the deploy finished or failed, so follow the
deploy step's `runId` for the outcome, as `inspect-push` does. Match `commit` to
the full pushed SHA, and the connection's branch to the intended branch. A
different commit is stale, even if `ok` is true.

## Services, routes, and config writes

`services` and `routes` query: `orgId`; responses: `{services: [...]}` and
`{routes: [...]}`. Inspect existing resources before creating them.

`createService` needs only `{orgId, name, repository, repoBranch}`. Here
`repository` is a **GitHub URL** (see the example above). A new app service
gets 1 instance and the `micro` tier unless given. Use only fields in the
[API reference](api.md)'s `DeployServiceBody`; these are the ones the skills use:

- `name`: lowercase letters, digits and `-`, starting with a letter. Routes and
  `deploy` refer to it as `serviceName`.
- `repoBranch`: the branch to build, the same as the connection's `branch`
  (default `main`).
- `tier`: container size. `micro` is 0.5 vCPU and 256 MiB (the default),
  `small` 1 vCPU and 512 MiB, `medium` 2 vCPU and 1 GiB. Start with `micro`;
  pick a bigger one when the app needs more memory than that at runtime (for
  example a JVM, a large Node or Python process, or in-memory caches), or when
  it is killed for memory or too slow under expected load.
- `instanceCount`: replicas, at least 1 (default 1).
- `deploy`: `auto` (default) deploys each successful build of a push;
  `manual` only builds, and a person deploys a built commit with `deploy`.
- `repoBuildCwd`: the build directory, only when the Dockerfile is not at the
  repository root.

JINN sets `PORT` in the container and routes to it, so the app must listen on
`0.0.0.0:$PORT`; `EXPOSE` in the Dockerfile doesn't matter.

`createRoute` body: `{orgId, hostname, serviceName}`. A hostname already
routed returns 409: list routes and reconcile ownership/target; do not blindly
retry or replace it.

To fix a misconfigured service (wrong tier, branch, instance count or deploy
mode), use `updateService` (operationId `update_service`, `PUT` on the same
path) with `orgId`, `name` and only the fields to change; fields left out keep
their values, and the next deploy uses the new settings:

```sh
printf '%s' '{"orgId":"ORG","name":"web","tier":"small"}' | jinn request updateService '{}' -
```

Deleting and recreating is a last resort: each step is a config write that
takes minutes. Delete a service only on the human's clear request for that
service, and only an owner or admin of the org can do it. Delete the routes to
the service first with `deleteRoute` (query `orgId`, `hostname`), waiting on
each write. Then `deleteService` (query `orgId`, `serviceName`) takes two
calls, like [deleting a database](#deleting-a-database):

```sh
jinn request deleteRoute '{"orgId":"ORG","hostname":"web-preview.jinn.sh"}'
jinn request deleteService '{"orgId":"ORG","serviceName":"web"}'
# 409 {"error":"confirmation_required","confirm":"CODE","expiresInSeconds":600,
#      "warning":"...","service":{"serviceName":"web","kind":"app"}}
# Show the warning to the human and wait for their yes. Only then:
jinn request deleteService '{"orgId":"ORG","serviceName":"web","confirm":"CODE"}'
```

1. The first call deletes nothing. It answers 409 with `warning` and a
   `confirm` code; the helper prints that body on stdout, prints
   `JINN request failed (HTTP 409).` on stderr and exits 1. That is expected:
   read the body.
2. Show the `warning` to the human, word for word, and wait for a clear yes.
   **Never send the second call without that yes**, even when the human asked
   for the deletion in the first place.
3. After the yes, repeat the same call with `confirm` set to the code. It
   answers `200 {ok: true, write: {id, status}}`; wait on the write.

A wrong or expired code (it lasts `expiresInSeconds`) answers 409
`confirmation_required` again with a new code and deletes nothing: show the new
warning and ask again. A 409 **without** `confirm` is a refusal, not a step to
confirm: an app still links one of the service's databases (the error names the
apps). A 400 means a route still points at the service (the error names it).
Fix that first, then start again from the first call.

A **database service** (`kind: "database"`) is a bigger step: deleting it
removes **every database on it**, with their logins. Its 409 also lists
`databases` (name, dbName, logins) and `lastBackupAt` (null when it has no
backup). Tell the human that its data is cleared after one day and that only a
JINN operator can bring it back before then. Never delete a database service to
delete one database; use `deleteDatabase`. Apps that connect through their own
saved `DATABASE_URL` rather than `runtime.linkDatabase` are not detected, so ask
the human whether anything else uses its databases before you start.

Create and update operations return `200 {ok: true, write: {id, status}}`, as
does a confirmed `deleteService`.
The helper accepts `id` as an alias for the generated contract's `writeId`
parameter. Poll `configWrite` using either spelling: `{write: {id, status:
queued|running|success|failed, errorMessage, ...}}`. Only the user who staged the
write may read it. Wait for `success` before relying on the resource. On `failed`,
report `errorMessage`; on access failure, have the staging user check it.
One exception: when a create's write failed with a `git apply … conflicts`
error (another config write changed the same files at the same time) and the
resource is not in its list afterwards, repeat the create once; report a second
failure instead of retrying again.
Use bounded polling (for example every 3 seconds for 5 minutes), then report a
pending write with its ID instead of recreating the resource.

A `*-preview.jinn.sh` hostname needs no customer DNS or certificate steps.
For a custom hostname, the human must configure Cloudflare DNS for the route and
complete its certificate setup in the dashboard before HTTPS can succeed. Get
the exact DNS target and certificate instructions from the dashboard; do not
invent records or assume a wildcard certificate covers custom hostnames.

## Databases and logins

An app gets a Postgres database from a database service its org already has.
You declare a database on that service, link the database to the app, and
deploy the app. A **login** lets a person or tool outside JINN (a SQL client,
CI, a BI tool) connect to the database. The app itself never needs a login.

**Only owners and admins of the org may create, link or delete databases, or
create, rotate or revoke logins.** Any member may list databases. Before any of these
changes, read `me` and check the org's `orgs[].role`. If it is not `owner` or
`admin`, or a call answers 403, stop and tell the human that an owner or admin
of the org has to do it. Don't retry, and don't look for another way.

Find the database service: `services` lists it with `kind: "database"`. If
the org has none, a JINN operator has to create one: tell the human. There is
no public endpoint for it, so don't call `createService` with a database kind or
invent one. `databases` query: `orgId`, `serviceName`; response:

```json
{"databases": [{"name": "app", "dbName": "acme__app", "ownerRole": "acme__app",
  "credentials": [{"name": "ci", "role": "acme__app__ci"}]}],
 "publicAccess": {"allowedCidrs": []}, "hostname": null}
```

Passwords are never listed. A service that isn't Postgres lists no databases,
and `createDatabase` on it answers 400.

`createDatabase` body: `{orgId, serviceName, name}`; response:
`202 {ok, database: {name, dbName, ownerRole}, write: {id, status}, run: {runId, status}}`.
Follow both to the end with `jinn watch-write WRITE_ID` and
`jinn watch-run RUN_ID`. The database exists only when both succeed. A 409
means the name is already declared on this service (check `databases` and
reuse it) or is already used elsewhere on JINN (choose another name).

Link the database to the app with `updateService`, giving only `runtime.linkDatabase`.
The app's other settings are kept. Then wait on the write:

```sh
printf '%s' '{"orgId":"ORG","name":"web","runtime":{"linkDatabase":{"service":"shared-db","database":"app"}}}' |
  jinn request updateService '{}' -
```

The link takes effect at the app's **next deploy**. That deploy gives the app `DATABASE_URL`
and the standard `PG*` variables, connecting as the database's owner role,
whose password JINN never returns. So the app must read its connection from
these variables. Don't create a login for the app, and don't copy a password
into its configuration or secrets. The next push deploys an `auto` service. To
apply a link without a new commit, `deploy` the commit that is already built
(see the deployment section).
`"linkDatabase": null` removes the link, also at the next deploy.

Logins are created with `createDatabaseCredential`, body
`{orgId, serviceName, database, name}`, where `database` is the database's
`name` (such as `app`, not `dbName`). It creates the Postgres role
`<dbName>__<name>` (for example `acme__app__ci`) with full read and write
access to that database. Response:
`202 {ok, credential: {name, username, database}, password, write: {id, status}, run: {runId, status}}`.
Wait on the write and the run. The login works once the run succeeds.
A 409 means a login with this name already exists. Rotate it only if the human
asks for that. A 400 can mean the role name would exceed Postgres's
63-character limit: choose a shorter name.

Before creating a login, check where it will connect from. If `databases`
shows `publicAccess.allowedCidrs` empty and `hostname` null, the database
can't be reached from the internet. A login is then no use outside JINN's
network until a JINN operator allows the client's addresses. Tell the human this
first, and create the login only if they still want it.

**The password appears once, in this response.** JINN never returns it again;
the helper prints it on stdout like any other field. Give it to the human once,
where they asked for it. Never write it to a file, a commit, a log, a task or
issue, or the app's configuration, and don't repeat it later. If it is lost,
the only remedy is rotating it.

Rotating and revoking change a login that someone may be using, so do either
only on the human's clear request for that login:

- `rotateDatabaseCredential`, same body: a new password, in this response
  only: `202 {ok, credential, password, run}`. Rotating writes no config,
  so there is only the run to follow. The old password stops working when the
  run succeeds. Hand over the new password as above.
- `revokeDatabaseCredential`, same body: `202 {ok, credential, write, run}`.
  Wait on both. The run ends the login's open sessions and drops the role.
  Linked apps are not affected, because they connect as the owner role.

### Deleting a database

Delete a database only on the human's clear request for that database. It
can't be undone through the API: the database, its owner role and its logins
are dropped, and its name can never be used again on that service.

First unlink every app that uses it: `updateService` with
`"runtime":{"linkDatabase":null}`, wait on the write, and redeploy the app so
the change takes effect. An app that connects through its own saved
`DATABASE_URL`, not `runtime.linkDatabase`, is not detected: ask the human
whether anything else uses the database before you start.

`deleteDatabase` query: `orgId`, `serviceName`, `name` (the database's `name`,
such as `app`, not `dbName`), and `confirm` only on the second call. It takes
two calls:

```sh
jinn request deleteDatabase '{"orgId":"ORG","serviceName":"shared-db","name":"app"}'
# exit code 1, stdout:
# {"error":"confirmation_required","confirm":"8ce614c3dd07","expiresInSeconds":600,
#  "warning":"This deletes database 'app' ...","database":{"name":"app","dbName":"acme__app"},
#  "credentials":[],"lastBackupAt":"2026-12-16T05:21:45.913Z"}
# Show the warning to the human and wait for their yes. Only then:
jinn request deleteDatabase '{"orgId":"ORG","serviceName":"shared-db","name":"app","confirm":"8ce614c3dd07"}'
# 202 {"ok":true,"database":{...},"run":{"runId":"...","status":"queued"},"write":{"id":"...","status":"queued"}}
```

1. The first call deletes nothing. It answers 409 with `warning`, a `confirm`
   code, the `credentials` (logins) that stop working and `lastBackupAt` (null
   when the service has no backup). The helper prints that body on stdout,
   prints `JINN request failed (HTTP 409).` on stderr and exits 1. That is
   expected: read the body.
2. Show the `warning` to the human, word for word, and wait for a clear yes.
   **Never send the second call without that yes**, even when the human asked
   for the deletion in the first place.
3. After the yes, repeat the same call with `confirm` set to the code. It
   answers `202 {ok, database, write, run}`. Follow both with
   `jinn watch-write WRITE_ID` and `jinn watch-run RUN_ID`. `write` is null
   when a failed deletion is retried; then follow only the run.

If the run failed, repeat both steps for the same name: the drop runs again,
and the human confirms again.

A wrong or expired code (it lasts `expiresInSeconds`) answers 409
`confirmation_required` again with a new code and deletes nothing: show the new
warning and ask again. A 409 **without** `confirm` is a refusal, not a step to
confirm: an app still links the database (the error names the apps). Unlink and
redeploy it, then start again from the first call. A 400 means the database is
the service's own and can't be deleted.

Never use `deleteService` on the database service to delete one database: it
removes every database on that service.

### Older helpers

These six operation names (`databases`, `createDatabase`, `deleteDatabase`,
`createDatabaseCredential`, `rotateDatabaseCredential`,
`revokeDatabaseCredential`) need a `jinn` release that includes them. An older
helper answers `Unknown operation`. Then reinstall `jinn` (see the install
section), or call the paths directly. `jinn api` works with any version:

```sh
jinn api GET '/api/deploy/v1/databases?orgId=ORG&serviceName=shared-db'
printf '%s' '{"orgId":"ORG","serviceName":"shared-db","name":"app"}' |
  jinn api POST /api/deploy/v1/databases -
printf '%s' '{"orgId":"ORG","serviceName":"shared-db","database":"app","name":"ci"}' |
  jinn api POST /api/deploy/v1/database-credentials -
# rotate and revoke: POST /api/deploy/v1/database-credentials/rotate and .../revoke, same body
jinn api DELETE '/api/deploy/v1/databases?orgId=ORG&serviceName=shared-db&name=app'
# then, after the human's yes: the same path with &confirm=CODE
```

## Deployment and diagnosis

Normal pushes use the repository's automatic build/deploy path; do not call
`deploy` for an ordinary push. Manual deployment or rollback uses `deploy` body:
`{orgId, serviceName, commitHash}`; response: `201 {run}`. A successful build of
that exact commit must exist, or the request returns 400. The same call retries
a failed deploy of an already built commit when there is no new commit to push,
including on an `auto` service. Rollback still requires the user to choose the
previously built commit and authorize that action. Follow the returned run with
`watch-run <runId>` (or `diagnose-push … --run <runId>` for its log). The push
report is not updated by a manual `deploy` right away: until JINN updates it,
`inspect-push` and `diagnose-push` can still show the earlier failed deploy, so
judge the redeploy by its own run.

A deploy that fails with `capacity_exhausted`, or an error such as
`No capacity available for a "<tier>" slot`, means JINN had no room to place
the service, not that the app is broken. Do not change the app, the tier or the
instance count to work around it. Retry `deploy` for the built commit once,
a few minutes later; if it fails the same way, report to the human that JINN
has no capacity for the service right now, with the service, tier and run ID.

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
