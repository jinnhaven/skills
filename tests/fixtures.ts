import { mkdtemp, rm } from "node:fs/promises";
import { tmpdir } from "node:os";
import path from "node:path";
import { CredentialStore, Session, type Credentials } from "../jinn-login/scripts/session";
import { operation, operations } from "../jinn-login/scripts/operations";
import { publicClient, type PushReport } from "../jinn-login/scripts/workflows";

export const orgId = "org-fixture";
export const repository = "customer/app";
export const branch = "main";
export const commit = "a".repeat(40);
export const identity = { userId: "user-fixture", email: "fixture@example.invalid", orgs: [{ id: orgId, role: "admin" }] };
export const automaticReport: PushReport = {
  commit, runId: "push-run", finishedAt: "2026-11-28T00:00:00Z", ok: true,
  services: [{ name: "web", build: { status: "success", runId: "build-run" }, deploy: { status: "success", runId: "deploy-run" } }],
};
export function report(overrides: Partial<PushReport> = {}): PushReport {
  return { ...structuredClone(automaticReport), ...overrides };
}
export function repositories(lastReport: PushReport | null = report()) {
  return { connected: [{ repository, orgId, branch, lastReport }], available: [] };
}
export type FixtureRequest = { name: string; method: string; parameters: Record<string, string>; body: unknown };
type Handler = (request: FixtureRequest) => unknown | Response | Promise<unknown | Response>;

export async function fixtureAPI(handlers: Record<string, Handler>, signedIn = true) {
  const directory = await mkdtemp(path.join(tmpdir(), "jinn-flow-fixture-"));
  const store = new CredentialStore(path.join(directory, ".jinn"));
  const expiry = Math.floor(Date.now() / 1000) + 3600;
  const credentials: Credentials = {
    baseUrl: "https://fixture.invalid",
    accessToken: `fixture.${Buffer.from(JSON.stringify({ exp: expiry })).toString("base64url")}.signature`,
    refreshToken: "fixture-refresh-token", expiresAt: new Date(expiry * 1000).toISOString(),
  };
  if (signedIn) await store.save(credentials);
  const requests: FixtureRequest[] = [];
  const session = new Session(store, async (url, init) => {
    const parsed = new URL(String(url));
    for (const [name, definition] of Object.entries(operations)) {
      const keys = [...definition.path.matchAll(/\{(\w+)\}/g)].map((match) => match[1]!);
      const pattern = new RegExp(`^${definition.path.replace(/\{\w+\}/g, "([^/]+)")}$`);
      const match = parsed.pathname.match(pattern);
      if (!match || definition.method !== init?.method) continue;
      const parameters = Object.fromEntries(parsed.searchParams);
      keys.forEach((key, index) => { parameters[key] = decodeURIComponent(match[index + 1]!); });
      const request = { name, method: init.method, parameters, body: init.body ? JSON.parse(String(init.body)) : undefined };
      requests.push(request);
      if (new Headers(init.headers).get("authorization") !== `Bearer ${credentials.accessToken}`) {
        throw new Error("Fixture API did not receive its bearer authorization.");
      }
      const handler = handlers[name];
      if (!handler) throw new Error(`Unexpected fixture operation: ${name}`);
      const result = await handler(request);
      return result instanceof Response ? result : Response.json(result);
    }
    throw new Error("Fixture request did not match a public operation.");
  }, Date.now, operation("refresh").path);
  return {
    store, session, client: publicClient(session), requests,
    cleanup: () => rm(directory, { recursive: true, force: true }),
    async call(name: string, body?: unknown, parameters?: Record<string, string>) {
      const resolved = operation(name, parameters);
      return session.request(resolved.method, resolved.path, body === undefined ? undefined : JSON.stringify(body));
    },
  };
}
