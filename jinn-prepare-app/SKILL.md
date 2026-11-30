---
name: jinn-prepare-app
description: Prepare a customer repository for JINN deployment by checking its container, connecting GitHub, and selecting a service and hostname.
---

Read [helper usage](../references/usage.md) for operation names, browser links
and polling rules, and [the API reference](../references/api.md) for endpoint
contracts. Use the public `jinn` helper and browser for these operations.

1. If `jinn` is not on `PATH`, follow the install step in
   [helper usage](../references/usage.md#install-jinn): download this repository's
   latest GitHub Release archive for the OS and architecture, verify its SHA-256
   against that release's `checksums.txt`, and install to `~/.jinn/bin`. Add that
   directory to `PATH`. Optionally verify provenance with `gh attestation verify`
   when `gh` is available. Stop on verification failure. The release's
   `install.sh` does exactly this:
   `curl -fsSL https://github.com/jinnhaven/skills/releases/latest/download/install.sh | sh`.

2. Check the customer repository's root `Dockerfile`, the command that runs the
   app, and its port/health behavior. JINN sets `PORT` in the container and
   routes to it, so the app must listen on `0.0.0.0` at `$PORT` and answer
   `GET /health` successfully. `EXPOSE` in the Dockerfile doesn't matter. Inspect code, build and run
   locally with a chosen `PORT` when practical, and make the app changes the user
   requested. Do not replace an existing build system unnecessarily. Report
   checks you cannot run. For database-backed apps, explain that public database
   provisioning is unavailable and direct the human to the JINN dashboard to
   provision/configure it; do not invent a provisioning endpoint.
3. Use `me` to check sign-in and select the intended org; use `jinn-login` if
   credentials are missing or cannot refresh. Establish the GitHub repository,
   deployment branch, service name, and hostname from the user's request or ask
   for any choices that cannot be inferred.
4. Check GitHub access first with `githubAccounts` and `repositories`. If the
   intended repository is listed (connected or available), skip to step 5.
   Only when it is missing, have the human open the `githubConnect` browser URL
   from helper usage and authorize the JINN GitHub App for the intended
   account/repository, then recheck `repositories`. Do not call that redirect
   with the API helper.
5. Read the current resource inventory with `jinn inspect-preparation ORG_ID`
   (identity, `githubAccounts`, repositories, services and routes) or the
   individual list operations. Inspect the current connection with `repositories`. Use `connectRepository`
   with the chosen org, repository identifier and branch if it needs connecting
   or updating; its `repository` is `owner/repo`. A connection change affects
   future pushes; keep it within the requested deployment scope. Verify the
   returned connection and re-read it.
6. List `services`. Select the matching service or use `createService`. It
   needs only `{orgId, name, repository, repoBranch}`, where `repository` is
   the **GitHub URL** (`https://github.com/owner/repo`, not the connection's
   `owner/repo`; helper usage shows both side by side). A new service gets 1
   instance and the `micro` tier (0.5 vCPU, 256 MiB). Set `tier` to `small`
   (512 MiB) or `medium` (1 GiB) only when the app needs more memory, such as a
   JVM or a large Node/Python process. Set `"deploy": "manual"` when the user
   wants to deploy built commits by hand; the default `auto` deploys each push.
   Use only fields in the API reference's `DeployServiceBody`; helper usage
   explains the ones these skills use. Check an existing service's `repoUri`
   and `repoBranch` rather than assuming a name match is sufficient; `repoUri`
   may end in `.git`, so compare it without that suffix. Retain the
   returned write ID and run `jinn watch-write WRITE_ID`; proceed only after
   success. On failure, report its error instead of repeating the create request.
   One exception: if the write failed with a `git apply … conflicts` error and
   the resource is not in `services` afterwards, repeat the create once (another
   config write collided with it); report a second failure. The same applies
   to `createRoute` and `routes` in step 7.

   To fix a misconfigured service (wrong tier, branch, instance count or deploy
   mode), call `updateService` with `orgId`, `name` and only the fields to
   change, then wait on its write the same way. Deleting and recreating is a
   last resort and costs minutes of config writes per step: `deleteRoute` for
   each route to the service first, waiting on each write, then
   `deleteService`, waiting on its write, before creating again.
7. List `routes`. Reuse a route only if its target matches the selected service;
   otherwise resolve the conflicting choice with the human. Use `createRoute`
   for a new hostname and wait on its write in the same way. A 409 needs route
   inspection, not a blind retry. For a `*-preview.jinn.sh` hostname, no customer
   DNS or certificate work is needed. For a custom hostname, have the human
   complete the **Cloudflare DNS record** and **certificate issuance/validation**
   steps shown by the dashboard. Obtain the exact DNS target there.
8. Report readiness: org, repo/branch, service, hostname, local checks, config
   write outcomes, and any remaining database/DNS/certificate work. Hand off to
   `jinn-ship` only when the requested setup is ready; preparation is not proof
   that an app has deployed.
