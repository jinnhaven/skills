# JINN public deployment skills

Deploy a customer repository to [JINN](https://a.jinn.sh) using public APIs and
the human's browser. The `jinn` helper is a standalone binary. You need Git,
a JINN account and GitHub App access to the repository. Release installation
uses `curl`, `tar`, and `sha256sum` (Linux) or `shasum` (macOS).

| User request | Skill |
| --- | --- |
| “Sign me in to JINN” / “My JINN session expired” | [jinn-login](jinn-login/SKILL.md) |
| “Get this app ready for JINN” / “Connect this repo and hostname” / “Give this app a database” | [jinn-prepare-app](jinn-prepare-app/SKILL.md) |
| “Ship this branch” / “Deploy this built commit manually” | [jinn-ship](jinn-ship/SKILL.md) |
| “The build failed” / “Why is my JINN app down?” | [jinn-diagnose](jinn-diagnose/SKILL.md), only for a reported problem |

## Install

Install in this order: the `jinn` helper once per machine, then the skills
for your agent. Each skill's first step also checks for `jinn` and installs it
the same way when it is missing, so an agent that has only the skills can still
start; installing the helper yourself first just skips that step.

### 1. Install the helper

```sh
curl -fsSL https://github.com/jinnhaven/skills/releases/latest/download/install.sh | sh
export PATH="$HOME/.jinn/bin:$PATH"
```

`install.sh` is published with each release from `v0.3.0` on (before that,
use the readable steps in [`references/usage.md`](references/usage.md)). It downloads this repository's
latest GitHub Release archive for your OS and architecture, verifies its
SHA-256 against that release's `checksums.txt`, verifies build provenance with
`gh attestation verify` when `gh` is signed in, and installs to `~/.jinn/bin`.
It stops on any verification failure. Keep `~/.jinn/bin` on `PATH`. Linux and
macOS on amd64 and arm64 are supported. No application runtime is required.
[The install step](references/usage.md#install-jinn) spells out the same
commands if you prefer to read them before running them.

In a sandbox with restricted network access, allow `a.jinn.sh`, plus
`github.com` and `objects.githubusercontent.com` (GitHub's release-asset host)
to install `jinn`: in Claude Code on the web, use a custom network setting; in
Codex cloud, use the agent internet-access allowlist.

### 2. Install the skills

Keep the four skill directories and `references/` together as siblings: every
skill links to `../references/usage.md` and `../references/api.md`. Clone this
public repository once, outside the customer repository, and symlink each skill
plus `references` into your agent's skills directory. Symlinking keeps one copy
of the shared references (rather than a copy inside each skill), and
`git pull` in the clone updates every skill.

```sh
git clone https://github.com/jinnhaven/skills.git "$HOME/.jinn-skills"
```

Claude Code (personal skills in `~/.claude/skills`; use `.claude/skills` in a
project instead to share them with that project):

```sh
mkdir -p "$HOME/.claude/skills"
for dir in jinn-login jinn-prepare-app jinn-ship jinn-diagnose references; do
  ln -s "$HOME/.jinn-skills/$dir" "$HOME/.claude/skills/$dir"
done
```

`references` has no `SKILL.md`, so Claude Code does not list it as a skill; it
only resolves the skills' `../references/` links.

Codex:

```sh
mkdir -p "${CODEX_HOME:-$HOME/.codex}/skills"
for dir in jinn-login jinn-prepare-app jinn-ship jinn-diagnose references; do
  ln -s "$HOME/.jinn-skills/$dir" "${CODEX_HOME:-$HOME/.codex}/skills/$dir"
done
```

If a destination already exists, inspect it instead of overwriting it. Other
agents that load `SKILL.md` can use the same directories; register them using
that agent's skill mechanism. To install by copying, copy **all four skill
folders and `references/` into the same parent directory**. Copying one folder
alone omits shared dependencies. A new agent session may be needed before the
agent loads newly installed skills (in Claude Code, start a new session),
though some agent apps pick them up live. Updates can be pulled in the
skills clone without editing the customer's repository.

Invoke the relevant skill in any customer repository, for example
`/jinn-prepare-app` in Claude Code or
`$jinn-prepare-app` in Codex. Run `jinn` from any customer repository; the binary is
independent of the installed skills and source tree. Each skill links to
[helper usage](references/usage.md) and the generated
[public API reference](references/api.md) for endpoint contracts. Sign-in stores
a private session in `~/.jinn/credentials.json`; never commit or share it. The helper handles refresh
and prints organizations after login. Browser sign-in needs access to the
helper's loopback listener. When the browser is on another machine (a cloud
sandbox or SSH session), `jinn login --device` prints a URL and code to approve
in any signed-in browser instead. `jinn logout` revokes the session and deletes
the credentials file.

Preparation checks a root Dockerfile, `$PORT` (set by JINN) and `/health`,
connects GitHub if it isn't already, and selects or creates a service and route.
It can also create a Postgres database on a database service the org already
has, link it to the app, and create, rotate or revoke logins for tools outside
JINN. Only the org's owners and admins can do that, and a login's password is
shown once. Normal shipping follows the pushed commit's
build/deploy reports; manual mode deploys only a successfully built commit.
Custom domains require Cloudflare DNS and certificate setup in the dashboard;
preview hostnames need neither. Creating a database service itself takes a JINN
operator, and runtime app logs are dashboard-only.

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
