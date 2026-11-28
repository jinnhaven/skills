---
name: jinn-prepare-app
description: Prepare a customer repository for JINN deployment by checking its container, connecting GitHub, and selecting a service and hostname.
---

Read [the shared API reference](../references/api.md) for operation names,
request bodies, browser links, response shapes and polling rules. Resolve
`JINN_HELPER` to the installed sibling `jinn-login/scripts/jinn.ts`; examples in
the reference use that variable. Use the public helper and browser, not the old
CLI, an MCP server or operator-only endpoints.

1. Check the customer repository's root `Dockerfile`, the command that runs the
   app, and its port/health behavior. The container must listen on `0.0.0.0` at
   `$PORT` and answer `GET /health` successfully. Inspect code, build and run
   locally with a chosen `PORT` when practical, and make the app changes the user
   requested. Do not replace an existing build system unnecessarily. Report
   checks you cannot run. For database-backed apps, explain that public database
   provisioning is unavailable and direct the human to the JINN dashboard to
   provision/configure it; do not invent a provisioning endpoint.
2. Use `me` to check sign-in and select the intended org; use `jinn-login` if
   credentials are missing or cannot refresh. Establish the GitHub repository,
   deployment branch, service name, and hostname from the user's request or ask
   for any choices that cannot be inferred.
3. Have the human open the `githubConnect` browser URL from the reference and
   authorize the JINN GitHub App for the intended account/repository. Do not call
   that redirect with the API helper. Use `githubAccounts` and `repositories`
   to verify access; if the repo is missing, ask the human to grant it and recheck.
4. Read the current resource inventory with `bun "$JINN_HELPER" inspect-preparation ORG_ID`
   or the individual list operations. Inspect the current connection with `repositories`. Use `connectRepository`
   with the chosen org, repository identifier and branch if it needs connecting
   or updating. A connection change affects future pushes; keep it within the
   requested deployment scope. Verify the returned connection and re-read it.
5. List `services`. Select the matching service or use `createService` with the
   GitHub URL and chosen branch. Check an existing service's repository/branch
   rather than assuming a name match is sufficient. For a new service, retain
   the returned write ID and run `bun "$JINN_HELPER" watch-write WRITE_ID`;
   proceed only after success. On failure, report its error instead of repeating
   the create request. Select manual mode in the dashboard if its public field
   representation is unknown.
6. List `routes`. Reuse a route only if its target matches the selected service;
   otherwise resolve the conflicting choice with the human. Use `createRoute`
   for a new hostname and wait on its write in the same way. A 409 needs route
   inspection, not a blind retry. For a `*-preview.jinn.sh` hostname, no customer
   DNS or certificate work is needed. For a custom hostname, have the human
   complete the **Cloudflare DNS record** and **certificate issuance/validation**
   steps shown by the dashboard. Obtain the exact DNS target there.
7. Report readiness: org, repo/branch, service, hostname, local checks, config
   write outcomes, and any remaining database/DNS/certificate work. Hand off to
   `jinn-ship` only when the requested setup is ready; preparation is not proof
   that an app has deployed.
