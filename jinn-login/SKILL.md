---
name: jinn-login
description: Sign in to JINN through the human's browser and show available organizations, or restore an expired JINN session.
---

Sign in using the public browser flow. Read [helper usage](../references/usage.md)
and [the API reference](../references/api.md) for the authentication contract.
Install all four JINN skills together with `references/`; see the skills README
if resources are missing.

1. If `jinn` is not on `PATH`, follow the install step in
   [helper usage](../references/usage.md#install-jinn): download this repository's
   latest GitHub Release archive for the OS and architecture, verify its SHA-256
   against that release's `checksums.txt`, and install to `~/.jinn/bin`. Add that
   directory to `PATH`. Optionally verify provenance with `gh attestation verify`
   when `gh` is available. Stop on verification failure.
2. Run `jinn login`. Default origin is `https://a.jinn.sh`; pass an
   alternative HTTPS JINN origin only when the user requests it. The helper opens
   a browser and prints a fallback URL if no launcher is available.
3. Have the human open that URL, sign in to JINN if needed, and approve the agent
   sign-in. Keep the helper running until the callback arrives. The browser must
   reach the helper's loopback listener; for a remote agent, forward the displayed
   loopback port to the human's machine without changing the redirect URI. If that
   cannot be arranged, run login on the machine where the browser can reach it.
   Never ask the human to paste tokens into chat or a command.
4. On success, the helper shows the current identity and organizations. Present
   the organization IDs and roles from that response and establish the intended
   organization before preparation or deployment. If multiple organizations fit
   and context does not decide, ask which one to use.

The helper stores the session in `~/.jinn/credentials.json`, with a private
directory and file; keep it out of customer repositories. Never print or copy
that file. Requests refresh automatically; on a refresh failure or five-minute
sign-in timeout, run this skill again. A timeout never means sign-in succeeded.
