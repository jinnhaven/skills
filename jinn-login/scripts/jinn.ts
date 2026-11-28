#!/usr/bin/env bun
import { CredentialStore, redactTokenFields, Session } from "./session";
import { operation, operations } from "./operations";
import { signIn } from "./login";
import { diagnosePush, inspectPush, preparation, publicClient, watchRun, watchWrite } from "./workflows";

const store = new CredentialStore();
const session = new Session(store, fetch, Date.now, operation("refresh").path);

async function printResponse(response: Response) {
  const body = await response.text();
  // API responses normally contain no tokens. Scrub saved tokens even if echoed.
  let safe = session.redact(body);
  try {
    const credentials = await store.load();
    for (const secret of [credentials.accessToken, credentials.refreshToken]) {
      if (secret) safe = safe.replaceAll(secret, "[REDACTED]");
    }
  } catch {}
  safe = redactTokenFields(safe);
  process.stdout.write(safe.endsWith("\n") ? safe : `${safe}\n`);
  if (!response.ok) throw new Error(`JINN request failed (HTTP ${response.status}).`);
}

async function main() {
  const [command, ...args] = process.argv.slice(2);
  if (command === "login") {
    await signIn(args[0] ?? "https://a.jinn.sh", { store });
    return printResponse(await session.request("GET", operation("me").path));
  }
  const client = publicClient(session);
  if ((command === "watch-write" || command === "watch-run") && args[0]) {
    const outcome = command === "watch-write" ? await watchWrite(client, args[0]) : await watchRun(client, args[0]);
    await printResponse(Response.json(outcome));
    if (outcome.state !== "success") process.exitCode = 1;
    return;
  }
  if (command === "inspect-preparation" && args[0]) {
    return printResponse(Response.json(await preparation(client, args[0])));
  }
  if ((command === "inspect-push" || command === "diagnose-push") && args.length === 4) {
    const inspect = command === "inspect-push" ? inspectPush : diagnosePush;
    const outcome = await inspect(client, args[0]!, args[1]!, args[2]!, args[3]!);
    await printResponse(Response.json(outcome));
    if (outcome.state === "failed") process.exitCode = 1;
    return;
  }
  let method: string;
  let apiPath: string;
  let body: string | undefined;
  if (command === "request" && args[0]) {
    const parameters: unknown = JSON.parse(args[1] ?? "{}");
    if (!parameters || typeof parameters !== "object" || Array.isArray(parameters) ||
        !Object.values(parameters).every((value) => typeof value === "string")) {
      throw new Error("Operation parameters must be a JSON object of strings.");
    }
    ({ method, path: apiPath } = operation(args[0], parameters as Record<string, string>));
    body = args[2];
  } else if (command === "api" && args[0] && args[1]) {
    [method, apiPath] = [args[0].toUpperCase(), args[1]];
    body = args[2];
  } else {
    throw new Error("usage: jinn.ts login [base-url] | request <operation> [parameters-json] [body-json | -] | api <METHOD> </api/path> [body-json | -] | watch-write <id> | watch-run <runId> | inspect-preparation <orgId> | inspect-push|diagnose-push <orgId> <repository> <branch> <commit>");
  }
  const pathname = new URL(apiPath, "https://a.jinn.sh").pathname.replace(/\/$/, "");
  if (["authorize", "token", "refresh", "githubConnect"].some((name) => operations[name]?.path === pathname)) {
    throw new Error("Use the jinn-login skill for sign-in or the browser for GitHub authorization.");
  }
  if (body === "-") body = await Bun.stdin.text();
  await printResponse(await session.request(method, apiPath, body));
}

if (import.meta.main) {
  try { await main(); }
  catch (error) {
    // No request objects, token responses, stack traces, or arbitrary network errors.
    const message = error instanceof Error ? error.message : "JINN request failed.";
    const known = /^(Sign-in |Not signed in|Credentials |Access token |Run the |Could not refresh|JINN request failed|usage:|Use the |Expected a |Operation parameters|Unknown operation:|Missing parameter:)/;
    process.stderr.write(`${known.test(message) ? message : "JINN request failed; check connectivity and sign in with jinn-login if needed."}\n`);
    process.exitCode = 1;
  }
}
