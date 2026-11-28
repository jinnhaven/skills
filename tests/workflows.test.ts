import { afterEach, expect, test } from "bun:test";
import { diagnosePush, inspectPush, preparation, watchRun, watchWrite } from "../jinn-login/scripts/workflows";
import { automaticReport, branch, commit, fixtureAPI, identity, orgId, report, repositories, repository } from "./fixtures";

const cleanups: (() => Promise<void>)[] = [];
afterEach(async () => { await Promise.all(cleanups.splice(0).map((cleanup) => cleanup())); });
async function api(...args: Parameters<typeof fixtureAPI>) {
  const fixture = await fixtureAPI(...args);
  cleanups.push(fixture.cleanup);
  return fixture;
}
const successfulJob = ({ parameters }: { parameters: Record<string, string> }) => ({ run: { runId: parameters.runId, status: "success", exitCode: 0 } });
const noSleep = { sleep: async () => {} };

test("login flow shows the signed-in identity and organization fixture", async () => {
  const fixture = await api({ me: () => identity });
  expect(await (await fixture.call("me")).json()).toEqual(identity);
  expect(fixture.requests.map((request) => request.name)).toEqual(["me"]);
});

test("prepare flow inventories the selected organization, connects with PUT and waits for service/route writes", async () => {
  let connected = false;
  const writes: Record<string, number> = {};
  const fixture = await api({
    me: () => identity,
    repositories: () => connected ? repositories(null) : { connected: [], available: [repository] },
    services: () => ({ services: [] }),
    routes: () => ({ routes: [] }),
    connectRepository: ({ body, method }) => {
      expect(method).toBe("PUT");
      expect(body).toEqual({ orgId, repository, branch });
      connected = true;
      return { orgId, repository, branch };
    },
    createService: ({ body }) => {
      expect(body).toEqual({ orgId, name: "web", repository: `https://github.com/${repository}`, repoBranch: branch });
      return { ok: true, write: { id: "service-write", status: "queued" } };
    },
    createRoute: ({ body }) => {
      expect(body).toEqual({ orgId, hostname: "fixture-preview.jinn.sh", serviceName: "web" });
      expect(writes["service-write"]).toBe(3);
      return { ok: true, write: { id: "route-write", status: "queued" } };
    },
    configWrite: ({ parameters }) => {
      const id = parameters.id!;
      const count = writes[id] = (writes[id] ?? 0) + 1;
      return { write: { id, status: ["queued", "running", "success"][Math.min(count - 1, 2)] } };
    },
  });
  const inventory = await preparation(fixture.client, orgId);
  expect(inventory.identity.orgs).toEqual(identity.orgs);
  expect(inventory.services).toEqual({ services: [] });
  expect(fixture.requests.filter((request) => request.name !== "me").every((request) => request.parameters.orgId === orgId)).toBe(true);
  await fixture.call("connectRepository", { orgId, repository, branch });
  expect(await (await fixture.call("repositories", undefined, { orgId })).json()).toEqual(repositories(null));
  const service = await (await fixture.call("createService", { orgId, name: "web", repository: `https://github.com/${repository}`, repoBranch: branch })).json();
  expect((await watchWrite(fixture.client, service.write.id, noSleep)).state).toBe("success");
  const route = await (await fixture.call("createRoute", { orgId, hostname: "fixture-preview.jinn.sh", serviceName: "web" })).json();
  expect((await watchWrite(fixture.client, route.write.id, noSleep)).state).toBe("success");
});

test("prepare rejects an organization not present in me before accessing resources", async () => {
  const fixture = await api({ me: () => identity });
  await expect(preparation(fixture.client, "another-org")).rejects.toThrow("selected organization");
  expect(fixture.requests.map((request) => request.name)).toEqual(["me"]);
});

test("failed config write surfaces its error and stops polling", async () => {
  const fixture = await api({ configWrite: ({ parameters }) => ({ write: { id: parameters.id, status: "failed", errorMessage: "invalid container configuration" } }) });
  const outcome = await watchWrite(fixture.client, "failed-write", noSleep);
  expect(outcome.state).toBe("failed");
  expect(outcome.value.errorMessage).toBe("invalid container configuration");
  expect(fixture.requests).toHaveLength(1);
});

test("pending config write stops at its polling budget without creating a duplicate", async () => {
  const fixture = await api({ configWrite: ({ parameters }) => ({ write: { id: parameters.id, status: "running" } }) });
  const delays: number[] = [];
  const outcome = await watchWrite(fixture.client, "slow-write", { attempts: 3, intervalMs: 12, sleep: async (ms) => { delays.push(ms); } });
  expect(outcome.state).toBe("pending");
  expect(fixture.requests).toHaveLength(3);
  expect(delays).toEqual([12, 12]);
});

test("normal shipping follows exact report's push/build/deploy IDs without invoking deploy", async () => {
  const fixture = await api({ repositories: () => repositories(), jobRun: successfulJob });
  const outcome = await inspectPush(fixture.client, orgId, repository, branch, commit);
  expect(outcome.state).toBe("success");
  expect(outcome.runs.map((run) => run.runId)).toEqual(["push-run", "build-run", "deploy-run"]);
  expect(fixture.requests.every((request) => request.method === "GET")).toBe(true);
});

