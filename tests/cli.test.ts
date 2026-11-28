import { afterEach, expect, test } from "bun:test";
import { cp, mkdir, mkdtemp, rm, symlink } from "node:fs/promises";
import { tmpdir } from "node:os";
import path from "node:path";
import { fileURLToPath } from "node:url";
import { CredentialStore } from "../jinn-login/scripts/session";
import { operation } from "../jinn-login/scripts/operations";
import { identity, orgId } from "./fixtures";

const root = fileURLToPath(new URL("../", import.meta.url));
const helper = path.join(root, "jinn-login/scripts/jinn.ts");
const cleanups: (() => Promise<void>)[] = [];
afterEach(async () => { await Promise.all(cleanups.splice(0).map((cleanup) => cleanup())); });

async function temporaryDirectory() {
  const directory = await mkdtemp(path.join(tmpdir(), "jinn-cli-fixture-"));
  cleanups.push(() => rm(directory, { recursive: true, force: true }));
  return directory;
}

async function environment(handler: (request: Request) => Response | Promise<Response>) {
  const home = await temporaryDirectory();
  const customer = path.join(home, "unrelated-customer-repository");
  await mkdir(customer);
  const server = Bun.serve({ hostname: "127.0.0.1", port: 0, fetch: handler });
  cleanups.push(async () => { server.stop(true); });
  const expires = Math.floor(Date.now() / 1000) + 3600;
  const accessToken = `fixture.${Buffer.from(JSON.stringify({ exp: expires })).toString("base64url")}.signature`;
  const refreshToken = "cli-fixture-refresh-token";
  const store = new CredentialStore(path.join(home, ".jinn"));
  await store.save({ baseUrl: server.url.origin, accessToken, refreshToken, expiresAt: new Date(expires * 1000).toISOString() });
  return { home, customer, store, accessToken, refreshToken };
}

async function run(home: string, cwd: string, args: string[], input?: string, executable = helper) {
  const child = Bun.spawn([process.execPath, executable, ...args], {
    cwd,
    env: { HOME: home, PATH: process.env.PATH ?? "" },
    stdin: input === undefined ? "ignore" : Buffer.from(input),
    stdout: "pipe", stderr: "pipe",
  });
  const [stdout, stderr, code] = await Promise.all([
    new Response(child.stdout).text(), new Response(child.stderr).text(), child.exited,
  ]);
  return { stdout, stderr, code };
}

test("CLI runs outside the bundle and prints identity without its bearer tokens", async () => {
  const authorization: (string | null)[] = [];
  const env = await environment((request) => {
    expect(new URL(request.url).pathname).toBe(operation("me").path);
    authorization.push(request.headers.get("authorization"));
    return Response.json(identity);
  });
  const result = await run(env.home, env.customer, ["request", "me"]);
  expect(result.code).toBe(0);
  expect(result.stderr).toBe("");
  expect(JSON.parse(result.stdout)).toEqual(identity);
  expect(authorization).toEqual([`Bearer ${env.accessToken}`]);
  expect(result.stdout + result.stderr).not.toContain(env.accessToken);
  expect(result.stdout + result.stderr).not.toContain(env.refreshToken);
});

test("CLI reads mutation bodies from stdin, keeps methods and URL-encodes org query", async () => {
  const requests: { method: string; pathname: string; org: string | null; body?: unknown }[] = [];
  const env = await environment(async (request) => {
    const url = new URL(request.url);
    requests.push({ method: request.method, pathname: url.pathname, org: url.searchParams.get("orgId"), body: request.method === "PUT" ? await request.json() : undefined });
    return Response.json({ ok: true });
  });
  const body = { orgId, repository: "customer/app", branch: "feature/ship" };
  expect((await run(env.home, env.customer, ["request", "connectRepository", "{}", "-"], JSON.stringify(body))).code).toBe(0);
  expect(requests[0]).toEqual({ method: "PUT", pathname: operation("connectRepository").path, org: null, body });
  expect((await run(env.home, env.customer, ["request", "repositories", JSON.stringify({ orgId: "org with & + /" })])).code).toBe(0);
  expect(requests[1]!.org).toBe("org with & + /");
});

