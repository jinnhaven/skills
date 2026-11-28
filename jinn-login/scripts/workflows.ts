import { operation } from "./operations";
import type { Session } from "./session";

export type Client = (name: string, parameters?: Record<string, string>) => Promise<Response>;
export const publicClient = (session: Session): Client => (name, parameters) => {
  const request = operation(name, parameters);
  return session.request(request.method, request.path);
};

async function json<T>(client: Client, name: string, parameters?: Record<string, string>): Promise<T> {
  const response = await client(name, parameters);
  if (!response.ok) throw new Error(`JINN request failed (HTTP ${response.status}, operation ${name}).`);
  return response.json() as Promise<T>;
}

type PollOptions = { attempts?: number; intervalMs?: number; sleep?: (ms: number) => Promise<void> };
const pause = (ms: number) => new Promise<void>((resolve) => setTimeout(resolve, ms));
type Write = { id: string; status: "queued" | "running" | "success" | "failed"; errorMessage?: string };
export type Run = { runId: string; status: "queued" | "dispatching" | "dispatched" | "running" | "success" | "failed" | "canceled"; exitCode?: number; errorMessage?: string };

async function poll<T extends { status: string }>(
  read: () => Promise<T>, allowed: string[], options: PollOptions,
): Promise<{ state: string; value: T }> {
  const attempts = options.attempts ?? 100;
  if (!Number.isInteger(attempts) || attempts < 1) throw new Error("Polling attempts must be positive.");
  for (let attempt = 0; ; attempt++) {
    const value = await read();
    if (!allowed.includes(value.status)) throw new Error("JINN returned an unknown status; inspect the response before continuing.");
    if (["success", "failed", "canceled"].includes(value.status)) return { state: value.status, value };
    if (attempt + 1 >= attempts) return { state: "pending", value };
    await (options.sleep ?? pause)(options.intervalMs ?? 3000);
  }
}

export function watchWrite(client: Client, id: string, options: PollOptions = {}) {
  return poll(async () => (await json<{ write: Write }>(client, "configWrite", { id })).write,
    ["queued", "running", "success", "failed"], options);
}

export function watchRun(client: Client, runId: string, options: PollOptions = {}) {
  return poll(async () => (await json<{ run: Run }>(client, "jobRun", { runId })).run,
    ["queued", "dispatching", "dispatched", "running", "success", "failed", "canceled"], options);
}

// Read-only preparation inventory; the skill decides which requested resources to create.
export async function preparation(client: Client, orgId: string) {
  const identity = await json<{ userId: string; email: string; orgs: { id: string; role: string }[] }>(client, "me");
  if (!identity.orgs.some((org) => org.id === orgId)) throw new Error("The selected organization is not in the signed-in identity.");
  return {
    identity,
    repositories: await json(client, "repositories", { orgId }),
    services: await json(client, "services", { orgId }),
    routes: await json(client, "routes", { orgId }),
  };
}

type Step = { status: "success" | "failed" | "manual" | "started"; runId?: string; error?: string };
export type PushReport = { commit: string; runId: string; finishedAt: string; ok: boolean; services: { name: string; build: Step; deploy?: Step }[] };
type ServiceOutcome = { name: string; state: "success" | "failed" | "pending" | "manual-ready"; step: "build" | "deploy"; runId?: string; error?: string };
type Observation = {
  state: "awaiting-report" | "pending" | "failed" | "manual-ready" | "success";
  expectedCommit: string;
  report?: PushReport;
  runs: Run[];
  services: ServiceOutcome[];
};

function stepState(step: Step | undefined, runs: Run[]): "success" | "failed" | "pending" | "manual-ready" {
  if (!step) return "pending";
  const run = runs.find((run) => run.runId === step.runId);
  if (step.status === "failed" || run?.status === "failed" || run?.status === "canceled") return "failed";
  if (run && run.status !== "success") return "pending";
  if (step.status === "manual") return "manual-ready";
  if (step.status === "success" || run?.status === "success") return "success";
  return "pending";
}

export async function inspectPush(
  client: Client, orgId: string, repository: string, branch: string, commit: string,
): Promise<Observation> {
  const { connected } = await json<{ connected: { repository: string; branch: string; lastReport?: PushReport | null }[] }>(client, "repositories", { orgId });
  const report = connected.find((connection) => connection.repository === repository && connection.branch === branch)?.lastReport;
  // An old report can never establish the result of the requested push.
  if (!report || report.commit !== commit) {
    return { state: "awaiting-report", expectedCommit: commit, runs: [], services: [] };
  }
  const ids = new Set([report.runId, ...report.services.flatMap((service) => [service.build.runId, service.deploy?.runId])].filter((id): id is string => Boolean(id)));
  const runs: Run[] = [];
  for (const runId of ids) runs.push((await json<{ run: Run }>(client, "jobRun", { runId })).run);
  const services = report.services.map((service): ServiceOutcome => {
    const buildState = stepState(service.build, runs);
    if (buildState !== "success") {
      const run = runs.find((run) => run.runId === service.build.runId);
      return { name: service.name, state: buildState === "failed" ? "failed" : "pending", step: "build", runId: service.build.runId, error: service.build.error ?? run?.errorMessage };
    }
    const run = runs.find((run) => run.runId === service.deploy?.runId);
    return { name: service.name, state: stepState(service.deploy, runs), step: "deploy", runId: service.deploy?.runId, error: service.deploy?.error ?? run?.errorMessage };
  });
  const pushRun = runs.find((run) => run.runId === report.runId);
  let state: Observation["state"] = "pending";
  if (services.some((service) => service.state === "failed") || pushRun?.status === "failed" || pushRun?.status === "canceled") state = "failed";
  else if (services.length && services.every((service) => service.state === "success" || service.state === "manual-ready")) {
    if (!report.ok) state = "failed";
    else if (pushRun && pushRun.status !== "success") state = "pending";
    else state = services.some((service) => service.state === "manual-ready") ? "manual-ready" : "success";
  }
  return { state, expectedCommit: commit, report, runs, services };
}

export async function diagnosePush(client: Client, orgId: string, repository: string, branch: string, commit: string) {
  const observation = await inspectPush(client, orgId, repository, branch, commit);
  const logs: { runId: string; status: number; text?: string; pending?: boolean }[] = [];
  for (const run of observation.runs) {
    const response = await client("jobLogs", { runId: run.runId });
    if (response.status === 409) logs.push({ runId: run.runId, status: 409, pending: true });
    else if (!response.ok) logs.push({ runId: run.runId, status: response.status });
    else logs.push({ runId: run.runId, status: response.status, text: await response.text() });
  }
  return { ...observation, logs, runtimeLogs: "Runtime app logs are dashboard-only." };
}
