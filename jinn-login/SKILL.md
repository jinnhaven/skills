---
name: jinn-login
description: Sign in to JINN through the human's browser and show available organizations, or restore an expired JINN session.
---

Sign in using the public browser flow. Read [the shared API reference](../references/api.md)
for the authentication contract and helper usage. All four JINN skills must be
installed together with that reference; see the bundle README if resources are missing.

1. Resolve `JINN_HELPER` to the absolute path of `scripts/jinn.ts` beside this
   installed skill. Use Bun; do not install the old `jinn` CLI or an MCP server.
2. Run `bun "$JINN_HELPER" login`. Default origin is `https://a.jinn.sh`; pass an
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