test("failed build is named and cannot become manual-ready or deploy success", async () => {
  const failed = report({ ok: false, services: [{ name: "web", build: { status: "failed", runId: "build-run", error: "Dockerfile build failed" }, deploy: { status: "manual" } }] });
  const fixture = await api({
    repositories: () => repositories(failed),
    jobRun: ({ parameters }) => ({ run: { runId: parameters.runId, status: "failed", errorMessage: "exit 1", exitCode: 1 } }),
  });
  const outcome = await inspectPush(fixture.client, orgId, repository, branch, commit);
  expect(outcome.state).toBe("failed");
  expect(outcome.services).toEqual([{ name: "web", state: "failed", step: "build", runId: "build-run", error: "Dockerfile build failed" }]);
  expect(fixture.requests.some((request) => request.name === "deploy")).toBe(false);
});

test("manual shipping requires a successful exact build and follows the explicit deploy run", async () => {
  const manual = report({ services: [{ name: "web", build: { status: "success", runId: "build-run" }, deploy: { status: "manual" } }] });
  let deployPolls = 0;
  const fixture = await api({
    repositories: () => repositories(manual),
    jobRun: (request) => request.parameters.runId === "manual-run"
      ? { run: { runId: "manual-run", status: ++deployPolls === 1 ? "running" : "success" } }
      : successfulJob(request),
    deploy: ({ body }) => {
      expect(body).toEqual({ orgId, serviceName: "web", commitHash: commit });
      return Response.json({ run: { runId: "manual-run", status: "queued" } }, { status: 201 });
    },
  });
  const outcome = await inspectPush(fixture.client, orgId, repository, branch, commit);
  expect(outcome.state).toBe("manual-ready");
  expect(fixture.requests.every((request) => request.method === "GET")).toBe(true);
  const deployment = await fixture.call("deploy", { orgId, serviceName: "web", commitHash: commit });
  expect(deployment.status).toBe(201);
  const body = await deployment.json();
  expect((await watchRun(fixture.client, body.run.runId, noSleep)).state).toBe("success");
});

test.each(["stale commit", "wrong branch", "no report"])("%s never diagnoses or ships an old report", async (scenario) => {
  const response = repositories(scenario === "no report" ? null : report({ commit: scenario === "stale commit" ? "b".repeat(40) : commit }));
  if (scenario === "wrong branch") response.connected[0]!.branch = "other";
  const fixture = await api({ repositories: () => response });
  const outcome = await diagnosePush(fixture.client, orgId, repository, branch, commit);
  expect(outcome.state).toBe("awaiting-report");
  expect(outcome.expectedCommit).toBe(commit);
  expect(outcome.runs).toEqual([]);
  expect(outcome.logs).toEqual([]);
  expect(fixture.requests.map((request) => request.name)).toEqual(["repositories"]);
});

test.each(["running", "success", "failed", "canceled"])("started deploy is resolved using its %s job status", async (status) => {
  const started = report({ services: [{ ...automaticReport.services[0]!, deploy: { status: "started", runId: "deploy-run" } }] });
  const fixture = await api({
    repositories: () => repositories(started),
    jobRun: (request) => request.parameters.runId === "deploy-run" ? { run: { runId: "deploy-run", status } } : successfulJob(request),
  });
  const result = await inspectPush(fixture.client, orgId, repository, branch, commit);
  expect(result.state).toBe(status === "running" ? "pending" : status === "success" ? "success" : "failed");
});

test("diagnosis collects job logs, distinguishes placement 409 and names the failed deploy", async () => {
  const failed = report({ ok: false, services: [{ ...automaticReport.services[0]!, deploy: { status: "failed", runId: "deploy-run", error: "container did not become healthy" } }] });
  const fixture = await api({
    repositories: () => repositories(failed),
    jobRun: (request) => request.parameters.runId === "deploy-run" ? { run: { runId: "deploy-run", status: "failed", exitCode: 1 } } : successfulJob(request),
    jobLogs: ({ parameters }) => parameters.runId === "push-run" ? new Response("Not placed", { status: 409 }) : new Response(`fixture log for ${parameters.runId}`),
  });
  const outcome = await diagnosePush(fixture.client, orgId, repository, branch, commit);
  expect(outcome.state).toBe("failed");
  expect(outcome.services[0]).toEqual({ name: "web", state: "failed", step: "deploy", runId: "deploy-run", error: "container did not become healthy" });
  expect(outcome.logs).toContainEqual({ runId: "push-run", status: 409, pending: true });
  expect(outcome.logs).toContainEqual({ runId: "deploy-run", status: 200, text: "fixture log for deploy-run" });
  expect(outcome.runtimeLogs).toBe("Runtime app logs are dashboard-only.");
});

test.each(["login", "prepare", "ship", "diagnose"])("%s flow stops usefully on missing credentials", async (flow) => {
  const fixture = await api({}, false);
  const action = flow === "login" ? fixture.call("me")
    : flow === "prepare" ? preparation(fixture.client, orgId)
    : flow === "ship" ? inspectPush(fixture.client, orgId, repository, branch, commit)
    : diagnosePush(fixture.client, orgId, repository, branch, commit);
  await expect(action).rejects.toThrow("Not signed in. Run the jinn-login skill");
  expect(fixture.requests).toEqual([]);
});
