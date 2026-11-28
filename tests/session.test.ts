import { afterEach, describe, expect, test } from "bun:test";
import { createHash } from "node:crypto";
import { mkdtemp, readdir, readFile, rm, stat } from "node:fs/promises";
import { tmpdir } from "node:os";
import path from "node:path";
import { callbackHandler, CredentialStore, jwtExpiry, pkce, Session, SIGN_IN_TIMEOUT_MS, type Credentials, type Fetch } from "../jinn-login/scripts/session";
import { signIn } from "../jinn-login/scripts/login";
import { operation } from "../jinn-login/scripts/operations";

const directories: string[] = [];
afterEach(async () => { await Promise.all(directories.splice(0).map((dir) => rm(dir, { recursive: true, force: true }))); });
async function temporaryStore() {
  const dir = await mkdtemp(path.join(tmpdir(), "jinn-session-test-"));
  directories.push(dir);
  return new CredentialStore(path.join(dir, ".jinn"));
}
const now = 1_800_000_000_000;
const jwt = (expiry: number, marker = "fixture") => `${marker}.${Buffer.from(JSON.stringify({ exp: expiry / 1000 })).toString("base64url")}.signature`;
function credentials(expiry = now + 300_000): Credentials {
  return { baseUrl: "https://fixture.invalid", accessToken: jwt(expiry), refreshToken: "fixture-refresh", expiresAt: new Date(expiry).toISOString() };
}
const refreshPath = operation("refresh").path;
const mePath = operation("me").path;

test("PKCE uses the specified entropy, base64url and S256", () => {
  const first = pkce();
  const second = pkce();
  expect(Buffer.from(first.state, "base64url")).toHaveLength(24);
  expect(Buffer.from(first.verifier, "base64url")).toHaveLength(48);
  expect(first.state).toMatch(/^[A-Za-z0-9_-]+$/);
  expect(first.verifier).toMatch(/^[A-Za-z0-9_-]+$/);
  expect(first.challenge).toBe(createHash("sha256").update(first.verifier).digest("base64url"));
  expect(first.state).not.toBe(second.state);
  expect(first.verifier).not.toBe(second.verifier);
});

test("callback accepts only its path, GET, matching state and a single valid code", async () => {
  const codes: string[] = [];
  const handler = callbackHandler("expected", (code) => codes.push(code));
  const code = "a".repeat(64);
  for (const url of ["/other?state=expected", `/callback?state=wrong&code=${code}`, "/callback?state=expected&code=bad"]) {
    expect(handler(new Request(`http://127.0.0.1:1234${url}`)).status).toBeGreaterThanOrEqual(400);
  }
  expect(handler(new Request(`http://127.0.0.1/callback?state=expected&code=${code}`, { method: "POST" })).status).toBe(404);
  expect(codes).toEqual([]);
  expect(handler(new Request(`http://127.0.0.1/callback?state=expected&code=${code}`)).status).toBe(200);
  expect(codes).toEqual([code]);
  expect(handler(new Request(`http://127.0.0.1/callback?state=expected&code=${code}`)).status).toBe(404);
});

test("credentials use 0700/0600, replace atomically and leave no temporary file", async () => {
  const store = await temporaryStore();
  await store.save(credentials());
  expect((await stat(store.directory)).mode & 0o777).toBe(0o700);
  expect((await stat(store.file)).mode & 0o777).toBe(0o600);
  const original = await Bun.file(store.file).text();
  let reading = true;
  const reader = (async () => {
    while (reading) {
      const value = JSON.parse(await readFile(store.file, "utf8"));
      expect(value.refreshToken).toMatch(/^fixture-refresh/);
    }
  })();
  try {
    for (let index = 0; index < 10; index++) {
      await store.save({ ...credentials(), refreshToken: `fixture-refresh-${index}` });
    }
  } finally { reading = false; await reader; }
  expect(await readdir(store.directory)).toEqual(["credentials.json"]);
  expect(await readFile(store.file, "utf8")).not.toBe(original);
  expect((await store.load()).refreshToken).toBe("fixture-refresh-9");
});

test("JWT exp is the expiry; malformed or missing expiry is rejected without token contents", () => {
  expect(jwtExpiry(jwt(now))).toBe(new Date(now).toISOString());
  expect(() => jwtExpiry("secret-not-a-jwt")).toThrow("no valid JWT expiry");
  expect(() => jwtExpiry(`header.${Buffer.from("{}").toString("base64url")}.secret`)).toThrow("no valid JWT expiry");
});

