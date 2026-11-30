---
name: jinn-diagnose
description: Diagnose a reported JINN build, deployment, or hostname failure using push reports and job logs. Activate only when a problem is reported.
---

Use this skill only for a reported problem. Read
[helper usage](../references/usage.md) for report semantics and logs limitations,
and [the API reference](../references/api.md) for endpoint contracts. Diagnosis
reads public APIs and checks HTTPS; changes, redeployments and rollbacks require
the scope of the user's request.

1. If `jinn` is not on `PATH`, follow the install step in
   [helper usage](../references/usage.md#install-jinn): download this repository's
   latest GitHub Release archive for the OS and architecture, verify its SHA-256
   against that release's `checksums.txt`, and install to `~/.jinn/bin`. Add that
   directory to `PATH`. Optionally verify provenance with `gh attestation verify`
   when `gh` is available. Stop on verification failure. The release's
   `install.sh` does exactly this:
   `curl -fsSL https://github.com/jinnhaven/skills/releases/latest/download/install.sh | sh`.

2. Identify the org, repository, connected branch, expected commit and affected
   service/hostname. Use `jinn-login` if credentials are missing or refresh fails.
   Read `repositories` and the matching connection's `lastReport`. Compare the
   full commit SHA. If missing/stale, say that the expected push has no current
   report; inspect the branch/connection and known push run before attributing
   the problem to an old build. Never present an old report as this commit's result.
3. Inspect the report's `ok`, per-service build/deploy steps and their errors.
   Follow the report and step run IDs with `jobRun`. Use
   `jinn diagnose-push ORG REPOSITORY BRANCH FULL_SHA` to collect
   one report observation, job status and available job logs. It does not change
   anything. Failing steps' logs come first, each shortened to its last 80
   lines without `docker push` progress; add `--full` for whole logs or
   `--run RUN_ID` for one run's log. Logs may contain secrets: summarize and
   redact them before sharing.
4. Name the earliest failing step and its service/run ID. A failed build prevents
   deployment. `manual` means a successful build awaits a manual deployment,
   not an automatic deploy failure. `started` and nonterminal job states are
   pending; a canceled run is not success. For logs returning 409, retry after
   placement with a short bounded delay; if still unavailable, report that fact
   with the run ID. Use `watch-run RUN_ID` if the user needs a terminal result.
   After a manual `deploy` (a requested redeploy or retry), follow the run ID it
   returns with `watch-run`: the push report can still show the earlier failed
   deploy until JINN updates it, so don't read the redeploy's outcome from
   `inspect-push` or `diagnose-push`.
   A deploy failing with `capacity_exhausted` (or
   `No capacity available for a "<tier>" slot`) is not the app's fault: JINN had
   no room to place it. Don't change the app or the tier blindly. Retry
   `deploy` for the built commit once, a few minutes later, and follow its run;
   if it fails the same way, report to the human that JINN has no capacity for
   the service right now, with the service, tier and run ID.
5. Check the hostname over HTTPS and `/health`, recording status or DNS/TLS
   failure. Inspect `routes` and `services` to check the target. For custom
   hostnames, check Cloudflare DNS and certificate setup in the dashboard. If
   the public route exists and deployment succeeded but the app fails at runtime,
   say **runtime app logs are dashboard-only** and direct the human there. Job
   logs are build/deploy logs, not runtime app logs.
6. Give an evidence-based diagnosis: expected commit, failing step or pending
   state, service/run ID, relevant redacted error/log excerpt, hostname result,
   and the next action. Distinguish what the public evidence establishes from
   what needs dashboard runtime logs. Do not trigger a speculative deployment
   or expand the task into unrelated repairs.
