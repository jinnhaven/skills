# JINN public deployment skills

Deploy a customer repository to [JINN](https://a.jinn.sh) using public APIs and
the human's browser. No old `jinn` CLI or MCP server is required. You need
[Bun](https://bun.sh), Git, a JINN account and GitHub App access to the repository.

| User request | Skill |
| --- | --- |
| “Sign me in to JINN” / “My JINN session expired” | [jinn-login](jinn-login/SKILL.md) |
| “Get this app ready for JINN” / “Connect this repo and hostname” | [jinn-prepare-app](jinn-prepare-app/SKILL.md) |
| “Ship this branch” / “Deploy this built commit manually” | [jinn-ship](jinn-ship/SKILL.md) |
| “The build failed” / “Why is my JINN app down?” | [jinn-diagnose](jinn-diagnose/SKILL.md), only for a reported problem |

## Install the bundle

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
if needed. Updates can be pulled in the bundle clone without editing the
customer's repository.

Invoke the relevant skill in any customer repository, for example
`$jinn-prepare-app`. Helpers run from the installed bundle, not from a path that
must be added to the customer's source. Each skill links to the single
[public API reference](references/api.md). Sign-in stores a private session in
`~/.jinn/credentials.json`; never commit or share it. The helper handles refresh
and prints organizations after login. Browser sign-in needs access to the
helper's loopback listener; remote agents may require port forwarding.

Preparation checks a root Dockerfile, `$PORT` and `/health`, connects GitHub,
and selects a service and route. Normal shipping follows the pushed commit's
build/deploy reports; manual mode deploys only a successfully built commit.
Custom domains require Cloudflare DNS and certificate setup in the dashboard;
preview hostnames need neither. Database provisioning and runtime app logs are
currently dashboard-only.

## Development and verification

```sh
bun install --frozen-lockfile
bun test
bun run typecheck
```

Tests use temporary credentials and fixture APIs/browser callbacks; they do not
sign in to JINN or deploy an app. `.jinn/config.yml` uses `bun test` for validation.
The endpoint reference also contains the helper's operation map; keep it intact
when generating a replacement reference. No live deployment is part of this
repository's checks.
