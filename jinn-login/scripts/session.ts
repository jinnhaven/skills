import { createHash, randomBytes } from "node:crypto";
import { chmod, mkdir, readFile, rename, writeFile } from "node:fs/promises";
import { homedir } from "node:os";
import path from "node:path";

export type Credentials = {
  baseUrl: string;
  accessToken: string;
  refreshToken: string;
  expiresAt: string;
};
export const SIGN_IN_TIMEOUT_MS = 5 * 60_000;
const LOGIN_HELP = "Run the jinn-login skill to sign in again.";

export function pkce() {
  const state = randomBytes(24).toString("base64url");
  const verifier = randomBytes(48).toString("base64url");
  const challenge = createHash("sha256").update(verifier).digest("base64url");
  return { state, verifier, challenge };
}

export function jwtExpiry(token: string): string {
  try {
    const payload = JSON.parse(Buffer.from(token.split(".")[1] ?? "", "base64url").toString());
    if (typeof payload?.exp === "number" && Number.isFinite(payload.exp)) {
      return new Date(payload.exp * 1000).toISOString();
    }
  } catch {}
  throw new Error(`Access token has no valid JWT expiry. ${LOGIN_HELP}`);
}

function isCredentials(value: unknown): value is Credentials {
  if (typeof value !== "object" || value === null) return false;
  const record = value as Record<string, unknown>;
  return ["baseUrl", "accessToken", "refreshToken", "expiresAt"].every(
    (key) => typeof record[key] === "string",
  ) && Number.isFinite(Date.parse(String(record.expiresAt)));
}

export class CredentialStore {
  readonly directory: string;
  readonly file: string;
  constructor(directory = path.join(homedir(), ".jinn")) {
    this.directory = directory;
    this.file = path.join(directory, "credentials.json");
  }
  async load(): Promise<Credentials> {
    let value: unknown;
    try {
      value = JSON.parse(await readFile(this.file, "utf8"));
    } catch {
      throw new Error(`Not signed in. ${LOGIN_HELP}`);
    }
    if (!isCredentials(value)) throw new Error(`Credentials are malformed. ${LOGIN_HELP}`);
    return value;
  }
  async save(credentials: Credentials) {
    await mkdir(this.directory, { recursive: true, mode: 0o700 });
    await chmod(this.directory, 0o700);
    const temporary = `${this.file}.${process.pid}.${randomBytes(6).toString("hex")}.tmp`;
    await writeFile(temporary, JSON.stringify(credentials), { mode: 0o600, flag: "wx" });
    await rename(temporary, this.file);
  }
}

export async function readTokens(response: Response) {
  const body: unknown = await response.json().catch(() => null);
  if (!response.ok || typeof body !== "object" || body === null ||
      !("accessToken" in body) || typeof body.accessToken !== "string" ||
      !("refreshToken" in body) || typeof body.refreshToken !== "string") {
    // Never include a token endpoint's response, even on failure.
    throw new Error(`Sign-in failed (HTTP ${response.status}). ${LOGIN_HELP}`);
  }
  return { accessToken: body.accessToken, refreshToken: body.refreshToken };
}

export function redactTokenFields(text: string): string {
  try {
    return JSON.stringify(JSON.parse(text, (key, value) =>
      /^(access_?token|refresh_?token)$/i.test(key) ? "[REDACTED]" : value));
  } catch {
    return text;
  }
}

export type Fetch = (input: string | URL | Request, init?: RequestInit) => Promise<Response>;
export class Session {
  private readonly secrets = new Set<string>();
  redact(text: string): string {
    for (const secret of this.secrets) if (secret) text = text.replaceAll(secret, "[REDACTED]");
    return text;
  }
  private remember(credentials: Credentials) {
    this.secrets.add(credentials.accessToken);
    this.secrets.add(credentials.refreshToken);
  }
  constructor(
    readonly store = new CredentialStore(),
    readonly fetcher: Fetch = fetch,
    readonly now = Date.now,
    readonly refreshPath: string,
  ) {}
  async refresh(credentials: Credentials): Promise<Credentials> {
    this.remember(credentials);
    let response: Response;
    try {
      response = await this.fetcher(`${credentials.baseUrl}${this.refreshPath}`, {
        method: "POST",
        headers: { "content-type": "application/json" },
        body: JSON.stringify({ refreshToken: credentials.refreshToken }),
        redirect: "error",
      });
    } catch {
      throw new Error(`Could not refresh the JINN session. ${LOGIN_HELP}`);
    }
    const tokens = await readTokens(response);
    const next = { ...credentials, ...tokens, expiresAt: jwtExpiry(tokens.accessToken) };
    this.remember(next);
    await this.store.save(next);
    return next;
  }
  async request(method: string, apiPath: string, body?: string): Promise<Response> {
    if (!apiPath.startsWith("/api/") || apiPath.includes("#")) {
      throw new Error("Expected a JINN /api/ path.");
    }
    let credentials = await this.store.load();
    this.remember(credentials);
    if (Date.parse(credentials.expiresAt) - this.now() < 60_000) {
      credentials = await this.refresh(credentials);
    }
    const send = () => this.fetcher(`${credentials.baseUrl}${apiPath}`, {
      method,
      headers: {
        authorization: `Bearer ${credentials.accessToken}`,
        ...(body === undefined ? {} : { "content-type": "application/json" }),
      },
      body,
      redirect: "error",
    });
    let response = await send();
    if (response.status === 401) {
      credentials = await this.refresh(credentials);
      response = await send();
    }
    return response;
  }
}

export function callbackHandler(state: string, finish: (code: string) => void) {
  let accepted = false;
  return (request: Request) => {
    const url = new URL(request.url);
    if (accepted || request.method !== "GET" || url.pathname !== "/callback" ||
        url.searchParams.get("state") !== state) {
      return new Response("Not found", { status: 404 });
    }
    const code = url.searchParams.get("code");
    if (!code || !/^[a-f0-9]{64}$/i.test(code)) {
      return new Response("Invalid sign-in code; try signing in again.", { status: 400 });
    }
    accepted = true;
    finish(code);
    return new Response("Signed in to JINN. You can close this tab.");
  };
}
