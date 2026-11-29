# JINN public deployment skills

Deploy a customer repository to [JINN](https://a.jinn.sh) using public APIs and
the human's browser. The `jinn` helper is a standalone binary. You need Git,
a JINN account and GitHub App access to the repository. Release installation
uses `curl`, `tar`, and `sha256sum` (Linux) or `shasum` (macOS).

| User request | Skill |
| --- | --- |
| “Sign me in to JINN” / “My JINN session expired” | [jinn-login](jinn-login/SKILL.md) |
| “Get this app ready for JINN” / “Connect this repo and hostname” | [jinn-prepare-app](jinn-prepare-app/SKILL.md) |
| “Ship this branch” / “Deploy this built commit manually” | [jinn-ship](jinn-ship/SKILL.md) |
| “The build failed” / “Why is my JINN app down?” | [jinn-diagnose](jinn-diagnose/SKILL.md), only for a reported problem |

## Install the helper

If `jinn` is not on `PATH`, follow [the install step](references/usage.md#install-jinn)
to download this repository's latest GitHub Release archive for your OS and
architecture, verify its SHA-256 against that release's `checksums.txt`, and
install it to `~/.jinn/bin`. Add that directory to `PATH`. Linux and macOS on
amd64 and arm64 are supported. Optionally verify build provenance with
`gh attestation verify` when `gh` is available. Stop on verification failure.
No application runtime is required.

In a sandbox with restricted network access, allow `a.jinn.sh`, plus
`github.com` and `objects.githubusercontent.com` (GitHub's release-asset host)
to install `jinn`: in Claude Code on the web, use a custom network setting; in
Codex cloud, use the agent internet-access allowlist.

## Install the skills

Keep the four directories and `references/` together. For example, clone this
public repository outside the customer repository and register the skills with
Codex using symlinks:

```sh
git clone https://github.com/jinnhaven/skills.git "$HOME/.jinn-skills"
mkdir -p "${CODEX_HOME:-$HOME/.codex}/skills"
for skill in jinn-login jinn-prepare-app jinn-ship jinn-diagnose; do
  ln -s "$HOME/.jinn-skills/$skill" "${CODEX_HOME:-$HOME/.codex}/skills/$skill"
done
ln -s "$HOME/.jinn-skills/references" "${CODEX_HOME:-$HOME/.codex}/skills/references"
```

If a destination already exists, inspect it instead of overwriting it. Other
agents that load `SKILL.md` can use the same directories; register them using
that agent's skill mechanism. To install by copying, copy **all four skill
folders and `references/` into the same parent directory**. Copying one folder
alone omits shared dependencies. Restart/reload your agent's skill discovery
if needed. Updates can be pulled in the skills clone without editing the
customer's repository.

Invoke the relevant skill in any customer repository, for example
`$jinn-prepare-app`. Run `jinn` from any customer repository; the binary is
independent of the installed skills and source tree. Each skill links to
[helper usage](references/usage.md) and the generated
[public API reference](references/api.md) for endpoint contracts. Sign-in stores
a private session in `~/.jinn/credentials.json`; never commit or share it. The helper handles refresh
and prints organizations after login. Browser sign-in needs access to the
helper's loopback listener. When the browser is on another machine (a cloud
sandbox or SSH session), `jinn login --device` prints a URL and code to approve
in any signed-in browser instead. `jinn logout` revokes the session and deletes
the credentials file.

Preparation checks a root Dockerfile, `$PORT` and `/health`, connects GitHub,
and selects a service and route. Normal shipping follows the pushed commit's
build/deploy reports; manual mode deploys only a successfully built commit.
Custom domains require Cloudflare DNS and certificate setup in the dashboard;
preview hostnames need neither. Database provisioning and runtime app logs are
currently dashboard-only.

## Development and verification

Go 1.27 is required to develop the helper. It uses the standard library only.

```sh
go vet ./... && go test ./...
CGO_ENABLED=0 go build -trimpath ./cmd/jinn
```

Tests use temporary credentials and fixture APIs/browser callbacks; they do not
sign in to JINN or deploy an app. A contract test checks the compiled operation
table against `references/api.md`; nothing reads that reference at runtime.
The API reference is generated upstream and overwritten hourly; never edit it.
Keep hand-written helper guidance in `references/usage.md` instead. No live
deployment is part of this repository's checks.
