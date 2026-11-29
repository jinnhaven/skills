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
   when `gh` is available. Stop on verification failure.

2. Check the customer repository's root `Dockerfile`, the command that runs the
   app, and its port/health behavior. The container must listen on `0.0.0.0` at
   `$PORT` and answer `GET /health` successfully. Inspect code, build and run
   locally with a chosen `PORT` when practical, and make the app changes the user
   requested. Do not replace an existing build system unnecessarily. Report
   checks you cannot run. For database-backed apps, explain that public database
   provisioning is unavailable and direct the human to the JINN dashboard to
   provision/configure it; do not invent a provisioning endpoint.
3. Use `me` to check sign-in and select the intended org; use `jinn-login` if
   credentials are missing or cannot refresh. Establish the GitHub repository,
   deployment branch, service name, and hostname from the user's request or ask
   for any choices that cannot be inferred.
4. Have the human open the `githubConnect` browser URL from helper usage and
   authorize the JINN GitHub App for the intended account/repository. Do not call
   that redirect with the API helper. Use `githubAccounts` and `repositories`
   to verify access; if the repo is missing, ask the human to grant it and recheck.
5. Read the current resource inventory with `jinn inspect-preparation ORG_ID`
   or the individual list operations. Inspect the current connection with `repositories`. Use `connectRepository`
   with the chosen org, repository identifier and branch if it needs connecting
   or updating. A connection change affects future pushes; keep it within the
   requested deployment scope. Verify the returned connection and re-read it.
6. List `services`. Select the matching service or use `createService` with the
   GitHub URL and chosen branch. Check an existing service's repository/branch
   rather than assuming a name match is sufficient. For a new service, retain
   the returned write ID and run `jinn watch-write WRITE_ID`;
   proceed only after success. On failure, report its error instead of repeating
   the create request. Select manual mode in the dashboard if its public field
   representation is unknown.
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