describe("session refresh", () => {
  test.each([59_000, 0, -1_000])("refreshes when %d ms remain and saves both rotated tokens", async (remaining) => {
    const store = await temporaryStore();
    await store.save(credentials(now + remaining));
    const requests: { url: string; init?: RequestInit }[] = [];
    const next = credentials(now + 3_600_000);
    next.refreshToken = "rotated-fixture-refresh";
    const fetcher: Fetch = async (url, init) => {
      requests.push({ url: String(url), init });
      return String(url).endsWith(refreshPath) ? Response.json(next) : Response.json({ orgs: [] });
    };
    const session = new Session(store, fetcher, () => now, refreshPath);
    expect((await session.request("GET", mePath)).status).toBe(200);
    expect(requests.map((request) => request.url)).toEqual([`https://fixture.invalid${refreshPath}`, `https://fixture.invalid${mePath}`]);
    expect(JSON.parse(String(requests[0]!.init!.body))).toEqual({ refreshToken: "fixture-refresh" });
    expect(new Headers(requests[1]!.init!.headers).get("authorization")).toBe(`Bearer ${next.accessToken}`);
    expect(await store.load()).toEqual(next);
  });

  test.each([60_000, 300_000])("does not refresh when %d ms remain", async (remaining) => {
    const store = await temporaryStore();
    await store.save(credentials(now + remaining));
    const requests: string[] = [];
    const session = new Session(store, async (url) => {
      requests.push(String(url)); return Response.json({ orgs: [] });
    }, () => now, refreshPath);
    await session.request("GET", mePath);
    expect(requests).toEqual([`https://fixture.invalid${mePath}`]);
  });

  test("401 refreshes once and retries the exact method and body once", async () => {
    const store = await temporaryStore();
    await store.save(credentials());
    const requests: { url: string; init?: RequestInit }[] = [];
    const session = new Session(store, async (url, init) => {
      requests.push({ url: String(url), init });
      if (String(url).endsWith(refreshPath)) return Response.json({ ...credentials(now + 600_000), refreshToken: "rotated" });
      return new Response("unauthorized", { status: 401 });
    }, () => now, refreshPath);
    const body = '{"fixture":true}';
    expect((await session.request("PUT", operation("connectRepository").path, body)).status).toBe(401);
    expect(requests).toHaveLength(3);
    expect(requests[0]!.init!.method).toBe("PUT");
    expect(requests[2]!.init!.method).toBe("PUT");
    expect(requests[2]!.init!.body).toBe(body);
    expect(new Headers(requests[2]!.init!.headers).get("authorization")).not.toEqual(new Headers(requests[0]!.init!.headers).get("authorization"));
  });

  test("proactive refresh can be followed by one 401 refresh", async () => {
    const store = await temporaryStore();
    await store.save(credentials(now));
    let refreshes = 0;
    let calls = 0;
    const session = new Session(store, async (url) => {
      if (String(url).endsWith(refreshPath)) {
        refreshes++;
        return Response.json({ ...credentials(now + 600_000 + refreshes * 1000), refreshToken: `rotated-${refreshes}` });
      }
      return ++calls === 1 ? new Response("", { status: 401 }) : Response.json({ orgs: [] });
    }, () => now, refreshPath);
    expect((await session.request("GET", mePath)).status).toBe(200);
    expect(refreshes).toBe(2);
    expect(calls).toBe(2);
    expect((await store.load()).refreshToken).toBe("rotated-2");
  });

  test("refresh failure requests login without exposing its body or making a resource request", async () => {
    const store = await temporaryStore();
    await store.save(credentials(now));
    let calls = 0;
    const session = new Session(store, async () => {
      calls++; return Response.json({ error: "secret-response-token" }, { status: 400 });
    }, () => now, refreshPath);
    await expect(session.request("GET", mePath)).rejects.toThrow("jinn-login");
    expect(calls).toBe(1);
    expect((await store.load()).refreshToken).toBe("fixture-refresh");
  });

  test("missing credentials name the login skill and never make a request", async () => {
    const store = await temporaryStore();
    const session = new Session(store, async () => { throw new Error("must not call fetch"); }, () => now, refreshPath);
    await expect(session.request("GET", mePath)).rejects.toThrow("Not signed in. Run the jinn-login skill");
  });
});

test("browser sign-in binds redirect/state/verifier and persists JWT expiry, not expiresIn", async () => {
  const store = await temporaryStore();
  let authorize!: URL;
  let redirect!: URL;
  const messages: string[] = [];
  const token = jwt(now + 600_000);
  await signIn("https://fixture.invalid", {
    store,
    announce: (message) => messages.push(message),
    openBrowser: async (link) => {
      authorize = new URL(link);
      redirect = new URL(authorize.searchParams.get("redirect_uri")!);
      expect(redirect.hostname).toBe("127.0.0.1");
      expect(redirect.port).not.toBe("0");
      expect(redirect.pathname).toBe("/callback");
      expect(redirect.search).toBe("");
      expect(authorize.searchParams.get("code_challenge_method")).toBe("S256");
      const callback = new URL(redirect);
      callback.search = new URLSearchParams({ state: authorize.searchParams.get("state")!, code: "b".repeat(64) }).toString();
      expect((await fetch(callback)).status).toBe(200);
    },
    fetcher: async (url, init) => {
      expect(String(url)).toBe(`https://fixture.invalid${operation("token").path}`);
      const body = JSON.parse(String(init!.body));
      expect(body.redirect_uri).toBe(redirect.toString());
      expect(body.state).toBe(authorize.searchParams.get("state"));
      expect(body.code).toBe("b".repeat(64));
      expect(createHash("sha256").update(body.code_verifier).digest("base64url")).toBe(authorize.searchParams.get("code_challenge")!);
      return Response.json({ accessToken: token, refreshToken: "browser-fixture-refresh", expiresIn: 1 });
    },
  });
  expect((await store.load()).expiresAt).toBe(new Date(now + 600_000).toISOString());
  expect(messages.join("\n")).not.toContain(token);
  expect(messages.join("\n")).not.toContain("browser-fixture-refresh");
  await expect(fetch(redirect)).rejects.toThrow();
});

test("sign-in timeout closes the listener with useful recovery guidance", async () => {
  expect(SIGN_IN_TIMEOUT_MS).toBe(300_000);
  const store = await temporaryStore();
  let redirect!: string;
  await expect(signIn("https://fixture.invalid", {
    store, timeoutMs: 10, announce: () => {},
    openBrowser: (link) => { redirect = new URL(link).searchParams.get("redirect_uri")!; },
    fetcher: async () => { throw new Error("must not exchange a code"); },
  })).rejects.toThrow("Sign-in timed out after 5 minutes; run the jinn-login skill again");
  await expect(fetch(redirect)).rejects.toThrow();
  await expect(store.load()).rejects.toThrow("Not signed in");
});
