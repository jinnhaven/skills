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
takes minutes. Delete the routes to the service first with `deleteRoute`
(query `orgId`, `hostname`), waiting on each write, then `deleteService`
(query `orgId`, `serviceName`) and wait on its write; a service with a route
still pointing to it returns 400:

```sh
jinn request deleteRoute '{"orgId":"ORG","hostname":"web-preview.jinn.sh"}'
jinn request deleteService '{"orgId":"ORG","serviceName":"web"}'
```

Create, update and delete operations return `200 {ok: true, write: {id, status}}`.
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
Public database provisioning is unavailable; provision/configure databases in
the dashboard and supply the app's required configuration there.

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
