import { callbackHandler, CredentialStore, jwtExpiry, pkce, readTokens, SIGN_IN_TIMEOUT_MS, type Fetch } from "./session";
import { operation } from "./operations";

type LoginOptions = {
  store?: CredentialStore;
  fetcher?: Fetch;
  openBrowser?: (url: string) => void | Promise<void>;
  timeoutMs?: number;
  announce?: (message: string) => void;
};

export async function signIn(baseUrl = "https://a.jinn.sh", options: LoginOptions = {}) {
  const base = new URL(baseUrl);
  if (base.protocol !== "https:" || base.username || base.password || base.pathname !== "/" || base.search || base.hash) {
    throw new Error("Sign-in requires an HTTPS JINN origin (default https://a.jinn.sh).");
  }
  baseUrl = base.origin;
  const store = options.store ?? new CredentialStore();
  const fetcher = options.fetcher ?? fetch;
  const announce = options.announce ?? ((message) => process.stderr.write(`${message}\n`));
  const openBrowser = options.openBrowser ?? ((url: string) => {
    Bun.spawn([process.platform === "darwin" ? "open" : "xdg-open", url], {
      stdout: "ignore", stderr: "ignore",
    });
  });
  const { state, verifier, challenge } = pkce();
  let finish!: (code: string | null) => void;
  const done = new Promise<string | null>((resolve) => { finish = resolve; });
  const server = Bun.serve({
    hostname: "127.0.0.1",
    port: 0,
    fetch: callbackHandler(state, finish),
  });
  const redirectUri = `http://127.0.0.1:${server.port}/callback`;
  const authorize = new URL(operation("authorize").path, baseUrl);
  authorize.search = new URLSearchParams({
    redirect_uri: redirectUri, state, code_challenge: challenge, code_challenge_method: "S256",
  }).toString();
  const timer = setTimeout(() => finish(null), options.timeoutMs ?? SIGN_IN_TIMEOUT_MS);
  let code: string | null;
  try {
    announce(`Opening the JINN sign-in page. If no browser opens, visit:\n  ${authorize}`);
    try {
      Promise.resolve(openBrowser(authorize.toString())).catch(() => {
        announce("No browser launcher is available; open the URL above in your browser.");
      });
    } catch {
      announce("No browser launcher is available; open the URL above in your browser.");
    }
    code = await done;
  } finally {
    clearTimeout(timer);
    server.stop(true);
  }
  if (!code) throw new Error("Sign-in timed out after 5 minutes; run the jinn-login skill again.");
  const response = await fetcher(`${baseUrl}${operation("token").path}`, {
    method: "POST",
    headers: { "content-type": "application/json" },
    body: JSON.stringify({ code, code_verifier: verifier, redirect_uri: redirectUri, state }),
    redirect: "error",
  });
  const tokens = await readTokens(response);
  await store.save({ baseUrl, ...tokens, expiresAt: jwtExpiry(tokens.accessToken) });
}