test("CLI preserves a text/plain job log body and exits nonzero on logs 409", async () => {
  let ready = false;
  const env = await environment((request) => {
    expect(new URL(request.url).pathname).toBe(operation("jobLogs", { runId: "run fixture" }).path);
    return ready ? new Response("fixture build log\n") : new Response("Not placed yet", { status: 409 });
  });
  const args = ["request", "jobLogs", JSON.stringify({ runId: "run fixture" })];
  const pending = await run(env.home, env.customer, args);
  expect(pending.code).toBe(1);
  expect(pending.stdout).toBe("Not placed yet\n");
  expect(pending.stderr).toContain("HTTP 409");
  ready = true;
  const placed = await run(env.home, env.customer, args);
  expect(placed.code).toBe(0);
  expect(placed.stdout).toBe("fixture build log\n");
});

test("CLI failure output redacts echoed session tokens and nested token response fields", async () => {
  let echoedAccess = "";
  let echoedRefresh = "";
  const env = await environment(() => Response.json({
    error: `${echoedAccess} ${echoedRefresh}`,
    nested: { accessToken: "new-fixture-access", refresh_token: "new-fixture-refresh" },
  }, { status: 400 }));
  echoedAccess = env.accessToken;
  echoedRefresh = env.refreshToken;
  const result = await run(env.home, env.customer, ["request", "me"]);
  expect(result.code).toBe(1);
  const output = result.stdout + result.stderr;
  for (const token of [env.accessToken, env.refreshToken, "new-fixture-access", "new-fixture-refresh"]) expect(output).not.toContain(token);
  expect(JSON.parse(result.stdout).nested).toEqual({ accessToken: "[REDACTED]", refresh_token: "[REDACTED]" });
  expect(result.stderr).toContain("HTTP 400");
});

test("CLI rejects browser and token operations before making a request", async () => {
  let requests = 0;
  const env = await environment(() => { requests++; return Response.json({}); });
  for (const name of ["authorize", "token", "refresh", "githubConnect"]) {
    const result = await run(env.home, env.customer, ["request", name]);
    expect(result.code).toBe(1);
    expect(result.stderr).toContain("Use the jinn-login skill");
  }
  expect(requests).toBe(0);
});

test("CLI missing credentials give the skill name, not a stack trace", async () => {
  const home = await temporaryDirectory();
  const result = await run(home, home, ["request", "me"]);
  expect(result.code).toBe(1);
  expect(result.stdout).toBe("");
  expect(result.stderr).toBe("Not signed in. Run the jinn-login skill to sign in again.\n");
});

test.each(["copy", "symlink"])("%s installation retains all shared resources outside the customer repository", async (mode) => {
  const home = await temporaryDirectory();
  const installed = path.join(home, "agent-skills");
  const customer = path.join(home, "customer");
  await mkdir(installed);
  await mkdir(customer);
  for (const directory of ["jinn-login", "jinn-prepare-app", "jinn-ship", "jinn-diagnose", "references"]) {
    const source = path.join(root, directory);
    const destination = path.join(installed, directory);
    if (mode === "copy") await cp(source, destination, { recursive: true });
    else await symlink(source, destination);
  }
  const result = await run(home, customer, ["request", "me"], undefined, path.join(installed, "jinn-login/scripts/jinn.ts"));
  expect(result.code).toBe(1);
  expect(result.stderr).toBe("Not signed in. Run the jinn-login skill to sign in again.\n");
  for (const skill of ["jinn-login", "jinn-prepare-app", "jinn-ship", "jinn-diagnose"]) {
    const text = await Bun.file(path.join(installed, skill, "SKILL.md")).text();
    const reference = text.match(/\[[^\]]+\]\((\.\.\/references\/api\.md)\)/)?.[1];
    expect(reference).toBeDefined();
    expect(await Bun.file(path.resolve(installed, skill, reference!)).exists()).toBe(true);
  }
});
