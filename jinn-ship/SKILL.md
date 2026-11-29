---
name: jinn-ship
description: Ship an intended Git branch to an already prepared JINN app, follow its exact commit's build and deployment, and verify HTTPS.
---

Read [helper usage](../references/usage.md) for operations and report semantics,
and [the API reference](../references/api.md) for endpoint contracts. Use
`jinn-login` for missing/expired credentials and `jinn-prepare-app` if the app or
repository connection is not ready.

1. If `jinn` is not on `PATH`, follow the install step in
   [helper usage](../references/usage.md#install-jinn): download this repository's
   latest GitHub Release archive for the OS and architecture, verify its SHA-256
   against that release's `checksums.txt`, and install to `~/.jinn/bin`. Add that
   directory to `PATH`. Optionally verify provenance with `gh attestation verify`
   when `gh` is available. Stop on verification failure.

2. Establish the intended org, GitHub repository, connected branch, service(s),
   hostname(s), and commit from the request and preparation. Inspect working-tree
   changes and Git state. Push the intended commit to the authorized branch;
   respect the repository's push restrictions. Record its **full SHA** and verify
   the remote branch points to it. Do not push unrelated changes or silently
   switch the connected branch.
3. Read `repositories` for the org and find the matching repository **and
   branch**. Find this SHA's `lastReport`. A report for another SHA is stale,
   regardless of its `ok` value. Poll at a bounded interval (for example 3 seconds
   for up to 5 minutes); if the expected report never arrives, report the commit,
   branch and stale/missing report. Do not call deploy to work around it.
   `jinn inspect-push ORG REPOSITORY BRANCH FULL_SHA` summarizes
   one observation and follows the report's job-run IDs. Repeat observations
   while pending; this command itself does not push or deploy.
4. Inspect each relevant service's build step, then its deploy step, following
   their `runId`s with `watch-run RUN_ID` or `jobRun`. `started` is pending, not
   success. Read job logs on failure; retry a logs 409 only while placement is
   pending. If a build fails, stop deployment and name that build/run as the
   failure. Do not infer success from an older report or a successful unrelated
   service. The report's top-level run ID is useful for push orchestration too.
5. A normal automatic push **never calls the deploy operation**. In explicit
   manual mode, once the exact commit's build is successful, use `deploy` for
   the selected service and SHA if shipping it is authorized. Follow the returned
   run ID through success/failure/cancellation. A build failure or pending build
   is never eligible. For rollback, confirm the intended previously built SHA
   from the request and use the same manual path; a successful build is required.
6. After successful deployment of the intended service(s), check the chosen
   hostname over HTTPS and its `/health` endpoint. Record DNS/TLS failures or
   HTTP status and useful response details. A failed health check means shipping
   is not verified even when the deploy run succeeded. Custom hostname DNS and
   certificate setup may still need the dashboard steps described in preparation.
7. Report the commit, service/hostname, build and deploy run IDs and outcomes,
   and HTTPS/health results. On a reported failure, use `jinn-diagnose` to identify
   the failing step; never claim completion while reports, writes or runs remain
   pending.
