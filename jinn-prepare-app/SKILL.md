---
name: jinn-prepare-app
description: Prepare a customer repository for JINN deployment by checking its container, connecting GitHub, selecting a service and hostname, and setting up its Postgres database and logins, or deleting a database or service after the human confirms.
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
   checks you cannot run. If the app needs a Postgres database, check that it
   reads its connection from `DATABASE_URL` (or the standard `PG*` variables).
   JINN sets these once a database is linked to the app (step 7). No password
   may be baked into the image or the repository.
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
   to `createRoute` and `routes` in step 8.

   To fix a misconfigured service (wrong tier, branch, instance count or deploy
   mode), call `updateService` with `orgId`, `name` and only the fields to
   change, then wait on its write the same way. Deleting and recreating is a
   last resort and costs minutes of config writes per step: `deleteRoute` for
   each route to the service first, waiting on each write, then
   `deleteService`, before creating again. Delete a service only on the
   human's clear request; only owners and admins of the org can. `deleteService`
   takes two calls (see
   [helper usage](../references/usage.md#services-routes-and-config-writes)):
   the first deletes nothing and answers 409 with a `warning` and a `confirm`
   code (the helper exits 1; that is expected, read the body). **Show the
   warning to the human and wait for their yes. Never send the second call,
   with `confirm`, without it**, even when they asked for the deletion at
   first. Then wait on its write. A 400 (a route
   remains) or a 409 without `confirm` (a linked app remains) is a refusal: fix
   that and start again. A database
   service's deletion removes every database on it; tell the human its data is
   cleared after one day and only a JINN operator can bring it back before
   then. Never delete a database service to delete one database.
7. Set up a database only when the app needs one or the human asks for one
   or for a login; delete one only when the human asks. Follow [Databases and logins](../references/usage.md#databases-and-logins).
   **Only owners and admins of the org can do this.** Check the org's role in
   `me` first. If the role is anything else, or a call answers 403, stop and tell
   the human that an owner or admin of the org has to do it.
   - Find the org's database service in `services` (`kind: "database"`) and its
     existing databases with `databases`. If the org has no Postgres service,
     tell the human that a JINN operator has to create one. There is no endpoint
     for that, so don't invent one.
   - Reuse a database already declared for this app. Otherwise call
     `createDatabase` and follow both its write (`watch-write`) and its run
     (`watch-run`) until they succeed.
   - Link the database to the app with `updateService`, giving only
     `runtime.linkDatabase` (`{service, database}`), and wait on the write. The
     app receives `DATABASE_URL` and `PG*` at its next deploy. Don't create a
     login for the app, and don't copy any password into its configuration or
     secrets.
   - Create a login (`createDatabaseCredential`) only for a person or tool
     outside JINN that the human names. If `databases` shows an empty
     `publicAccess.allowedCidrs` and a null `hostname`, first tell them that
     the database can't be reached from the internet until a JINN operator
     allows their addresses. The response holds the login's password. **This
     is the only time it is shown.** Give it to the human once, where they asked,
     and never write it to a file, a commit, a log, a task or app secrets. Wait
     on the write and the run before saying that the login works.
   - Rotate (`rotateDatabaseCredential`) or revoke
     (`revokeDatabaseCredential`) a login only on the human's clear request.
     Rotating replaces the password; hand over the new one the same way. Revoking
     ends the login's open sessions. Follow each run (and revoke's write) to
     the end.
   - Delete a database (`deleteDatabase`, query `orgId`, `serviceName`, `name`)
     only on the human's clear request for that database; follow
     [Deleting a database](../references/usage.md#deleting-a-database). It
     can't be undone, and the name can't be used again on that service. First
     unlink every app from it (`runtime.linkDatabase: null`), wait on the write
     and redeploy the app, and ask the human whether anything else uses the
     database: an app with its own saved `DATABASE_URL` is not detected. The
     first call deletes nothing: it answers 409 with a `warning` and a
     `confirm` code, and the helper exits 1, which is expected. **Show the
     warning to the human and wait for their yes. Never send the second call,
     with `confirm`, without it**, even when they asked for the deletion at
     first. Then follow its write (null on a retry) and its run; if the run
     failed, repeat both steps. A 409 without `confirm` is a refusal (an app
     still links it): unlink, redeploy and start again. Never use
     `deleteService` for this: it removes every database on the service.
8. List `routes`. Reuse a route only if its target matches the selected service;
   otherwise resolve the conflicting choice with the human. Use `createRoute`
   for a new hostname and wait on its write in the same way. A 409 needs route
   inspection, not a blind retry. For a `*-preview.jinn.sh` hostname, no customer
   DNS or certificate work is needed. For a custom hostname, have the human
   complete the **Cloudflare DNS record** and **certificate issuance/validation**
   steps shown by the dashboard. Obtain the exact DNS target there.
9. Report readiness: org, repo/branch, service, hostname, database and link,
   local checks, config write and run outcomes, and any remaining work: a
   database link waiting for the next deploy, an operator step, DNS or
   certificates. Don't repeat a login's password in the report. Hand off to
   `jinn-ship` only when the requested setup is ready; preparation is not proof
   that an app has deployed.
