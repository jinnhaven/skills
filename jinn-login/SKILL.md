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
   when `gh` is available. Stop on verification failure. The release's
   `install.sh` does exactly this:
   `curl -fsSL https://github.com/jinnhaven/skills/releases/latest/download/install.sh | sh`.
2. Pick the sign-in flow. If the human's browser runs on the same machine as
   `jinn`, run `jinn login`. If it does not (a cloud sandbox such as Claude Code
   on the web or Codex cloud, or an SSH session), run `jinn login --device`.
   Default origin is `https://a.jinn.sh`; pass an alternative HTTPS JINN origin
   only when the user requests it. A sandbox needs network access to
   `a.jinn.sh`, plus `github.com` and `objects.githubusercontent.com` to install
   `jinn`: in Claude Code on the web, add them in a custom network setting; in
   Codex cloud, add them to the agent internet-access allowlist. If `jinn` prints
   `Can't reach <host>`, ask the user to allow that host.
3. Browser login (`jinn login`) opens a browser tab itself and also prints a
   fallback URL. Don't relay that URL up front: tell the human a sign-in tab
   should have opened. Relay the fallback URL only if they say no tab opened;
   opening it as well starts a second sign-in whose tab ends on a dead
   `127.0.0.1` callback. The human signs in to JINN in that tab if needed.
   JINN then shows "A program on this computer wants to sign in to
   JINN as you", even when the browser was already signed in; the human clicks
   **Approve**. Keep the helper running until the callback arrives. The browser
   then lands on a JINN "signed in" page (or an error page if the code exchange
   failed, matching the helper's terminal output). The browser must reach the helper's loopback listener; for
   a remote agent, forward the displayed loopback port to the human's machine
   without changing the redirect URI, or use `--device` instead.

   Device login (`jinn login --device`) prints one line,
   `Open <URL> and approve code <CODE> (expires in 10 minutes)`. Relay that line
   to the human exactly as printed and wait while the helper polls. They may
   open it on any device where they are signed in to JINN, such as a phone. Tell
   them to approve only a code they just asked for and to deny any code they did
   not request. If the helper reports the request was denied or expired, run it
   again only if the human still wants to sign in.

   Never ask the human to paste tokens into chat or a command.
4. On success, browser login shows the current identity and organizations;
   device login prints only the signed-in email, so run `jinn request me` for
   the organizations. Present the organization IDs and roles from that response
   and establish the intended organization before preparation or deployment. If
   multiple organizations fit and context does not decide, ask which one to use.

The helper stores the session in `~/.jinn/credentials.json`, with a private
directory and file; keep it out of customer repositories. Never print or copy
that file. Requests refresh automatically; on a refresh failure or five-minute
sign-in timeout, run this skill again. A timeout never means sign-in succeeded.
To sign out, run `jinn logout`: it revokes the session on the server and deletes
the credentials file.
